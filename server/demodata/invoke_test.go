package demodata

import (
	"testing"

	"github.com/spf13/viper"
	"github.com/wike2019/wike_core/kernel"

	"github.com/wike2019/server/model"
)

func TestInvokeSkipsWhenDemoOff(t *testing.T) {
	db := newTestDB(t)
	cfg := viper.New()
	if err := Invoke(&kernel.CoreDb{DB: db}, cfg); err != nil {
		t.Fatal(err)
	}
	if db.Migrator().HasTable(&model.User{}) {
		t.Fatal("未开启 demo 时不应创建表或写入演示数据")
	}
}

func TestInvokeSeedsWhenDemoOn(t *testing.T) {
	db := newTestDB(t)
	cfg := viper.New()
	cfg.Set("demo", true)
	if err := Invoke(&kernel.CoreDb{DB: db}, cfg); err != nil {
		t.Fatal(err)
	}
	if n := countOf(t, db, &model.User{}, ""); n == 0 {
		t.Fatal("开启 demo 后应写入演示用户")
	}
}
