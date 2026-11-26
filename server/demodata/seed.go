// Package demodata 为 demo 模式写入一次性的演示数据：部门、角色、用户、字典以及登录和操作日志。
// 演示用户的密码是随机哈希，没有人知道明文，不能用来登录；这里也不会创建超级管理员。
package demodata

import (
	"crypto/rand"
	"encoding/hex"
	"fmt"

	"gorm.io/gorm"

	"github.com/wike2019/server/model"
	"github.com/wike2019/wike_core/utils"
)

// Seed 首次调用时写入演示数据；settings 中已有 demo_seeded 标记时直接返回。
// 同名的用户、角色、字典已存在时沿用现有记录，不会修改它们
func Seed(db *gorm.DB) error {
	if err := model.Migrate(db); err != nil {
		return fmt.Errorf("failed to migrate demo tables: %w", err)
	}
	var marked int64
	if err := db.Model(&model.Setting{}).Where(&model.Setting{Key: model.SettingDemoSeeded}).Count(&marked).Error; err != nil {
		return fmt.Errorf("failed to check demo marker: %w", err)
	}
	if marked > 0 {
		return nil
	}
	hash, err := unusablePasswordHash()
	if err != nil {
		return fmt.Errorf("failed to build demo password hash: %w", err)
	}
	return db.Transaction(func(tx *gorm.DB) error {
		users, err := seedOrg(tx, hash)
		if err != nil {
			return fmt.Errorf("failed to seed org data: %w", err)
		}
		if err := seedDictionaries(tx); err != nil {
			return fmt.Errorf("failed to seed dictionaries: %w", err)
		}
		if err := seedLogs(tx, users); err != nil {
			return fmt.Errorf("failed to seed logs: %w", err)
		}
		return tx.Create(&model.Setting{Key: model.SettingDemoSeeded, Value: "true"}).Error
	})
}

// unusablePasswordHash 对一个随机口令做哈希后丢弃明文，所有演示用户共用这一个哈希
func unusablePasswordHash() (string, error) {
	raw := make([]byte, 32)
	if _, err := rand.Read(raw); err != nil {
		return "", err
	}
	return utils.PasswordHash(hex.EncodeToString(raw))
}
