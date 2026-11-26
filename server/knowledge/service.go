package knowledge

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"time"

	"github.com/spf13/viper"
	"github.com/wike2019/wike_core/kernel"
	"go.uber.org/fx"
	"go.uber.org/zap"
	"gorm.io/gorm"

	"github.com/wike2019/server/model"
)

// Service 负责知识库的上传解析、索引、检索；后台任务在服务启动后由 worker 处理
type Service struct {
	db     *gorm.DB // 业务 MySQL
	core   *gorm.DB // 核心 SQLite：大模型配置、用户
	cfg    Config
	store  *Storage
	signer *Signer
	milvus *milvusClient
	es     *esClient
	log    *zap.Logger

	wake      chan struct{}
	visionSem chan struct{}
	ctx       context.Context
	cancel    context.CancelFunc
	wg        sync.WaitGroup
}

// ErrUnavailable 表示没有启用 Milvus 或 MySQL，知识库功能不可用
var ErrUnavailable = errors.New("知识库不可用：未启用 Milvus 或 MySQL，请修改配置文件，将 milvus.enabled、mysql.enabled 设为 true 并填写连接信息后重启服务")

// NewService 在关闭 MySQL（mysql.enabled: false）时返回 nil，依赖方需按知识库不可用处理
func NewService(biz *kernel.BizDb, core *kernel.CoreDb, v *viper.Viper, logger *zap.Logger, lc fx.Lifecycle) (*Service, error) {
	if biz.DB == nil {
		logger.Warn("未启用 MySQL，知识库不可用")
		return nil, nil
	}
	if err := model.MigrateKnowledge(biz.DB); err != nil {
		return nil, fmt.Errorf("failed to migrate knowledge tables: %w", err)
	}
	s, err := newService(biz.DB, core.DB, v, logger)
	if err != nil {
		return nil, err
	}
	lc.Append(fx.Hook{
		OnStart: func(context.Context) error { s.Start(); return nil },
		OnStop:  func(ctx context.Context) error { return s.Stop(ctx) },
	})
	return s, nil
}

func newService(db, core *gorm.DB, v *viper.Viper, logger *zap.Logger) (*Service, error) {
	cfg := LoadConfig(v)
	if cfg.ImageSecret == "" {
		return nil, errors.New("请配置 knowledge.image_secret 或 jwt_secret，用于图片链接签名")
	}
	if logger == nil {
		logger = zap.NewNop()
	}
	mv, err := newMilvusClient(v, cfg.CollectionPrefix)
	if err != nil {
		return nil, err
	}
	s := &Service{
		db:        db,
		core:      core,
		cfg:       cfg,
		store:     NewStorage(cfg.StorageDir),
		signer:    NewSigner(cfg.ImageSecret, cfg.ImageURLTTL),
		milvus:    mv,
		es:        newESClient(v, cfg.ESIndex),
		log:       logger,
		wake:      make(chan struct{}, 1),
		visionSem: make(chan struct{}, cfg.VisionConcurrency),
	}
	s.ctx, s.cancel = context.WithCancel(context.Background())
	return s, nil
}

// Start 启动后台任务 worker
func (s *Service) Start() {
	if s.milvus == nil {
		s.log.Warn("未启用 Milvus（milvus.enabled、milvus.address），知识库后台任务不启动")
		return
	}
	if s.es == nil {
		s.log.Warn("未启用 Elasticsearch（elasticsearch.enabled、elasticsearch.address），知识库只使用向量检索")
	}
	for i := 0; i < s.cfg.Workers; i++ {
		s.wg.Add(1)
		go s.worker()
	}
	s.wg.Add(1)
	go s.janitor()
}

func (s *Service) Stop(ctx context.Context) error {
	s.cancel()
	done := make(chan struct{})
	go func() { s.wg.Wait(); close(done) }()
	select {
	case <-done:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (s *Service) Available() error {
	if s == nil || s.milvus == nil {
		return ErrUnavailable
	}
	return nil
}

// Signer 返回图片链接签名器
func (s *Service) Signer() *Signer { return s.signer }

func (s *Service) Config() Config { return s.cfg }

func (s *Service) aiConfig() (model.AIConfig, error) {
	return model.LoadAIConfig(s.core)
}

// Actor 为发起操作的用户；Admin 为超级管理员
type Actor struct {
	UserID uint
	Admin  bool
}

// ErrNotFound 表示对象不存在或当前用户无权访问
var ErrNotFound = errors.New("知识库不存在或无权访问")

// UserActor 从核心库读取用户是否为超级管理员，用于免登录的图片接口；用户不存在或已禁用时返回错误
func (s *Service) UserActor(uid uint) (Actor, error) {
	var user model.User
	err := s.core.Select("id", "enabled", "is_admin").First(&user, uid).Error
	if errors.Is(err, gorm.ErrRecordNotFound) || (err == nil && !user.Enabled) {
		return Actor{}, ErrNotFound
	}
	if err != nil {
		return Actor{}, err
	}
	return Actor{UserID: user.ID, Admin: user.IsAdmin}, nil
}

// canManage 表示可以修改知识库及其文档：创建人和超级管理员
func (a Actor) canManage(kb model.KbBase) bool {
	return a.Admin || kb.CreatedBy == a.UserID
}

// canRead 表示可以用于问答和查看：公开的知识库所有登录用户可读
func (a Actor) canRead(kb model.KbBase) bool {
	return a.canManage(kb) || kb.Visibility == model.KbVisibilityPublic
}

// Base 返回用户可读的知识库
func (s *Service) Base(a Actor, id uint) (model.KbBase, error) {
	var kb model.KbBase
	err := s.db.First(&kb, id).Error
	if errors.Is(err, gorm.ErrRecordNotFound) || (err == nil && !a.canRead(kb)) {
		return kb, ErrNotFound
	}
	return kb, err
}

// ManagedBase 返回用户可管理的知识库
func (s *Service) ManagedBase(a Actor, id uint) (model.KbBase, error) {
	kb, err := s.Base(a, id)
	if err != nil {
		return kb, err
	}
	if !a.canManage(kb) {
		return kb, errors.New("只有知识库的创建人和超级管理员可以修改")
	}
	return kb, nil
}

// enqueue 在事务 tx 中登记后台任务，事务提交后唤醒 worker
func (s *Service) enqueue(tx *gorm.DB, typ string, kbID, refID uint, payload string) error {
	return tx.Create(&model.KbTask{Type: typ, KbID: kbID, RefID: refID, Payload: payload,
		Status: model.KbTaskPending, RunAt: time.Now()}).Error
}

func (s *Service) notify() {
	select {
	case s.wake <- struct{}{}:
	default:
	}
}
