package kernel

import (
	"io/fs"

	"github.com/gin-gonic/gin"
	"github.com/spf13/viper"
	"github.com/wike2019/wike_core/fxTags"
	"github.com/wike2019/wike_core/model"
	"go.uber.org/fx"
	"go.uber.org/zap"
)

type Controller interface {
	Build(r *Router, GCore *GCore)
	Path() string
	GroupName() string // API 分组名称，该控制器注册的路由都归入此分组
}

type GCore struct {
	gin              *gin.Engine //gin引擎
	app              *fx.App     //依赖注入
	provides         []interface{}
	supply           []interface{}
	invokes          []interface{}
	Controller       []interface{}
	globalMiddleware []gin.HandlerFunc
	CronJobs         []*model.CronJob
	StopRun          []func() error
	apiRemovedHooks  []ApiRemovedHook
	Reject           bool
	bodyLimits       map[string]int64
	cfg              *viper.Viper
	db               *CoreDb
	Zap              *zap.Logger
	spa              fs.FS
}

func God() *GCore {
	//初始化核心对象
	return &GCore{
		gin:              nil,
		Controller:       make([]interface{}, 0),
		provides:         make([]interface{}, 0),
		invokes:          make([]interface{}, 0),
		globalMiddleware: make([]gin.HandlerFunc, 0),
		CronJobs:         make([]*model.CronJob, 0),
		StopRun:          make([]func() error, 0),
		cfg:              nil,
	}
}
func (this *GCore) Run() {

	//通过依赖注入调用启动函数
	this.app = fx.New(
		fx.NopLogger,
		Module, //基础设施：日志、定时器、数据库，并启动 http 服务
		fx.Provide(fx.Annotate(
			this.NewHTTPServer,
			fx.ParamTags(fxTags.CreateGroup(IRoutes)), //将路由接口组注入进来
		)),
		fx.Supply(this.supply...),      //注册supply
		fx.Provide(this.provides...),   //注册 provides
		fx.Invoke(this.invokes...),     //注册 invokes
		fx.Provide(this.Controller...), //注册 路由
		fx.Supply(this),
	)
	this.app.Run() //启动app
}
