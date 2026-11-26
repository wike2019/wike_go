package kernel

import (
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"strconv"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/wike2019/wike_core/model"
	"go.uber.org/fx"
	"go.uber.org/fx/fxtest"
)

func freePort(t *testing.T) string {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	return strconv.Itoa(ln.Addr().(*net.TCPAddr).Port)
}

type cronCtl struct{}

func (*cronCtl) Build(_ *Router, g *GCore) {
	g.Cron("@every 1h", func() {}, "build-job", "", true)
}

func (*cronCtl) Path() string { return "/cron" }

func (*cronCtl) GroupName() string { return "定时任务" }

func httpGet(t *testing.T, url string) (int, string) {
	t.Helper()
	var lastErr error
	for i := 0; i < 50; i++ {
		resp, err := http.Get(url)
		if err == nil {
			defer resp.Body.Close()
			body, _ := io.ReadAll(resp.Body)
			return resp.StatusCode, string(body)
		}
		lastErr = err
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatalf("GET %s failed: %v", url, lastErr)
	return 0, ""
}

func TestNewHTTPServer(t *testing.T) {
	chdirWithDBDir(t)
	god, logs := newObservedCore()
	god.GlobalUse(func(c *gin.Context) {
		c.Header("X-Global", "yes")
		c.Next()
	})
	db := InitDb()

	var cronRuns atomic.Int32
	god.Cron("@every 1s", func() { cronRuns.Add(1) }, "tick", "", true)

	stopErr := errors.New("stop failed")
	var stopped atomic.Int32
	god.Stop(func() error { stopped.Add(1); return nil }).
		Stop(func() error { stopped.Add(1); return stopErr })

	port := freePort(t)
	cfg := newTestViper(t, map[string]interface{}{"port": port, "max_multipart_memory": 5})
	lc := fxtest.NewLifecycle(t)
	srv := god.NewHTTPServer([]Controller{&testCtl{path: "/ping"}, &cronCtl{}}, db, lc, god.Zap, cfg, NewDefaultCron())

	var saved []model.CronJob
	if err := db.DB.Order("name").Find(&saved).Error; err != nil {
		t.Fatalf("query cron jobs: %v", err)
	}
	if len(saved) != 2 || saved[0].Name != "build-job" || saved[1].Name != "tick" {
		t.Fatalf("saved = %+v", saved)
	}
	var apis []model.Api
	if err := db.DB.Find(&apis).Error; err != nil {
		t.Fatalf("query apis: %v", err)
	}
	if len(apis) != 1 || apis[0].Path != "/ping" || apis[0].Method != "GET" || apis[0].Group != "测试" {
		t.Fatalf("apis not synced: %+v", apis)
	}

	if srv.Addr != ":"+port {
		t.Fatalf("Addr = %q", srv.Addr)
	}
	if god.gin == nil || god.gin.MaxMultipartMemory != 5<<20 || god.cfg != cfg {
		t.Fatalf("core not initialized: gin=%v cfg=%v", god.gin, god.cfg)
	}

	lc.RequireStart()
	base := "http://127.0.0.1:" + port

	if code, body := httpGet(t, base+"/api/v1/health"); code != 200 || body != "ok" {
		t.Fatalf("health: %d %q", code, body)
	}
	if code, body := httpGet(t, base+"/api/v1/token"); code != 200 || len(body) != 36 {
		t.Fatalf("token: %d %q", code, body)
	}
	resp, err := http.Get(base + "/ping")
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != 200 || string(body) != "/ping" || resp.Header.Get("X-Global") != "yes" {
		t.Fatalf("controller route: %d %q %v", resp.StatusCode, body, resp.Header)
	}

	deadline := time.Now().Add(3 * time.Second)
	for cronRuns.Load() == 0 && time.Now().Before(deadline) {
		time.Sleep(50 * time.Millisecond)
	}
	if cronRuns.Load() == 0 {
		t.Fatal("cron job did not run")
	}

	lc.RequireStop()
	if !god.Reject {
		t.Fatal("Reject should be true after stop")
	}
	if stopped.Load() != 2 {
		t.Fatalf("stop funcs called %d times", stopped.Load())
	}
	if logs.FilterMessage("stop func is error: stop failed\n").Len() != 1 {
		t.Fatalf("expected stop error log, logs = %v", logs.All())
	}
	if _, err := http.Get(base + "/api/v1/health"); err == nil {
		t.Fatal("server should be shut down")
	}
}

func TestNewHTTPServerDefaultMultipartAndListenError(t *testing.T) {
	ln, err := net.Listen("tcp", ":0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	port := strconv.Itoa(ln.Addr().(*net.TCPAddr).Port)

	god, logs := newObservedCore()
	lc := fxtest.NewLifecycle(t)
	god.NewHTTPServer(nil, &CoreDb{}, lc, god.Zap, newTestViper(t, map[string]interface{}{"port": port}), NewDefaultCron())

	if god.gin.MaxMultipartMemory != 20<<20 {
		t.Fatalf("default MaxMultipartMemory = %d", god.gin.MaxMultipartMemory)
	}
	if err := lc.Start(context.Background()); err == nil {
		t.Fatal("expected listen error on occupied port")
	}
	if logs.Len() == 0 {
		t.Fatal("expected listen error to be logged")
	}
}

func TestRun(t *testing.T) {
	chdirWithDBDir(t)
	port := freePort(t)

	var healthCode atomic.Int32
	god := God()
	god.Supply(newTestViper(t, map[string]interface{}{"port": port, "log_dir": "./logs"})).
		Invokes(func(lc fx.Lifecycle) {
			lc.Append(fx.Hook{OnStart: func(context.Context) error {
				go func() {
					for i := 0; i < 50; i++ {
						resp, err := http.Get("http://127.0.0.1:" + port + "/api/v1/health")
						if err == nil {
							healthCode.Store(int32(resp.StatusCode))
							resp.Body.Close()
							break
						}
						time.Sleep(20 * time.Millisecond)
					}
					_ = syscall.Kill(syscall.Getpid(), syscall.SIGTERM)
				}()
				return nil
			}})
		}).
		MountWithEmpty(func() *testCtl { return &testCtl{path: "/run"} })

	done := make(chan struct{})
	go func() {
		god.Run()
		close(done)
	}()

	select {
	case <-done:
	case <-time.After(10 * time.Second):
		t.Fatal("Run did not return after SIGTERM")
	}
	if healthCode.Load() != 200 {
		t.Fatalf("health check during Run = %d", healthCode.Load())
	}
	if !god.Reject || god.Zap == nil || god.db == nil {
		t.Fatalf("unexpected core state after Run: reject=%v zap=%v db=%v", god.Reject, god.Zap, god.db)
	}
}
