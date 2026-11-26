package kernel

import (
	"errors"
	"fmt"
	"sync"
	"time"

	"github.com/robfig/cron"
	"github.com/wike2019/wike_core/model"
	"go.uber.org/zap"
	"gorm.io/gorm"
)

var (
	ErrCronJobNotFound = errors.New("定时任务未注册")
	ErrCronJobRunning  = errors.New("定时任务正在执行中")
)

// DefaultCron 调度通过 GCore.Cron 注册的函数任务和数据库中的脚本、Webhook 任务。任务的配置和启用状态以数据库为准，
// 修改后调用 Reload 生效；同一任务上一次执行尚未结束时，本次触发会被跳过
type DefaultCron struct {
	mu      sync.Mutex
	cron    *cron.Cron
	db      *gorm.DB
	logger  *zap.Logger
	jobs    map[string]*model.CronJob
	running map[uint]bool
	started bool
}

// 定时任务函数
func NewDefaultCron() *DefaultCron {
	return &DefaultCron{
		cron:    cron.New(),
		logger:  zap.NewNop(),
		jobs:    map[string]*model.CronJob{},
		running: map[uint]bool{},
	}
}

// CronNext 校验表达式并返回 from 之后的下一次执行时间，表达式永远不会触发时返回零值。
// 表达式为 6 段（秒 分 时 日 月 周，周可省略），或 @daily、@every 1h30m 等描述符
func CronNext(spec string, from time.Time) (time.Time, error) {
	schedule, err := cron.Parse(spec)
	if err != nil {
		return time.Time{}, err
	}
	return schedule.Next(from), nil
}

// Load 把注册的函数任务同步到数据库：新任务按注册时的值写入；已有任务只更新执行函数，保留页面上修改过的表达式、说明和启用状态；
// 不再注册的函数任务连同执行日志一起删除，页面上创建的任务不受影响
func (d *DefaultCron) Load(db *gorm.DB, logger *zap.Logger, jobs []*model.CronJob) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.db, d.logger = db, logger
	names := make([]string, 0, len(jobs))
	for _, job := range jobs {
		names = append(names, job.Name)
	}
	return db.Transaction(func(tx *gorm.DB) error {
		for _, job := range jobs {
			var saved model.CronJob
			err := tx.Where("name = ?", job.Name).First(&saved).Error
			switch {
			case errors.Is(err, gorm.ErrRecordNotFound):
				saved = model.CronJob{Name: job.Name, Type: model.CronJobTypeFunc, Remark: job.Remark, Func: job.Func, Cron: job.Cron, Enabled: job.Enabled}
				err = tx.Create(&saved).Error
			case err == nil && saved.Type != model.CronJobTypeFunc:
				err = fmt.Errorf("定时任务 %q 与页面上创建的任务重名", job.Name)
			case err == nil && saved.Func != job.Func:
				err = tx.Model(&saved).Update("func", job.Func).Error
			}
			if err != nil {
				return err
			}
			d.jobs[job.Name] = &model.CronJob{ID: saved.ID, Name: job.Name, Type: model.CronJobTypeFunc, Fn: job.Fn}
		}
		// 先查出 id 再删除：MySQL 不允许 DELETE 的子查询读取被删除的同一张表（Error 1093）
		stale := tx.Model(&model.CronJob{}).Where("type = ?", model.CronJobTypeFunc)
		if len(names) > 0 {
			stale = stale.Where("name NOT IN ?", names)
		}
		var staleIDs []uint
		if err := stale.Pluck("id", &staleIDs).Error; err != nil {
			return err
		}
		if len(staleIDs) == 0 {
			return nil
		}
		if err := tx.Where("job_id IN ?", staleIDs).Delete(&model.CronJobLog{}).Error; err != nil {
			return err
		}
		return tx.Delete(&model.CronJob{}, staleIDs).Error
	})
}

// Start 按数据库中已启用的任务开始调度
func (d *DefaultCron) Start() error {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.started = true
	return d.rebuild()
}

func (d *DefaultCron) Stop() {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.started = false
	d.cron.Stop()
}

// Reload 重新读取数据库中的任务配置并重建调度，调度器未启动时不做任何事
func (d *DefaultCron) Reload() error {
	d.mu.Lock()
	defer d.mu.Unlock()
	if !d.started {
		return nil
	}
	return d.rebuild()
}

// rebuild 需持有 d.mu；cron v1 不支持移除单个任务，只能整体替换调度器，正在执行的任务不受影响
func (d *DefaultCron) rebuild() error {
	d.cron.Stop()
	d.cron = cron.New()
	if d.db != nil {
		var enabled []model.CronJob
		if err := d.db.Where("enabled = ?", true).Find(&enabled).Error; err != nil {
			return err
		}
		for _, row := range enabled {
			job, ok := d.jobs[row.Name]
			if row.Type != model.CronJobTypeFunc {
				job, ok = &row, true
			}
			if !ok {
				continue
			}
			schedule, err := cron.Parse(row.Cron)
			if err != nil {
				d.logger.Error("定时任务表达式无效，已跳过", zap.String("job", row.Name), zap.String("cron", row.Cron), zap.Error(err))
				continue
			}
			d.cron.Schedule(schedule, cron.FuncJob(func() { d.runScheduled(job) }))
		}
	}
	d.cron.Start()
	return nil
}

// Trigger 在后台立即执行一次任务，不影响原有调度；页面上创建的任务按数据库中当前的配置执行
func (d *DefaultCron) Trigger(name string) error {
	job, err := d.lookup(name)
	if err != nil {
		return err
	}
	if !d.acquire(job.ID) {
		return ErrCronJobRunning
	}
	go d.execute(job, true)
	return nil
}

func (d *DefaultCron) lookup(name string) (*model.CronJob, error) {
	d.mu.Lock()
	job, ok := d.jobs[name]
	db := d.db
	d.mu.Unlock()
	if ok {
		return job, nil
	}
	if db == nil {
		return nil, ErrCronJobNotFound
	}
	job = new(model.CronJob)
	err := db.Where("name = ? AND type <> ?", name, model.CronJobTypeFunc).First(job).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, ErrCronJobNotFound
	}
	return job, err
}

func (d *DefaultCron) runScheduled(job *model.CronJob) {
	if !d.acquire(job.ID) {
		d.logger.Warn("定时任务上一次执行尚未结束，本次跳过", zap.String("job", job.Name))
		return
	}
	d.execute(job, false)
}

func (d *DefaultCron) acquire(id uint) bool {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.running[id] {
		return false
	}
	d.running[id] = true
	return true
}

// execute 需先通过 acquire 占用任务
func (d *DefaultCron) execute(job *model.CronJob, manual bool) {
	start := time.Now()
	output, errMsg := run(job)

	d.mu.Lock()
	delete(d.running, job.ID)
	db, logger := d.db, d.logger
	d.mu.Unlock()

	if errMsg != "" {
		logger.Error("定时任务执行失败", zap.String("job", job.Name), zap.String("error", errMsg))
	}
	if db == nil {
		return
	}
	log := &model.CronJobLog{
		CreatedAt: start,
		JobID:     job.ID,
		JobName:   job.Name,
		Manual:    manual,
		Success:   errMsg == "",
		Error:     errMsg,
		Output:    output,
		Duration:  time.Since(start).Milliseconds(),
	}
	if err := db.Create(log).Error; err != nil {
		logger.Error("写入定时任务执行日志失败", zap.String("job", job.Name), zap.Error(err))
	}
}

// run 执行任务并返回输出和错误信息，函数任务内 panic、脚本超时或退出码非 0、Webhook 超时或状态码非 2xx 视为执行失败
func run(job *model.CronJob) (output, errMsg string) {
	defer func() {
		if r := recover(); r != nil {
			errMsg = fmt.Sprint(r)
		}
	}()
	timeout := time.Duration(job.Timeout) * time.Second
	var err error
	switch job.Type {
	case model.CronJobTypeScript:
		output, err = RunScript(job.Interpreter, job.Script, timeout)
	case model.CronJobTypeWebhook:
		output, err = RunWebhook(job.Method, job.URL, job.Headers, job.Body, timeout)
	default:
		job.Fn()
	}
	if err != nil {
		errMsg = err.Error()
	}
	return output, errMsg
}
