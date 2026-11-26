package kernel

import (
	"context"
	"fmt"
	"net"
	"net/http"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/spf13/viper"
	"go.uber.org/fx"
	"go.uber.org/zap"
)

func (this *GCore) NewHTTPServer(ControllerList []Controller, db *CoreDb, lc fx.Lifecycle, zap *zap.Logger, cfg *viper.Viper, defaultCron *DefaultCron) *http.Server {

	this.cfg = cfg
	this.db = db
	this.Zap = zap
	r := gin.New()
	if err := r.SetTrustedProxies(cfg.GetStringSlice("trusted_proxies")); err != nil {
		panic("invalid trusted_proxies: " + err.Error())
	}
	this.gin = r //缓存gin
	maxMultipartMemoryMB := cfg.GetInt64("max_multipart_memory")
	if maxMultipartMemoryMB <= 0 {
		maxMultipartMemoryMB = 20
	}
	this.gin.MaxMultipartMemory = maxMultipartMemoryMB << 20 // 单次上传总文件最大大小
	// Apply limits before any logging/auth middleware can consume a request body.
	maxBody := cfg.GetInt64("max_body_bytes")
	if maxBody <= 0 {
		maxBody = 1 << 20
	}
	if this.bodyLimits == nil {
		this.bodyLimits = map[string]int64{}
	}
	this.gin.Use(limitBodySize(maxBody, this.bodyLimits))
	this.gin.Use(this.globalMiddleware...)
	//健康检查路由
	r.GET("/api/v1/health", func(c *gin.Context) {
		c.String(200, "ok")
	})
	//获取唯一token路由
	r.GET("/api/v1/token", func(c *gin.Context) {
		token := uuid.NewString()
		c.String(200, token)
	})
	var apiRoutes []ApiRoute
	for _, ctrl := range ControllerList {
		apiRoutes = append(apiRoutes, BuildController(r, ctrl, this)...)
	}
	if db != nil && db.DB != nil {
		result, err := this.SyncApis(db.DB, apiRoutes)
		if err != nil {
			panic("failed to sync apis: " + err.Error())
		}
		zap.Info(fmt.Sprintf("api synced: %d total, %d created, %d updated, %d removed",
			len(apiRoutes), result.Created, result.Updated, result.Removed))
		if err := defaultCron.Load(db.DB, zap, this.CronJobs); err != nil {
			panic("failed to sync cron jobs: " + err.Error())
		}
	}
	srv := &http.Server{
		Addr:              ":" + cfg.GetString("port"),
		Handler:           SPAHandler(this.gin, this.spa),
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       30 * time.Second,
		WriteTimeout:      30 * time.Second,
		IdleTimeout:       60 * time.Second,
	}

	lc.Append(fx.Hook{
		OnStart: func(ctx context.Context) error {
			ln, err := net.Listen("tcp", srv.Addr)
			if err != nil {
				zap.Error(err.Error())
				return err
			}
			zap.Debug(fmt.Sprintf("Starting HTTP server at %s", srv.Addr))
			go func() {
				if err := srv.Serve(ln); err != nil && err != http.ErrServerClosed {
					zap.Error(fmt.Sprintf("HTTP server listen: %s\n", err))
				}
			}()
			if err := defaultCron.Start(); err != nil {
				zap.Error(fmt.Sprintf("start cron failed: %s", err))
			}
			return nil
		},
		OnStop: func(ctx context.Context) error {
			//清理资源
			defer zap.Sync()
			ctx, cancel := context.WithTimeout(ctx, time.Second*10)
			defer cancel()
			this.Reject = true
			defaultCron.Stop()
			srv.Shutdown(ctx)
			for _, stopJob := range this.StopRun {
				err := stopJob()
				if err != nil {
					zap.Error(fmt.Sprintf("stop func is error: %s\n", err))
				}
			}
			return nil
		},
	})
	return srv
}
