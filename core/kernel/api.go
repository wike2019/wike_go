package kernel

import (
	"fmt"

	"github.com/wike2019/wike_core/model"
	"gorm.io/gorm"
)

// ApiRemovedHook 在同步事务内、删除已下线 API 之前调用，用于清理引用这些 API 的数据（如角色授权），
// 必须在同一事务内清理，否则新插入的 API 可能复用旧 ID 而继承旧授权
type ApiRemovedHook func(tx *gorm.DB, ids []uint) error

type ApiSyncResult struct {
	Created int
	Updated int
	Removed int
}

func (this *GCore) OnApiRemoved(hook ApiRemovedHook) *GCore {
	this.apiRemovedHooks = append(this.apiRemovedHooks, hook)
	return this
}

// SyncApis 以 routes 为准同步 API 表：新增缺失的、更新分组和简介有变化的、删除已不存在的
func (this *GCore) SyncApis(db *gorm.DB, routes []ApiRoute) (ApiSyncResult, error) {
	var result ApiSyncResult
	wanted := make(map[string]ApiRoute, len(routes))
	for _, route := range routes {
		key := apiKey(route.Method, route.Path)
		if _, dup := wanted[key]; dup {
			return result, fmt.Errorf("duplicate api route %s", key)
		}
		wanted[key] = route
	}

	err := db.Transaction(func(tx *gorm.DB) error {
		var existing []model.Api
		if err := tx.Find(&existing).Error; err != nil {
			return err
		}
		current := make(map[string]model.Api, len(existing))
		var removed []uint
		for _, api := range existing {
			key := apiKey(api.Method, api.Path)
			if _, ok := wanted[key]; ok {
				current[key] = api
			} else {
				removed = append(removed, api.ID)
			}
		}

		if len(removed) > 0 {
			for _, hook := range this.apiRemovedHooks {
				if err := hook(tx, removed); err != nil {
					return err
				}
			}
			if err := tx.Delete(&model.Api{}, removed).Error; err != nil {
				return err
			}
		}

		var created []model.Api
		for _, route := range routes {
			api, ok := current[apiKey(route.Method, route.Path)]
			if !ok {
				created = append(created, model.Api{
					Path:        route.Path,
					Method:      route.Method,
					Group:       route.Group,
					Description: route.Description,
				})
				continue
			}
			if api.Group == route.Group && api.Description == route.Description {
				continue
			}
			if err := tx.Model(&api).Updates(map[string]any{
				"api_group":   route.Group,
				"description": route.Description,
			}).Error; err != nil {
				return err
			}
			result.Updated++
		}
		if len(created) > 0 {
			if err := tx.Create(&created).Error; err != nil {
				return err
			}
		}
		result.Created = len(created)
		result.Removed = len(removed)
		return nil
	})
	if err != nil {
		return ApiSyncResult{}, err
	}
	return result, nil
}

func apiKey(method, path string) string {
	return method + " " + path
}
