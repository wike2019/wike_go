package controller

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/alicebob/miniredis/v2"
	"github.com/gin-gonic/gin"
	"github.com/redis/go-redis/v9"
	"github.com/spf13/viper"
	"github.com/wike2019/wike_core/kernel"
	"gorm.io/gorm"

	"github.com/wike2019/server/auth"
	"github.com/wike2019/server/mailer/mailertest"
	"github.com/wike2019/server/model"
	"github.com/wike2019/server/monitor"
)

func newMonitorRouter(t *testing.T) (*gin.Engine, *gorm.DB, *monitor.Monitor) {
	t.Helper()
	r, db := newAuthRouter(t)
	if err := monitor.Migrate(db); err != nil {
		t.Fatal(err)
	}
	mr := miniredis.RunT(t)
	rdb := redis.NewClient(&redis.Options{Addr: mr.Addr()})
	cfg := viper.New()
	cfg.Set("jwt_secret", "test-secret")
	mon := monitor.NewMonitor(monitor.Options{Enabled: true, DB: db, Host: "test-host"})
	g := kernel.God()
	routes := kernel.BuildController(r, NewMonitorController(&kernel.CoreDb{DB: db}, mon, auth.NewSession(rdb, cfg), rdb), g)
	if _, err := g.SyncApis(db, routes); err != nil {
		t.Fatal(err)
	}
	return r, db, mon
}

func TestMonitorOverviewAndSeries(t *testing.T) {
	r, _, mon := newMonitorRouter(t)
	admin := login(t, r, "admin", testAdminPassword)
	mon.Collect()
	mon.Collect()

	status, body := authCall(t, r, http.MethodGet, "/api/v1/monitor/overview", admin, "")
	if status != 200 || body["enabled"] != true || body["host"] != "test-host" {
		t.Fatalf("overview status=%d body=%v", status, body)
	}
	metrics := body["metrics"].(map[string]any)
	if _, ok := metrics["redis.latency_ms"]; !ok {
		t.Fatalf("redis gauge missing: %v", metrics)
	}
	if _, ok := metrics["db.size"]; !ok {
		t.Fatalf("db size gauge missing: %v", metrics)
	}

	if status, _ := authCall(t, r, http.MethodGet, "/api/v1/monitor/metrics", admin, ""); status != 200 {
		t.Fatalf("metrics status = %d", status)
	}

	status, body = authCall(t, r, http.MethodGet, "/api/v1/monitor/series?metrics=cpu.usage,app.online_users&range=15m", admin, "")
	results, _ := body["results"].([]any)
	if status != 200 || len(results) != 2 {
		t.Fatalf("series status=%d body=%v", status, body)
	}
	if first := results[0].(map[string]any); first["source"] != "memory" || first["metric"] != "cpu.usage" {
		t.Fatalf("first result = %v", first)
	}

	end := time.Now().UnixMilli()
	for _, url := range []string{
		"/api/v1/monitor/series?metrics=unknown&range=1h",
		"/api/v1/monitor/series?metrics=cpu.usage&start=abc&end=1",
		fmt.Sprintf("/api/v1/monitor/series?metrics=cpu.usage&start=%d&end=%d", end-40*24*3600*1000, end),
	} {
		_, body := authCall(t, r, http.MethodGet, url, admin, "")
		expectCode(t, body, 400, "")
	}
}

func TestMonitorAlertRulesAndEvents(t *testing.T) {
	r, db, _ := newMonitorRouter(t)
	admin := login(t, r, "admin", testAdminPassword)

	status, _ := authCall(t, r, http.MethodGet, "/api/v1/monitor/alert-rules", admin, "")
	var rules []model.AlertRule
	db.Order("id").Find(&rules)
	if status != 200 || len(rules) != len(monitor.DefaultRules()) {
		t.Fatalf("status=%d default rules=%d", status, len(rules))
	}

	_, body := authCall(t, r, http.MethodPost, "/api/v1/monitor/alert-rules", admin,
		`{"name":"根分区","metric":"disk.used_pct","series":"/","operator":">=","threshold":80,"severity":"critical","receivers":"ops@example.com","enabled":true}`)
	id, _ := body["id"].(float64)
	if id == 0 || body["receivers"] != "ops@example.com" {
		t.Fatalf("create body = %v", body)
	}
	_, body = authCall(t, r, http.MethodPost, "/api/v1/monitor/alert-rules", admin,
		`{"name":"x","metric":"cpu.usage","series":"0","operator":">","severity":"warning"}`)
	expectCode(t, body, 400, "只有一条序列")

	ruleURL := fmt.Sprintf("/api/v1/monitor/alert-rules/%d", int(id))
	_, body = authCall(t, r, http.MethodPut, ruleURL, admin,
		`{"name":"根分区","metric":"disk.used_pct","series":"/","operator":">","threshold":90,"severity":"warning","enabled":false}`)
	if body["threshold"] != 90.0 || body["enabled"] != false || body["receivers"] != "" {
		t.Fatalf("update body = %v", body)
	}
	_, body = authCall(t, r, http.MethodPut, "/api/v1/monitor/alert-rules/9999", admin,
		`{"name":"x","metric":"cpu.usage","operator":">","severity":"warning"}`)
	expectCode(t, body, 404, "")

	// 未配置收件人时发给填写了邮箱的超级管理员
	_, body = authCall(t, r, http.MethodPost, ruleURL+"/test", admin, "")
	expectCode(t, body, 400, "超级管理员未填写邮箱")
	smtp := mailertest.NewServer(t)
	mailCfg, _ := json.Marshal(model.MailConfig{Host: smtp.Host, Port: smtp.Port, Encryption: model.MailEncryptionNone, From: "noreply@example.com"})
	db.Create(&model.Setting{Key: model.SettingMail, Value: string(mailCfg)})
	db.Model(&model.User{}).Where("username = ?", "admin").Update("email", "admin@example.com")
	_, body = authCall(t, r, http.MethodPost, ruleURL+"/test", admin, "")
	expectCode(t, body, 200, "测试通知已发送")
	if msgs := smtp.Messages(); len(msgs) != 1 || msgs[0].To[0] != "admin@example.com" {
		t.Fatalf("messages = %+v", msgs)
	}

	_, body = authCall(t, r, http.MethodDelete, ruleURL, admin, "")
	expectCode(t, body, 200, "删除成功")
	_, body = authCall(t, r, http.MethodDelete, ruleURL, admin, "")
	expectCode(t, body, 404, "")

	ev := model.AlertEvent{RuleID: rules[0].ID, RuleName: rules[0].Name, Metric: "cpu.usage", Severity: "critical",
		Operator: ">", Threshold: 90, Value: 95, Status: model.AlertStatusFiring, FiredAt: time.Now()}
	db.Create(&ev)
	status, body = authCall(t, r, http.MethodGet, "/api/v1/monitor/alert-events?status=firing", admin, "")
	if data, _ := body["data"].([]any); status != 200 || len(data) != 1 {
		t.Fatalf("events status=%d body=%v", status, body)
	}
	ackURL := fmt.Sprintf("/api/v1/monitor/alert-events/%d/ack", ev.ID)
	_, body = authCall(t, r, http.MethodPut, ackURL, admin, "")
	expectCode(t, body, 200, "已确认")
	_, body = authCall(t, r, http.MethodPut, ackURL, admin, "")
	expectCode(t, body, 400, "已确认")
	db.First(&ev, ev.ID)
	if ev.AckBy == "" || ev.AckAt == nil {
		t.Fatalf("ack not recorded: %+v", ev)
	}
}

func TestMonitorAlertRulesRequireSuperAdmin(t *testing.T) {
	r, db, _ := newMonitorRouter(t)
	u := createSecurityUser(t, db, "ops")
	role := model.Role{Name: "ops", DataScope: model.DataScopeSelf}
	db.Create(&role)
	db.Create(&model.UserRole{UserID: u.ID, RoleID: role.ID})
	grantSecurityAPI(t, db, role.ID, http.MethodPost, "/api/v1/monitor/alert-rules")
	grantSecurityAPI(t, db, role.ID, http.MethodGet, "/api/v1/monitor/alert-events")
	token := login(t, r, u.Username, "UserPassword123!")

	status, body := authCall(t, r, http.MethodPost, "/api/v1/monitor/alert-rules", token,
		`{"name":"x","metric":"cpu.usage","operator":">","threshold":1,"severity":"warning","receivers":"me@example.com"}`)
	if status != http.StatusForbidden || !strings.Contains(fmt.Sprint(body["msg"]), "仅超级管理员") {
		t.Fatalf("status=%d body=%v", status, body)
	}
	if status, _ := authCall(t, r, http.MethodGet, "/api/v1/monitor/alert-events", token, ""); status != 200 {
		t.Fatalf("granted events status = %d", status)
	}
	if status, _ := authCall(t, r, http.MethodGet, "/api/v1/monitor/overview", token, ""); status != http.StatusForbidden {
		t.Fatalf("ungranted overview status = %d", status)
	}
}
