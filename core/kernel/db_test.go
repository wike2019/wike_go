package kernel

import (
	"testing"

	mysqlDriver "github.com/go-sql-driver/mysql"
	"github.com/wike2019/wike_core/model"
)

func TestNewDefaultCron(t *testing.T) {
	c := NewDefaultCron()
	if c == nil || c.cron == nil || c.jobs == nil || c.running == nil {
		t.Fatal("cron not initialized")
	}
}

func TestInitDb(t *testing.T) {
	chdirWithDBDir(t)
	db := InitDb()
	if db == nil || db.DB == nil {
		t.Fatal("db not initialized")
	}
	if !db.DB.Migrator().HasTable(&model.CronJob{}) || !db.DB.Migrator().HasTable(&model.CronJobLog{}) {
		t.Fatal("cron tables not migrated")
	}
}

func TestInitDbRebuildsLegacyCronTable(t *testing.T) {
	chdirWithDBDir(t)
	db := InitDb()
	if err := db.DB.Migrator().DropTable(&model.CronJob{}); err != nil {
		t.Fatal(err)
	}
	if err := db.DB.Exec("CREATE TABLE `cron_jobs` (`name` text,`func` text,`cron` text)").Error; err != nil {
		t.Fatal(err)
	}
	db = InitDb()
	if !db.DB.Migrator().HasColumn(&model.CronJob{}, "id") {
		t.Fatal("legacy cron_jobs table not rebuilt")
	}
	if err := db.DB.Create(&model.CronJob{Name: "x", Cron: "@daily"}).Error; err != nil {
		t.Fatalf("insert into rebuilt table: %v", err)
	}
}

func TestMysqlDSN(t *testing.T) {
	cfg := newTestViper(t, map[string]interface{}{
		"mysql.host":     "127.0.0.1",
		"mysql.port":     3306,
		"mysql.user":     "root",
		"mysql.password": "p@ss/w:rd",
		"mysql.database": "wike_core",
	})
	c, err := mysqlDriver.ParseDSN(MysqlDSN(cfg))
	if err != nil {
		t.Fatal(err)
	}
	if c.Addr != "127.0.0.1:3306" || c.User != "root" || c.Passwd != "p@ss/w:rd" || c.DBName != "wike_core" || !c.ParseTime || c.Params["charset"] != "utf8mb4" {
		t.Fatalf("unexpected dsn config: %+v", c)
	}
}

func TestInitDbConnectFailure(t *testing.T) {
	t.Chdir(t.TempDir())
	defer func() {
		if r := recover(); r == nil {
			t.Fatal("expected panic when ./db directory is missing")
		}
	}()
	InitDb()
}
