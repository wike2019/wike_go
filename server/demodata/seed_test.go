package demodata

import (
	"path/filepath"
	"testing"

	"github.com/glebarez/sqlite"
	"gorm.io/gorm"

	"github.com/wike2019/server/model"
)

func newTestDB(t *testing.T) *gorm.DB {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(filepath.Join(t.TempDir(), "demo.db")), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	return db
}

func countOf(t *testing.T, db *gorm.DB, table any, where string, args ...any) int64 {
	t.Helper()
	var n int64
	q := db.Model(table)
	if where != "" {
		q = q.Where(where, args...)
	}
	if err := q.Count(&n).Error; err != nil {
		t.Fatal(err)
	}
	return n
}

func TestSeedCreatesData(t *testing.T) {
	db := newTestDB(t)
	if err := Seed(db); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		name  string
		table any
		min   int64
	}{
		{"部门", &model.Dept{}, 5},
		{"用户", &model.User{}, 10},
		{"角色", &model.Role{}, 3},
		{"字典", &model.Dictionary{}, 3},
		{"字典项", &model.DictionaryDetail{}, 10},
		{"登录日志", &model.LoginLog{}, 50},
		{"操作日志", &model.OperationLog{}, 50},
	} {
		if n := countOf(t, db, c.table, ""); n < c.min {
			t.Errorf("%s至少应有 %d 条，得到 %d", c.name, c.min, n)
		}
	}
}

func TestSeedIsIdempotent(t *testing.T) {
	db := newTestDB(t)
	if err := Seed(db); err != nil {
		t.Fatal(err)
	}
	users := countOf(t, db, &model.User{}, "")
	logs := countOf(t, db, &model.OperationLog{}, "")
	if err := Seed(db); err != nil {
		t.Fatal(err)
	}
	if n := countOf(t, db, &model.User{}, ""); n != users {
		t.Errorf("重复执行后用户数应保持 %d，得到 %d", users, n)
	}
	if n := countOf(t, db, &model.OperationLog{}, ""); n != logs {
		t.Errorf("重复执行后操作日志数应保持 %d，得到 %d", logs, n)
	}
}

func TestSeedNeverCreatesAdminOrEmptyPassword(t *testing.T) {
	db := newTestDB(t)
	if err := Seed(db); err != nil {
		t.Fatal(err)
	}
	if n := countOf(t, db, &model.User{}, "is_admin = ?", true); n != 0 {
		t.Errorf("假数据不应包含超级管理员，得到 %d 个", n)
	}
	if n := countOf(t, db, &model.User{}, "password = ''"); n != 0 {
		t.Errorf("假用户的密码哈希不应为空，得到 %d 个", n)
	}
}

func TestSeedSkipsWhenMarked(t *testing.T) {
	db := newTestDB(t)
	if err := model.Migrate(db); err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&model.Setting{Key: model.SettingDemoSeeded, Value: "true"}).Error; err != nil {
		t.Fatal(err)
	}
	if err := Seed(db); err != nil {
		t.Fatal(err)
	}
	if n := countOf(t, db, &model.User{}, ""); n != 0 {
		t.Errorf("已有标记时不应再写入假数据，得到 %d 个用户", n)
	}
}
