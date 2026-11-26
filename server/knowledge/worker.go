package knowledge

import (
	"context"
	"errors"
	"fmt"
	"runtime/debug"
	"time"

	"go.uber.org/zap"
	"gorm.io/gorm"

	"github.com/wike2019/server/model"
)

const (
	taskLease       = 5 * time.Minute
	taskMaxAttempts = 3
	pollInterval    = 3 * time.Second
	uploadTTL       = 24 * time.Hour
)

// permanentError 表示重试也不会成功的错误，任务直接失败
type permanentError struct{ err error }

func (e permanentError) Error() string { return e.err.Error() }
func (e permanentError) Unwrap() error { return e.err }

func permanent(err error) error { return permanentError{err} }

func (s *Service) worker() {
	defer s.wg.Done()
	for {
		task, ok := s.claim()
		if !ok {
			select {
			case <-s.ctx.Done():
				return
			case <-s.wake:
			case <-time.After(pollInterval):
			}
			continue
		}
		s.run(task)
		if s.ctx.Err() != nil {
			return
		}
	}
}

// claim 领取一个到期的任务；运行中但租约过期的任务（进程崩溃遗留）也会被重新领取。多实例部署时靠条件更新保证只有一个实例领到
func (s *Service) claim() (model.KbTask, bool) {
	now := time.Now()
	var candidates []model.KbTask
	err := s.db.Where("(status = ? AND run_at <= ?) OR (status = ? AND locked_until < ?)",
		model.KbTaskPending, now, model.KbTaskRunning, now).Order("id").Limit(5).Find(&candidates).Error
	if err != nil {
		if s.ctx.Err() == nil {
			s.log.Warn("读取知识库任务失败", zap.Error(err))
		}
		return model.KbTask{}, false
	}
	for _, t := range candidates {
		lease := now.Add(taskLease)
		res := s.db.Model(&model.KbTask{}).Where("id = ? AND status = ? AND attempts = ?", t.ID, t.Status, t.Attempts).
			Updates(map[string]any{"status": model.KbTaskRunning, "locked_until": lease, "attempts": t.Attempts + 1})
		if res.Error == nil && res.RowsAffected == 1 {
			t.Status, t.LockedUntil, t.Attempts = model.KbTaskRunning, &lease, t.Attempts+1
			return t, true
		}
	}
	return model.KbTask{}, false
}

func (s *Service) run(task model.KbTask) {
	ctx, cancel := context.WithCancel(s.ctx)
	defer cancel()
	go func() {
		ticker := time.NewTicker(taskLease / 3)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				_ = s.db.Model(&model.KbTask{}).Where("id = ? AND status = ?", task.ID, model.KbTaskRunning).
					Update("locked_until", time.Now().Add(taskLease)).Error
			}
		}
	}()
	err := s.execute(ctx, task)
	if s.ctx.Err() != nil && err != nil {
		// 服务关闭导致的中断，留给下次启动时重新领取
		_ = s.db.Model(&model.KbTask{}).Where("id = ?", task.ID).
			Updates(map[string]any{"status": model.KbTaskPending, "attempts": task.Attempts - 1, "run_at": time.Now()}).Error
		return
	}
	if err == nil {
		_ = s.db.Model(&model.KbTask{}).Where("id = ?", task.ID).
			Updates(map[string]any{"status": model.KbTaskDone, "error": "", "locked_until": nil}).Error
		return
	}
	msg := truncate(err.Error(), 480)
	var perm permanentError
	if !errors.As(err, &perm) && task.Attempts < taskMaxAttempts {
		delay := time.Duration(30<<task.Attempts) * time.Second
		s.log.Warn("知识库任务失败，稍后重试", zap.Uint("task", task.ID), zap.String("type", task.Type), zap.Error(err))
		_ = s.db.Model(&model.KbTask{}).Where("id = ?", task.ID).
			Updates(map[string]any{"status": model.KbTaskPending, "error": msg, "run_at": time.Now().Add(delay), "locked_until": nil}).Error
		return
	}
	s.log.Error("知识库任务失败", zap.Uint("task", task.ID), zap.String("type", task.Type), zap.Error(err))
	_ = s.db.Model(&model.KbTask{}).Where("id = ?", task.ID).
		Updates(map[string]any{"status": model.KbTaskFailed, "error": msg, "locked_until": nil}).Error
	s.onTaskFailed(task, msg)
}

func (s *Service) execute(ctx context.Context, task model.KbTask) (err error) {
	defer func() {
		if p := recover(); p != nil {
			s.log.Error("知识库任务崩溃", zap.Any("panic", p), zap.ByteString("stack", debug.Stack()))
			err = permanent(fmt.Errorf("任务异常：%v", p))
		}
	}()
	switch task.Type {
	case model.KbTaskParseUpload:
		return s.parseUpload(ctx, task.RefID)
	case model.KbTaskBuildVersion:
		return s.buildVersion(ctx, task.RefID)
	case model.KbTaskDeleteVersion:
		return s.purgeVersionIndex(ctx, task)
	case model.KbTaskDeleteDoc:
		return s.purgeDoc(ctx, task)
	case model.KbTaskDeleteKb:
		return s.purgeKb(ctx, task)
	}
	return permanent(fmt.Errorf("未知的任务类型：%s", task.Type))
}

// onTaskFailed 把最终失败写回对应的上传或版本，页面据此显示原因并允许重试
func (s *Service) onTaskFailed(task model.KbTask, msg string) {
	switch task.Type {
	case model.KbTaskParseUpload:
		_ = s.db.Model(&model.KbUpload{}).Where("id = ?", task.RefID).
			Updates(map[string]any{"status": model.KbUploadFailed, "error": msg}).Error
	case model.KbTaskBuildVersion:
		s.failVersion(task.RefID, msg)
	}
}

// janitor 定期清理过期的上传草稿、已完成的任务和不再被引用的图片
func (s *Service) janitor() {
	defer s.wg.Done()
	ticker := time.NewTicker(10 * time.Minute)
	defer ticker.Stop()
	for {
		select {
		case <-s.ctx.Done():
			return
		case <-ticker.C:
			s.cleanup()
		}
	}
}

func (s *Service) cleanup() {
	cutoff := time.Now().Add(-uploadTTL)
	var uploads []model.KbUpload
	if err := s.db.Where("updated_at < ? AND status <> ?", cutoff, model.KbUploadParsing).Limit(100).Find(&uploads).Error; err != nil {
		return
	}
	for _, u := range uploads {
		if err := s.discardUpload(u); err != nil {
			s.log.Warn("清理知识库上传失败", zap.Uint("upload", u.ID), zap.Error(err))
		}
	}
	_ = s.db.Where("status = ? AND updated_at < ?", model.KbTaskDone, time.Now().Add(-7*24*time.Hour)).Delete(&model.KbTask{}).Error
	s.collectImages()
}

// collectImages 删除一天前创建、已没有任何版本或草稿引用的图片
func (s *Service) collectImages() {
	var images []model.KbImage
	err := s.db.Where("created_at < ? AND NOT EXISTS (SELECT 1 FROM kb_image_refs r WHERE r.image_id = kb_images.id)",
		time.Now().Add(-uploadTTL)).Limit(200).Find(&images).Error
	if err != nil {
		return
	}
	for _, img := range images {
		err := s.db.Transaction(func(tx *gorm.DB) error {
			res := tx.Where("id = ? AND NOT EXISTS (SELECT 1 FROM kb_image_refs r WHERE r.image_id = ?)", img.ID, img.ID).Delete(&model.KbImage{})
			if res.Error != nil || res.RowsAffected == 0 {
				return res.Error
			}
			return s.store.Delete(img.StorageKey)
		})
		if err != nil {
			s.log.Warn("清理知识库图片失败", zap.Uint("image", img.ID), zap.Error(err))
		}
	}
}
