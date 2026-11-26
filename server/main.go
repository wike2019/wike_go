package main

import (
	"fmt"
	"time"

	"github.com/wike2019/wike_core/func/cache"
	memcache "github.com/wike2019/wike_core/func/cache/memory"
	rediscache "github.com/wike2019/wike_core/func/cache/redis"
	"github.com/wike2019/wike_core/func/config"
	"github.com/wike2019/wike_core/fxTags"
	"github.com/wike2019/wike_core/kernel"

	"github.com/wike2019/server/auth"
	"github.com/wike2019/server/controller"
	"github.com/wike2019/server/demodata"
	"github.com/wike2019/server/geoip"
	"github.com/wike2019/server/knowledge"
	"github.com/wike2019/server/monitor"
	"github.com/wike2019/server/redis"
	"github.com/wike2019/server/static"
	"github.com/wike2019/server/workflow"
)

func main() {
	g := kernel.God()
	g.SPA(static.FS())
	httpStats := monitor.NewHTTPRecorder()
	g.GlobalUse(httpStats.Middleware(), kernel.CustomRecover(g))
	g.Supply(httpStats)
	// demo: true 时在迁移完成后写入一次演示数据，写请求的拒绝见 controller/demo.go
	g.Invokes(demodata.Invoke)

	g.Provide(
		config.Config,
		redis.InitRedis,
		auth.NewSession,
		geoip.NewLocator,
		monitor.New,
		knowledge.NewService,
		workflow.NewService,
		fxTags.CreateInterFace(memcache.NewCache, new(cache.Cacher), fxTags.CreateTag("cache_memory"), nil),
		fxTags.CreateInterFace(rediscache.NewCache, new(cache.Cacher), fxTags.CreateTag("cache_redis"), nil),
		fxTags.Create(cache.ServiceCache, "", fxTags.ParamList(fxTags.CreateTag("cache_redis"))),
	).MountWithEmpty(controller.NewAuthController).
		MountWithEmpty(controller.NewMenuController).
		MountWithEmpty(controller.NewRoleController).
		MountWithEmpty(controller.NewApiController).
		MountWithEmpty(controller.NewDeptController).
		MountWithEmpty(controller.NewUserController).
		MountWithEmpty(controller.NewDictionaryController).
		MountWithEmpty(controller.NewDictionaryDetailController).
		MountWithEmpty(controller.NewSettingController).
		MountWithEmpty(controller.NewOperationLogController).
		MountWithEmpty(controller.NewLoginLogController).
		MountWithEmpty(controller.NewOnlineController).
		MountWithEmpty(controller.NewServerController).
		MountWithEmpty(controller.NewMonitorController).
		MountWithEmpty(controller.NewFileLogController).
		MountWithEmpty(controller.NewMeetingController).
		MountWithEmpty(controller.NewSqlTemplateController).
		MountWithEmpty(controller.NewAIChatController).
		MountWithEmpty(controller.NewKnowledgeController).
		MountWithEmpty(controller.NewWorkflowDesignController).
		MountWithEmpty(controller.NewWorkflowController).
		MountWithEmpty(controller.NewWorkflowMonitorController).
		MountWithEmpty(controller.NewMailController).
		MountWithEmpty(controller.NewCronJobController).Cron("1 * * * * *", func() {
		fmt.Println("cron job" + time.Now().Format("2006-01-02 15:04:05"))
	}, "定时任务一", "", true).
		Cron("* * * * * *", func() {
			fmt.Println("cron job2" + time.Now().Format("2006-01-02 15:04:05"))
		}, "定时任务二", "", true).
		Run()
}
