package kernel

import (
	"fmt"
	"net/http"
	"reflect"
	"runtime"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/wike2019/wike_core/fxTags"
	"github.com/wike2019/wike_core/model"
	"go.uber.org/fx"
)

var Module = fx.Module("infra",
	fx.Provide(NewLogger),      //日志
	fx.Provide(NewDefaultCron), //定时器任务
	fx.Invoke(func(*http.Server) {}),
	fx.Provide(InitDb),
	fx.Provide(InitBizDb),
)

// 用于没有参数的依赖注入
func (this *GCore) Config(cfgs ...interface{}) *GCore {
	for _, cfg := range cfgs {
		t := reflect.TypeOf(cfg)
		if t.Kind() != reflect.Ptr {
			panic("required ptr object") //必须是指针对象
		}
		if t.Elem().Kind() != reflect.Struct {
			continue
		} //处理依赖注入 (new)
		v := reflect.ValueOf(cfg)
		for i := 0; i < t.NumMethod(); i++ {
			method := v.Method(i)
			callRet := method.Call(nil)

			if callRet != nil && len(callRet) == 1 {
				this.supply = append(this.supply, callRet[0].Interface())
			}
		}
	}
	return this
}

// 用于有注入参数的依赖注入
func (this *GCore) Provide(list ...interface{}) *GCore {
	this.provides = append(this.provides, list...)
	return this
}

// 用于主动调用
func (this *GCore) Invokes(list ...interface{}) *GCore {
	this.invokes = append(this.invokes, list...)
	return this
}

// BodyLimit 为单个路由设置请求体上限，覆盖 max_body_bytes；path 为完整路由模板，如 /api/v1/files/:id。
// 需在控制器 Build 中调用，服务启动后不能再修改
func (this *GCore) BodyLimit(method, path string, max int64) *GCore {
	if this == nil {
		return nil
	}
	if this.bodyLimits == nil {
		this.bodyLimits = map[string]int64{}
	}
	this.bodyLimits[method+" "+path] = max
	return this
}

// 用于注册全局中间件
func (this *GCore) GlobalUse(middleware ...gin.HandlerFunc) *GCore {
	this.globalMiddleware = append(this.globalMiddleware, middleware...)
	return this
}

// 用于挂载带参数控制器
func (this *GCore) Mount(class interface{}, params []string) *GCore {
	this.Controller = append(this.Controller, fxTags.CreateInterFace(class, new(Controller), fxTags.CreateGroup(IRoutes), params))
	return this
}

// 用于挂载不带参数控制器
func (this *GCore) MountWithEmpty(class interface{}) *GCore {
	this.Controller = append(this.Controller, fxTags.CreateInterFace(class, new(Controller), fxTags.CreateGroup(IRoutes), []string{}))
	return this
}

// 用于挂载已经存在带对象
func (this *GCore) Supply(supply ...interface{}) *GCore {
	this.supply = append(this.supply, supply...)
	return this
}

// 用于添加定时任务，需在控制器 Build 结束前调用；spec、remark、enabled 只在任务首次入库时使用，之后以页面上的修改为准
func (this *GCore) Cron(spec string, cmd func(), name, remark string, enabled bool) *GCore {
	for _, job := range this.CronJobs {
		if job.Name == name {
			panic(fmt.Sprintf("cron job name %q already exists", name))
		}
	}
	if _, err := CronNext(spec, time.Now()); err != nil {
		panic(fmt.Sprintf("cron job %q has invalid spec %q: %v", name, spec, err))
	}
	this.CronJobs = append(this.CronJobs, &model.CronJob{
		Name:    name,
		Remark:  remark,
		Cron:    spec,
		Enabled: enabled,
		Fn:      cmd,
		Func:    runtime.FuncForPC(reflect.ValueOf(cmd).Pointer()).Name(),
	})
	return this
}
func (this *GCore) Stop(job func() error) *GCore {
	this.StopRun = append(this.StopRun, job)
	return this
}
