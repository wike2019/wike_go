package kernel

import (
	"errors"
	"fmt"
	"net"
	"time"

	"github.com/glebarez/sqlite"
	mysqlDriver "github.com/go-sql-driver/mysql"
	"github.com/spf13/viper"
	"github.com/wike2019/wike_core/model"
	"gorm.io/driver/mysql"
	"gorm.io/gorm"
)

// CoreDb 为核心数据所在的 SQLite
type CoreDb struct {
	DB *gorm.DB
}

// BizDb 为新增业务数据所在的 MySQL，连接参数见配置项 mysql；只在有组件依赖它时才会建立连接。
// mysql.enabled 为 false 时 DB 为 nil，依赖它的功能需自行提示不可用
type BizDb struct {
	DB *gorm.DB
}

// ErrMysqlDisabled 表示配置中关闭了 MySQL
var ErrMysqlDisabled = errors.New("未启用 MySQL，请修改配置文件：将 mysql.enabled 设为 true 并填写连接信息后重启服务")

func InitDb() *CoreDb {
	dbSqlite, err := gorm.Open(sqlite.Open("./db/core.db"), &gorm.Config{})
	if err != nil {
		panic("failed to connect database")
	}
	// 旧版 cron_jobs 没有主键且 SQLite 无法补加主键列；表中只有启动时从代码同步的注册信息，删掉重建不丢数据
	if m := dbSqlite.Migrator(); m.HasTable(&model.CronJob{}) && !m.HasColumn(&model.CronJob{}, "id") {
		if err := m.DropTable(&model.CronJob{}); err != nil {
			panic("failed to drop legacy cron_jobs table")
		}
	}
	err = dbSqlite.AutoMigrate(&model.CronJob{}, &model.CronJobLog{}, &model.Api{})
	if err != nil {
		panic("failed to migrate database")
	}

	return &CoreDb{
		DB: dbSqlite,
	}
}

func InitBizDb(cfg *viper.Viper) *BizDb {
	if !ComponentEnabled(cfg, "mysql") {
		return &BizDb{}
	}
	db, err := openMysql(cfg)
	if err != nil {
		panic(fmt.Sprintf("failed to connect mysql: %v", err))
	}
	return &BizDb{DB: db}
}

func openMysql(cfg *viper.Viper) (*gorm.DB, error) {
	if cfg.GetString("mysql.host") == "" || cfg.GetString("mysql.database") == "" {
		return nil, errors.New("mysql.host 和 mysql.database 未配置")
	}
	db, err := gorm.Open(mysql.Open(MysqlDSN(cfg)), &gorm.Config{})
	if err != nil {
		return nil, err
	}
	sqlDB, err := db.DB()
	if err != nil {
		return nil, err
	}
	if n := cfg.GetInt("mysql.max_open_conns"); n > 0 {
		sqlDB.SetMaxOpenConns(n)
	}
	if n := cfg.GetInt("mysql.max_idle_conns"); n > 0 {
		sqlDB.SetMaxIdleConns(n)
	}
	if d := cfg.GetDuration("mysql.conn_max_lifetime"); d > 0 {
		sqlDB.SetConnMaxLifetime(d)
	}
	return db, nil
}

// MysqlDSN 按配置项 mysql 生成 go-sql-driver/mysql 的连接串
func MysqlDSN(cfg *viper.Viper) string {
	port := cfg.GetString("mysql.port")
	if port == "" {
		port = "3306"
	}
	c := mysqlDriver.NewConfig()
	c.Net = "tcp"
	c.Addr = net.JoinHostPort(cfg.GetString("mysql.host"), port)
	c.User = cfg.GetString("mysql.user")
	c.Passwd = cfg.GetString("mysql.password")
	c.DBName = cfg.GetString("mysql.database")
	c.ParseTime = true
	c.Loc = time.Local
	c.Params = map[string]string{"charset": "utf8mb4"}
	return c.FormatDSN()
}
