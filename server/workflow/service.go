package workflow

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/spf13/viper"
	"github.com/wike2019/wike_core/kernel"
	"go.uber.org/fx"
	"go.uber.org/zap"
	"gorm.io/gorm"

	"github.com/wike2019/server/model"
)

var (
	ErrNotFound  = bizErr("记录不存在")
	ErrForbidden = bizErr("无权查看或处理该申请")
	// ErrConflict 表示并发处理导致状态已变化
	ErrConflict = bizErr("流程状态已变化，请刷新后重试")
)

// Error 为可以直接提示给用户的业务错误；其他错误（数据库等）应按系统异常处理，不把细节返回给用户
type Error struct {
	err error
}

func (e *Error) Error() string { return e.err.Error() }
func (e *Error) Unwrap() error { return e.err }

func bizErr(msg string) error {
	return &Error{err: errors.New(msg)}
}

func bizErrf(format string, args ...any) error {
	return &Error{err: fmt.Errorf(format, args...)}
}

// Actor 为当前用户，Admin 表示超级管理员
type Actor struct {
	UserID uint
	Admin  bool
}

// Notifier 发送待办提醒邮件，未配置时不发送
type Notifier func(to []string, subject, html string) error

// Service 为流程定义与运行引擎。所有推进流程的写操作都在 mu 下串行执行，并以实例的 Revision 做乐观锁：
// SQLite 同一时刻只有一个写事务，串行化也避免了两个审批人同时处理时重复推进
type Service struct {
	db     *gorm.DB
	log    *zap.Logger
	http   *httpRunner
	notify Notifier

	mu    sync.Mutex
	plans sync.Map
	wg    sync.WaitGroup
	stop  chan struct{}
	now   func() time.Time
	// sync 为 true 时同步执行 HTTP 节点，供测试使用
	sync bool
}

func NewService(core *kernel.CoreDb, v *viper.Viper, logger *zap.Logger, lc fx.Lifecycle) (*Service, error) {
	s, err := newService(core.DB, v.GetStringSlice("workflow.http_allow_hosts"), logger)
	if err != nil {
		return nil, err
	}
	if err := Seed(core.DB); err != nil {
		return nil, fmt.Errorf("failed to seed workflow: %w", err)
	}
	lc.Append(fx.Hook{
		OnStart: func(context.Context) error { s.Start(); return nil },
		OnStop:  func(ctx context.Context) error { return s.Stop(ctx) },
	})
	return s, nil
}

func newService(db *gorm.DB, allowHosts []string, logger *zap.Logger) (*Service, error) {
	if err := model.Migrate(db); err != nil {
		return nil, fmt.Errorf("failed to migrate core tables: %w", err)
	}
	if err := model.MigrateWorkflow(db); err != nil {
		return nil, fmt.Errorf("failed to migrate workflow tables: %w", err)
	}
	if logger == nil {
		logger = zap.NewNop()
	}
	return &Service{db: db, log: logger, http: newHTTPRunner(allowHosts), stop: make(chan struct{}), now: time.Now}, nil
}

// SetNotifier 设置待办提醒的发送方式
func (s *Service) SetNotifier(n Notifier) {
	s.notify = n
}

// Start 恢复重启前未执行完的 HTTP 节点，并每分钟处理一次审批超时
func (s *Service) Start() {
	var ids []uint
	s.db.Model(&model.WfNodeRun{}).Where("node_type = ? AND status = ?", NodeHTTP, model.WfRunWaiting).
		Distinct("instance_id").Pluck("instance_id", &ids)
	for _, id := range ids {
		s.drain(id)
	}
	s.wg.Add(1)
	go func() {
		defer s.wg.Done()
		ticker := time.NewTicker(time.Minute)
		defer ticker.Stop()
		for {
			select {
			case <-s.stop:
				return
			case <-ticker.C:
				s.HandleTimeouts()
			}
		}
	}()
}

func (s *Service) Stop(ctx context.Context) error {
	close(s.stop)
	done := make(chan struct{})
	go func() { s.wg.Wait(); close(done) }()
	select {
	case <-done:
	case <-ctx.Done():
	}
	return nil
}

// Wait 等待后台执行中的 HTTP 节点结束
func (s *Service) Wait() {
	s.wg.Wait()
}

// write 在引擎锁和事务中执行 fn；SQLite 被其他连接占用时短暂重试
func (s *Service) write(fn func(tx *gorm.DB) error) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	var err error
	for attempt := 0; attempt < 5; attempt++ {
		err = s.db.Transaction(fn)
		if err == nil || !isBusy(err) {
			return err
		}
		time.Sleep(time.Duration(50*(attempt+1)) * time.Millisecond)
	}
	return err
}

func isBusy(err error) bool {
	msg := err.Error()
	return strings.Contains(msg, "database is locked") || strings.Contains(msg, "SQLITE_BUSY")
}

// plan 返回发布版本的流程结构，版本不可修改因此可以缓存
func (s *Service) plan(db *gorm.DB, versionID uint) (*Plan, *model.WfVersion, error) {
	var ver model.WfVersion
	if err := db.First(&ver, versionID).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, nil, ErrNotFound
		}
		return nil, nil, err
	}
	if p, ok := s.plans.Load(versionID); ok {
		return p.(*Plan), &ver, nil
	}
	p, err := buildPlan(ver.Graph, ver.Form)
	if err != nil {
		return nil, nil, err
	}
	s.plans.Store(versionID, p)
	return p, &ver, nil
}

func buildPlan(graphRaw, formRaw string) (*Plan, error) {
	g, err := ParseGraph(graphRaw)
	if err != nil {
		return nil, err
	}
	f, err := ParseForm(formRaw)
	if err != nil {
		return nil, err
	}
	if err := f.Check(); err != nil {
		return nil, err
	}
	p, probs := Analyze(g, f)
	if len(probs) > 0 {
		return nil, &ValidationError{Problems: probs}
	}
	return p, nil
}

// userNames 返回用户的显示名称（昵称，没有昵称时为用户名）
func userNames(db *gorm.DB, ids []uint) map[uint]string {
	out := map[uint]string{}
	if len(ids) == 0 {
		return out
	}
	var users []model.User
	db.Select("id", "username", "nickname").Where("id IN ?", ids).Find(&users)
	for _, u := range users {
		out[u.ID] = displayName(u)
	}
	return out
}

func displayName(u model.User) string {
	if u.Nickname != "" {
		return u.Nickname
	}
	return u.Username
}

func userName(db *gorm.DB, id uint) string {
	if id == 0 {
		return "系统"
	}
	if name, ok := userNames(db, []uint{id})[id]; ok {
		return name
	}
	return fmt.Sprintf("用户%d", id)
}

func decodeMap(raw string) map[string]any {
	out := map[string]any{}
	if raw != "" {
		_ = json.Unmarshal([]byte(raw), &out)
	}
	return out
}

func encode(v any) string {
	raw, _ := json.Marshal(v)
	return string(raw)
}

func decodeIDs(raw string) []uint {
	var out []uint
	if raw != "" {
		_ = json.Unmarshal([]byte(raw), &out)
	}
	return out
}

func decodeStrings(raw string) []string {
	var out []string
	if raw != "" {
		_ = json.Unmarshal([]byte(raw), &out)
	}
	return out
}

func uniqIDs(ids []uint) []uint {
	out := make([]uint, 0, len(ids))
	for _, id := range ids {
		if id != 0 && !slices.Contains(out, id) {
			out = append(out, id)
		}
	}
	return out
}
