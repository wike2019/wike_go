package kernel

import (
	"errors"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/wike2019/wike_core/fxTags"
	"go.uber.org/fx"
	"go.uber.org/fx/fxtest"
)

type testConfig struct{}

func (*testConfig) Name() string     { return "cfg-name" }
func (*testConfig) Port() int        { return 8080 }
func (*testConfig) Pair() (int, int) { return 1, 2 }
func (*testConfig) Nothing()         {}

type testCtl struct {
	path string
}

func (c *testCtl) Build(r *Router, _ *GCore) {
	r.GET("", "测试接口", func(ctx *gin.Context) { ctx.String(200, c.path) })
}

func (c *testCtl) Path() string { return c.path }

func (c *testCtl) GroupName() string { return "测试" }

func TestGod(t *testing.T) {
	god := God()
	if god.Controller == nil || god.provides == nil || god.invokes == nil || god.globalMiddleware == nil ||
		god.CronJobs == nil || god.StopRun == nil {
		t.Fatalf("slices not initialized: %+v", god)
	}
	if god.gin != nil || god.cfg != nil || god.Reject {
		t.Fatalf("unexpected initial state: %+v", god)
	}
}

func TestConfig(t *testing.T) {
	god := God()
	notStruct := "x"
	ret := god.Config(&testConfig{}, &notStruct)
	if ret != god {
		t.Fatal("Config should return itself")
	}
	if len(god.supply) != 2 {
		t.Fatalf("supply = %v, want name and port only", god.supply)
	}
	found := map[interface{}]bool{}
	for _, s := range god.supply {
		found[s] = true
	}
	if !found["cfg-name"] || !found[8080] {
		t.Fatalf("supply = %v", god.supply)
	}
}

func TestConfigRequiresPointer(t *testing.T) {
	defer func() {
		if r := recover(); r != "required ptr object" {
			t.Fatalf("unexpected panic: %v", r)
		}
	}()
	God().Config(testConfig{})
}

func TestChainMethods(t *testing.T) {
	god := God()
	mw := func(c *gin.Context) {}
	stop := func() error { return nil }

	ret := god.Provide(func() int { return 1 }, func() string { return "" }).
		Invokes(func() {}).
		GlobalUse(mw, mw).
		Supply(1.5, true).
		Stop(stop)
	if ret != god {
		t.Fatal("chain methods should return itself")
	}
	if len(god.provides) != 2 || len(god.invokes) != 1 || len(god.globalMiddleware) != 2 ||
		len(god.supply) != 2 || len(god.StopRun) != 1 {
		t.Fatalf("unexpected state: provides=%d invokes=%d mw=%d supply=%d stop=%d",
			len(god.provides), len(god.invokes), len(god.globalMiddleware), len(god.supply), len(god.StopRun))
	}
}

func TestMount(t *testing.T) {
	god := God()
	god.MountWithEmpty(func() *testCtl { return &testCtl{path: "/empty"} })
	god.Mount(func(p string) *testCtl { return &testCtl{path: p} }, fxTags.ParamList(fxTags.CreateTag("ctl_path")))
	if len(god.Controller) != 2 {
		t.Fatalf("Controller = %d", len(god.Controller))
	}

	var paths []string
	app := fxtest.New(t,
		fx.Supply(fx.Annotate("/with-param", fx.ResultTags(fxTags.CreateTag("ctl_path")))),
		fx.Provide(god.Controller...),
		fx.Invoke(fx.Annotate(func(list []Controller) {
			for _, c := range list {
				paths = append(paths, c.Path())
			}
		}, fx.ParamTags(fxTags.CreateGroup(IRoutes)))),
	)
	app.RequireStart().RequireStop()

	if len(paths) != 2 {
		t.Fatalf("paths = %v", paths)
	}
	seen := map[string]bool{paths[0]: true, paths[1]: true}
	if !seen["/empty"] || !seen["/with-param"] {
		t.Fatalf("paths = %v", paths)
	}
}

func TestCron(t *testing.T) {
	god := God()
	fn := func() {}
	god.Cron("@every 1s", fn, "job-a", "任务A", true).Cron("0 0 3 * * *", fn, "job-b", "", false)
	if len(god.CronJobs) != 2 {
		t.Fatalf("CronJobs = %v", god.CronJobs)
	}
	if job := god.CronJobs[0]; job.Name != "job-a" || job.Cron != "@every 1s" || job.Remark != "任务A" ||
		!job.Enabled || job.Fn == nil || job.Func == "" {
		t.Fatalf("job = %+v", job)
	}
	if god.CronJobs[1].Enabled {
		t.Fatal("job-b should be disabled")
	}

	for _, c := range []struct{ spec, name string }{
		{"@every 3s", "job-a"},
		{"bad spec", "job-c"},
	} {
		func() {
			defer func() {
				if r := recover(); r == nil {
					t.Fatalf("expected panic for Cron(%q, %q)", c.spec, c.name)
				}
			}()
			god.Cron(c.spec, fn, c.name, "", true)
		}()
	}
}

func TestStopOrder(t *testing.T) {
	god := God()
	var order []int
	god.Stop(func() error { order = append(order, 1); return nil }).
		Stop(func() error { order = append(order, 2); return errors.New("x") })
	for _, f := range god.StopRun {
		_ = f()
	}
	if len(order) != 2 || order[0] != 1 || order[1] != 2 {
		t.Fatalf("order = %v", order)
	}
}
