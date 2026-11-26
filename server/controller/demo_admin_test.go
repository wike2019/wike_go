package controller

import (
	"path/filepath"
	"testing"

	"github.com/glebarez/sqlite"
	"github.com/wike2019/wike_core/utils"
	"gorm.io/gorm"

	"github.com/wike2019/server/model"
)

func newDemoAdminDB(t *testing.T) *gorm.DB {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(filepath.Join(t.TempDir(), "admin.db")), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	if err := model.Migrate(db); err != nil {
		t.Fatal(err)
	}
	return db
}

func loadAdmin(t *testing.T, db *gorm.DB) model.User {
	t.Helper()
	var u model.User
	if err := db.Where("username = ? AND is_admin = ?", "admin", true).First(&u).Error; err != nil {
		t.Fatalf("应存在超级管理员 admin: %v", err)
	}
	return u
}

func TestSeedAdminDemoUsesFixedPassword(t *testing.T) {
	db := newDemoAdminDB(t)
	enableDemoMode(t)
	t.Setenv("WIKE_ADMIN_PASSWORD", "")
	if err := seedAdmin(db); err != nil {
		t.Fatalf("demo 模式下未设置环境变量也应能初始化: %v", err)
	}
	if u := loadAdmin(t, db); !utils.PasswordVerify(demoAdminPassword, u.Password) {
		t.Fatal("demo 模式下 admin 的密码应为 admin888")
	}
}

func TestSeedAdminDemoEnvOverridesFixedPassword(t *testing.T) {
	db := newDemoAdminDB(t)
	enableDemoMode(t)
	t.Setenv("WIKE_ADMIN_PASSWORD", testAdminPassword)
	if err := seedAdmin(db); err != nil {
		t.Fatal(err)
	}
	u := loadAdmin(t, db)
	if !utils.PasswordVerify(testAdminPassword, u.Password) || utils.PasswordVerify(demoAdminPassword, u.Password) {
		t.Fatal("显式设置 WIKE_ADMIN_PASSWORD 时应优先使用它")
	}
}

func TestSeedAdminNonDemoStillRequiresEnv(t *testing.T) {
	db := newDemoAdminDB(t)
	t.Setenv("WIKE_ADMIN_PASSWORD", "")
	if err := seedAdmin(db); err == nil {
		t.Fatal("非 demo 模式下未设置 WIKE_ADMIN_PASSWORD 应拒绝初始化")
	}
}

func TestSeedAdminDemoReplacesLegacyDefaultPassword(t *testing.T) {
	db := newDemoAdminDB(t)
	hash, err := utils.PasswordHash(defaultAdminPassword)
	if err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&model.User{Username: "admin", Password: hash, Enabled: true, IsAdmin: true}).Error; err != nil {
		t.Fatal(err)
	}
	enableDemoMode(t)
	t.Setenv("WIKE_ADMIN_PASSWORD", "")
	if err := seedAdmin(db); err != nil {
		t.Fatal(err)
	}
	u := loadAdmin(t, db)
	if !utils.PasswordVerify(demoAdminPassword, u.Password) {
		t.Fatal("旧默认密码应被替换为 admin888")
	}
	if u.SessionVersion == 0 {
		t.Fatal("替换密码后应使旧会话失效")
	}
}

func TestSeedAdminDemoKeepsCustomAdminPassword(t *testing.T) {
	db := newDemoAdminDB(t)
	hash, err := utils.PasswordHash(testAdminPassword)
	if err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&model.User{Username: "admin", Password: hash, Enabled: true, IsAdmin: true}).Error; err != nil {
		t.Fatal(err)
	}
	enableDemoMode(t)
	t.Setenv("WIKE_ADMIN_PASSWORD", "")
	if err := seedAdmin(db); err != nil {
		t.Fatal(err)
	}
	if u := loadAdmin(t, db); !utils.PasswordVerify(testAdminPassword, u.Password) {
		t.Fatal("已有自定义密码的管理员不应被 demo 模式改动")
	}
}
