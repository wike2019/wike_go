package kernel

import (
	"errors"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/wike2019/wike_core/model"
	"go.uber.org/zap"
)

func waitFor(t *testing.T, what string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for !cond() {
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for %s", what)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

func TestCronNext(t *testing.T) {
	from := time.Date(2026, 1, 1, 10, 0, 0, 0, time.Local)
	for spec, want := range map[string]time.Time{
		"0 30 3 * * *": time.Date(2026, 1, 2, 3, 30, 0, 0, time.Local),
		"0 */5 * * *":  time.Date(2026, 1, 1, 10, 5, 0, 0, time.Local),
		"@hourly":      time.Date(2026, 1, 1, 11, 0, 0, 0, time.Local),
		"@every 90s":   from.Add(90 * time.Second),
	} {
		got, err := CronNext(spec, from)
		if err != nil || !got.Equal(want) {
			t.Errorf("CronNext(%q) = %v, %v; want %v", spec, got, err, want)
		}
	}
	for _, spec := range []string{"", "* *", "61 * * * * *", "@yearly-ish"} {
		if _, err := CronNext(spec, from); err == nil {
			t.Errorf("CronNext(%q) should fail", spec)
		}
	}
	if got, err := CronNext("0 0 0 30 2 *", from); err != nil || !got.IsZero() {
		t.Errorf("never-firing spec = %v, %v; want zero time", got, err)
	}
}

func TestDefaultCronLoad(t *testing.T) {
	chdirWithDBDir(t)
	db := InitDb().DB
	fn := func() {}

	c := NewDefaultCron()
	err := c.Load(db, zap.NewNop(), []*model.CronJob{
		{Name: "a", Cron: "@every 1h", Remark: "任务A", Enabled: true, Func: "pkg.a", Fn: fn},
		{Name: "b", Cron: "@daily", Func: "pkg.b", Fn: fn},
	})
	if err != nil {
		t.Fatal(err)
	}
	var a model.CronJob
	db.Where("name = ?", "a").First(&a)
	if a.ID == 0 || a.Cron != "@every 1h" || a.Remark != "任务A" || !a.Enabled || a.Func != "pkg.a" {
		t.Fatalf("a = %+v", a)
	}
	db.Model(&a).Updates(map[string]any{"cron": "@every 2h", "remark": "改过", "enabled": false})
	var b model.CronJob
	db.Where("name = ?", "b").First(&b)
	db.Create(&model.CronJobLog{JobID: b.ID, JobName: "b", Success: true})
	db.Create(&model.CronJobLog{JobID: a.ID, JobName: "a", Success: true})

	// 重启后：a 保留页面修改只更新函数名，b 不再注册被删除，新任务 c 按注册值入库
	c = NewDefaultCron()
	err = c.Load(db, zap.NewNop(), []*model.CronJob{
		{Name: "a", Cron: "@every 1h", Remark: "任务A", Enabled: true, Func: "pkg.a2", Fn: fn},
		{Name: "c", Cron: "@hourly", Enabled: true, Func: "pkg.c", Fn: fn},
	})
	if err != nil {
		t.Fatal(err)
	}
	var jobs []model.CronJob
	db.Order("name").Find(&jobs)
	if len(jobs) != 2 || jobs[0].Name != "a" || jobs[1].Name != "c" {
		t.Fatalf("jobs = %+v", jobs)
	}
	if got := jobs[0]; got.ID != a.ID || got.Cron != "@every 2h" || got.Remark != "改过" || got.Enabled || got.Func != "pkg.a2" {
		t.Fatalf("a after reload = %+v", got)
	}
	var logs []model.CronJobLog
	db.Find(&logs)
	if len(logs) != 1 || logs[0].JobName != "a" {
		t.Fatalf("logs of removed job should be deleted, logs = %+v", logs)
	}
	if c.jobs["a"].ID != a.ID || c.jobs["c"].ID == 0 {
		t.Fatalf("registered ids not filled: %+v", c.jobs)
	}

	if err := NewDefaultCron().Load(db, zap.NewNop(), nil); err != nil {
		t.Fatal(err)
	}
	var count int64
	db.Model(&model.CronJob{}).Count(&count)
	if count != 0 {
		t.Fatalf("all jobs should be removed when none registered, got %d", count)
	}
}

func TestDefaultCronScheduleAndReload(t *testing.T) {
	chdirWithDBDir(t)
	db := InitDb().DB
	var runs atomic.Int32
	c := NewDefaultCron()
	if err := c.Load(db, zap.NewNop(), []*model.CronJob{
		{Name: "tick", Cron: "@every 1s", Enabled: false, Fn: func() { runs.Add(1) }},
	}); err != nil {
		t.Fatal(err)
	}
	if err := c.Reload(); err != nil {
		t.Fatal(err)
	}
	if err := c.Start(); err != nil {
		t.Fatal(err)
	}
	defer c.Stop()
	if n := len(c.cron.Entries()); n != 0 {
		t.Fatalf("disabled job should not be scheduled, entries = %d", n)
	}

	db.Model(&model.CronJob{}).Where("name = ?", "tick").Update("enabled", true)
	if err := c.Reload(); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "scheduled run", func() bool { return runs.Load() > 0 })
	waitFor(t, "scheduled run log", func() bool {
		var log model.CronJobLog
		return db.Where("job_name = ? AND manual = ?", "tick", false).First(&log).Error == nil && log.Success
	})

	db.Model(&model.CronJob{}).Where("name = ?", "tick").Update("cron", "bad spec")
	if err := c.Reload(); err != nil {
		t.Fatal(err)
	}
	if n := len(c.cron.Entries()); n != 0 {
		t.Fatalf("job with invalid spec should be skipped, entries = %d", n)
	}
}

func TestDefaultCronTrigger(t *testing.T) {
	chdirWithDBDir(t)
	db := InitDb().DB
	release := make(chan struct{})
	c := NewDefaultCron()
	if err := c.Load(db, zap.NewNop(), []*model.CronJob{
		{Name: "slow", Cron: "@daily", Fn: func() { <-release }},
		{Name: "boom", Cron: "@daily", Fn: func() { panic("出错了") }},
	}); err != nil {
		t.Fatal(err)
	}

	if err := c.Trigger("missing"); !errors.Is(err, ErrCronJobNotFound) {
		t.Fatalf("trigger missing = %v", err)
	}
	if err := c.Trigger("slow"); err != nil {
		t.Fatal(err)
	}
	if err := c.Trigger("slow"); !errors.Is(err, ErrCronJobRunning) {
		t.Fatalf("second trigger while running = %v", err)
	}
	close(release)

	var slow model.CronJobLog
	waitFor(t, "slow log", func() bool { return db.Where("job_name = ?", "slow").First(&slow).Error == nil })
	if !slow.Success || !slow.Manual || slow.JobID != c.jobs["slow"].ID {
		t.Fatalf("slow log = %+v", slow)
	}

	if err := c.Trigger("boom"); err != nil {
		t.Fatal(err)
	}
	var boom model.CronJobLog
	waitFor(t, "boom log", func() bool { return db.Where("job_name = ?", "boom").First(&boom).Error == nil })
	if boom.Success || boom.Error != "出错了" {
		t.Fatalf("boom log = %+v", boom)
	}

	// 执行日志在释放占用之后才写入，此时两个任务都应可再次触发
	c.mu.Lock()
	defer c.mu.Unlock()
	if len(c.running) != 0 {
		t.Fatalf("jobs still marked running: %v", c.running)
	}
}

func TestDefaultCronScriptJobs(t *testing.T) {
	chdirWithDBDir(t)
	db := InitDb().DB
	ok := model.CronJob{Name: "ok", Type: model.CronJobTypeScript, Interpreter: "sh", Script: "echo hello\necho oops >&2", Timeout: 10, Cron: "@every 1s", Enabled: true}
	fail := model.CronJob{Name: "fail", Type: model.CronJobTypeScript, Interpreter: "bash", Script: "echo before; exit 3", Timeout: 10, Cron: "@daily"}
	db.Create(&ok)
	db.Create(&fail)

	c := NewDefaultCron()
	if err := c.Load(db, zap.NewNop(), []*model.CronJob{{Name: "fn", Cron: "@daily", Func: "pkg.fn", Fn: func() {}}}); err != nil {
		t.Fatal(err)
	}
	var count int64
	db.Model(&model.CronJob{}).Where("type = ?", model.CronJobTypeScript).Count(&count)
	if count != 2 {
		t.Fatalf("script jobs should survive Load, got %d", count)
	}
	if err := c.Load(db, zap.NewNop(), []*model.CronJob{{Name: "ok", Cron: "@daily", Fn: func() {}}}); err == nil {
		t.Fatal("registering a func job with a script job's name should fail")
	}

	if err := c.Start(); err != nil {
		t.Fatal(err)
	}
	defer c.Stop()
	var scheduled model.CronJobLog
	waitFor(t, "scheduled script log", func() bool {
		return db.Where("job_id = ? AND manual = ?", ok.ID, false).First(&scheduled).Error == nil
	})
	if !scheduled.Success || scheduled.Output != "hello\noops\n" {
		t.Fatalf("scheduled log = %+v", scheduled)
	}

	// 手动触发读取数据库中最新的脚本
	db.Model(&fail).Update("script", "echo edited; exit 3")
	if err := c.Trigger("fail"); err != nil {
		t.Fatal(err)
	}
	var failed model.CronJobLog
	waitFor(t, "failed script log", func() bool { return db.Where("job_id = ?", fail.ID).First(&failed).Error == nil })
	if failed.Success || !failed.Manual || failed.Error != "exit status 3" || failed.Output != "edited\n" {
		t.Fatalf("failed log = %+v", failed)
	}
}

func TestRunScript(t *testing.T) {
	start := time.Now()
	out, err := RunScript("sh", "echo start\nsleep 30 &\nwait", time.Second)
	if err == nil || err.Error() != "执行超时（超过 1s）" || out != "start\n" {
		t.Fatalf("timeout: out = %q, err = %v", out, err)
	}
	if elapsed := time.Since(start); elapsed > 5*time.Second {
		t.Fatalf("timeout should kill child processes, took %s", elapsed)
	}

	out, err = RunScript("sh", "head -c 70000 /dev/zero | tr '\\0' a", 0)
	if err != nil || len(out) <= MaxScriptOutput || out[:MaxScriptOutput] != strings.Repeat("a", MaxScriptOutput) ||
		!strings.HasSuffix(out, "已截断）") {
		t.Fatalf("truncated output len = %d, err = %v", len(out), err)
	}

	if _, err := RunScript("rm", "-rf /", 0); err == nil {
		t.Fatal("interpreter outside the whitelist should be rejected")
	}
}
