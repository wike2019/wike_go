package controller

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/spf13/viper"
	"github.com/wike2019/wike_core/kernel"
	coreModel "github.com/wike2019/wike_core/model"
	"go.uber.org/zap"
	"gorm.io/gorm"

	"github.com/wike2019/server/model"
)

type cronJobPage struct {
	Data []cronJobItem `json:"data"`
	Page struct {
		SumCount int `json:"sumCount"`
	} `json:"page"`
}

type cronJobLogPage struct {
	Data []coreModel.CronJobLog `json:"data"`
	Page struct {
		SumCount int `json:"sumCount"`
	} `json:"page"`
}

func getAuthJSON(t *testing.T, r *gin.Engine, token, url string, out any) {
	t.Helper()
	req := httptest.NewRequest(http.MethodGet, url, nil)
	req.Header.Set("Authorization", "Bearer "+token)
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	if err := json.Unmarshal(w.Body.Bytes(), out); err != nil {
		t.Fatalf("GET %s invalid json %q", url, w.Body.String())
	}
}

func newCronRouter(t *testing.T, jobs func(g *kernel.GCore)) (*gin.Engine, *gorm.DB, string) {
	t.Helper()
	r, db := newAuthRouter(t)
	g := kernel.God()
	defaultCron := kernel.NewDefaultCron()
	cronCtl := NewCronJobController(&kernel.CoreDb{DB: db}, g, defaultCron, viper.New())
	jobs(g)
	kernel.BuildController(r, cronCtl, g)
	if err := defaultCron.Load(db, zap.NewNop(), g.CronJobs); err != nil {
		t.Fatal(err)
	}
	if err := defaultCron.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(defaultCron.Stop)
	return r, db, login(t, r, "admin", testAdminPassword)
}

func waitCronLogs(t *testing.T, r *gin.Engine, token string, id uint, want int) cronJobLogPage {
	t.Helper()
	var page cronJobLogPage
	deadline := time.Now().Add(3 * time.Second)
	for {
		getAuthJSON(t, r, token, "/api/v1/cron-jobs/"+strconv.Itoa(int(id))+"/logs", &page)
		if page.Page.SumCount >= want || time.Now().After(deadline) {
			return page
		}
		time.Sleep(20 * time.Millisecond)
	}
}

func TestCronJobManage(t *testing.T) {
	release := make(chan struct{})
	r, _, admin := newCronRouter(t, func(g *kernel.GCore) {
		g.Cron("0 0 1 * * *", func() { <-release }, "Slow", "慢任务", false)
		g.Cron("@daily", func() { panic("任务失败") }, "Boom", "", true)
	})

	var page cronJobPage
	getAuthJSON(t, r, admin, "/api/v1/cron-jobs", &page)
	if page.Page.SumCount != 3 {
		t.Fatalf("jobs = %+v", page.Data)
	}
	clean, slow, boom := page.Data[0], page.Data[1], page.Data[2]
	if clean.Name != "CleanExpiredLogs" || !clean.Enabled || clean.Func == "" || clean.NextRunAt == nil {
		t.Fatalf("clean = %+v", clean)
	}
	if slow.Name != "Slow" || slow.Remark != "慢任务" || slow.Enabled || slow.NextRunAt != nil || slow.LastRun != nil {
		t.Fatalf("slow = %+v", slow)
	}
	for query, want := range map[string]int{"name=慢": 1, "name=boom": 1, "enabled=true": 2, "enabled=false": 1} {
		var p cronJobPage
		getAuthJSON(t, r, admin, "/api/v1/cron-jobs?"+query, &p)
		if p.Page.SumCount != want {
			t.Errorf("query %q total = %d, want %d", query, p.Page.SumCount, want)
		}
	}
	expectAuthCode(t, r, http.MethodGet, "/api/v1/cron-jobs?enabled=maybe", admin, "", 400, "查询参数格式错误")

	slowURL := "/api/v1/cron-jobs/" + strconv.Itoa(int(slow.ID))
	expectAuthCode(t, r, http.MethodPut, slowURL, admin, `{"cron":"  0  30 2 * * * ","remark":" 改过 "}`, 200, "编辑成功")
	expectAuthCode(t, r, http.MethodPut, slowURL, admin, `{"cron":"bad","remark":""}`, 400, "cron表达式格式错误")
	expectAuthCode(t, r, http.MethodPut, slowURL, admin, `{"cron":" ","remark":""}`, 400, "请输入cron表达式")
	expectAuthCode(t, r, http.MethodPut, "/api/v1/cron-jobs/999", admin, `{"cron":"@daily"}`, 404, "不存在")
	expectAuthCode(t, r, http.MethodPut, slowURL+"/enabled", admin, `{}`, 400, "请求体格式错误")
	expectAuthCode(t, r, http.MethodPut, slowURL+"/enabled", admin, `{"enabled":true}`, 200, "已启用")

	getAuthJSON(t, r, admin, "/api/v1/cron-jobs?name=Slow", &page)
	if got := page.Data[0]; got.Cron != "0 30 2 * * *" || got.Remark != "改过" || !got.Enabled ||
		got.NextRunAt == nil || got.NextRunAt.Hour() != 2 || got.NextRunAt.Minute() != 30 {
		t.Fatalf("slow after edit = %+v", got)
	}

	expectAuthCode(t, r, http.MethodPost, slowURL+"/trigger", admin, "", 200, "已触发")
	expectAuthCode(t, r, http.MethodPost, slowURL+"/trigger", admin, "", 400, "正在执行中")
	close(release)
	logs := waitCronLogs(t, r, admin, slow.ID, 1)
	if logs.Page.SumCount != 1 || !logs.Data[0].Success || !logs.Data[0].Manual {
		t.Fatalf("slow logs = %+v", logs)
	}

	boomURL := "/api/v1/cron-jobs/" + strconv.Itoa(int(boom.ID))
	expectAuthCode(t, r, http.MethodPost, boomURL+"/trigger", admin, "", 200, "已触发")
	logs = waitCronLogs(t, r, admin, boom.ID, 1)
	if logs.Page.SumCount != 1 || logs.Data[0].Success || logs.Data[0].Error != "任务失败" {
		t.Fatalf("boom logs = %+v", logs)
	}
	var failed cronJobLogPage
	getAuthJSON(t, r, admin, boomURL+"/logs?success=true", &failed)
	if failed.Page.SumCount != 0 {
		t.Fatalf("success filter = %+v", failed)
	}
	getAuthJSON(t, r, admin, "/api/v1/cron-jobs?name=Boom", &page)
	if last := page.Data[0].LastRun; last == nil || last.Success || last.Error != "任务失败" {
		t.Fatalf("boom last run = %+v", last)
	}

	expectAuthCode(t, r, http.MethodDelete, slowURL, admin, "", 400, "代码中注册的任务")
	expectAuthCode(t, r, http.MethodPut, slowURL+"/script", admin, validScriptBody("Slow2"), 400, "代码中注册的任务")
}

func validScriptBody(name string) string {
	body, _ := json.Marshal(customJobBody{Name: name, Cron: "@daily", Interpreter: "sh", Script: "echo " + name, Timeout: 60})
	return string(body)
}

func TestScriptCronJob(t *testing.T) {
	r, db, admin := newCronRouter(t, func(g *kernel.GCore) {
		g.Cron("@daily", func() {}, "Func", "", true)
	})

	for body, msg := range map[string]string{
		`{`: "请求体格式错误",
		`{"name":" ","cron":"@daily","interpreter":"sh","script":"echo","timeout":60}`:    "请输入任务名",
		`{"name":"Func","cron":"@daily","interpreter":"sh","script":"echo","timeout":60}`: "任务名已存在",
		`{"name":"x","cron":"bad","interpreter":"sh","script":"echo","timeout":60}`:       "cron表达式格式错误",
		`{"name":"x","cron":"@daily","interpreter":"rm","script":"echo","timeout":60}`:    "请选择支持的解释器",
		`{"name":"x","cron":"@daily","interpreter":"sh","script":"  \n","timeout":60}`:    "请输入脚本内容",
		`{"name":"x","cron":"@daily","interpreter":"sh","script":"echo","timeout":0}`:     "超时时间",
		`{"name":"x","cron":"@daily","interpreter":"sh","script":"echo","timeout":86401}`: "超时时间",
	} {
		expectAuthCode(t, r, http.MethodPost, "/api/v1/cron-jobs", admin, body, 400, msg)
	}
	big, _ := json.Marshal(customJobBody{Name: "x", Cron: "@daily", Interpreter: "sh", Script: strings.Repeat("#", maxScriptBytes+1), Timeout: 60})
	expectAuthCode(t, r, http.MethodPost, "/api/v1/cron-jobs", admin, string(big), 400, "64KB")

	expectAuthCode(t, r, http.MethodPost, "/api/v1/cron-jobs", admin,
		`{"name":" Backup ","remark":"备份","cron":"@every 1s","enabled":true,"interpreter":"sh","script":"echo backup","timeout":60}`, 200, "新增成功")
	expectAuthCode(t, r, http.MethodPost, "/api/v1/cron-jobs", admin, validScriptBody("Backup"), 400, "任务名已存在")

	var page cronJobPage
	getAuthJSON(t, r, admin, "/api/v1/cron-jobs?type=script", &page)
	if page.Page.SumCount != 1 {
		t.Fatalf("script jobs = %+v", page.Data)
	}
	backup := page.Data[0]
	if backup.Name != "Backup" || backup.Type != coreModel.CronJobTypeScript || backup.Remark != "备份" || !backup.Enabled ||
		backup.Interpreter != "sh" || backup.Script != "echo backup" || backup.Timeout != 60 || backup.NextRunAt == nil {
		t.Fatalf("backup = %+v", backup)
	}
	logs := waitCronLogs(t, r, admin, backup.ID, 1)
	if logs.Page.SumCount < 1 || !logs.Data[0].Success || logs.Data[0].Output != "backup\n" || logs.Data[0].Manual {
		t.Fatalf("scheduled script logs = %+v", logs)
	}

	backupURL := "/api/v1/cron-jobs/" + strconv.Itoa(int(backup.ID))
	expectAuthCode(t, r, http.MethodPut, backupURL+"/enabled", admin, `{"enabled":false}`, 200, "已停用")
	expectAuthCode(t, r, http.MethodPut, backupURL+"/script", admin, validScriptBody("Func"), 400, "任务名已存在")
	expectAuthCode(t, r, http.MethodPut, backupURL+"/script", admin,
		`{"name":"Backup2","remark":"改过","cron":"@hourly","interpreter":"bash","script":"echo $((1+2)); exit 2","timeout":30}`, 200, "编辑成功")
	var saved coreModel.CronJob
	db.First(&saved, backup.ID)
	if saved.Name != "Backup2" || saved.Remark != "改过" || saved.Cron != "@hourly" || saved.Enabled ||
		saved.Interpreter != "bash" || saved.Timeout != 30 {
		t.Fatalf("saved = %+v", saved)
	}

	var before int64
	db.Model(&coreModel.CronJobLog{}).Where("job_id = ?", backup.ID).Count(&before)
	expectAuthCode(t, r, http.MethodPost, backupURL+"/trigger", admin, "", 200, "已触发")
	logs = waitCronLogs(t, r, admin, backup.ID, int(before)+1)
	if last := logs.Data[0]; last.Success || !last.Manual || last.Output != "3\n" || last.Error != "exit status 2" {
		t.Fatalf("manual script log = %+v", last)
	}

	expectAuthCode(t, r, http.MethodDelete, backupURL, admin, "", 200, "删除成功")
	var jobs, jobLogs int64
	db.Model(&coreModel.CronJob{}).Where("id = ?", backup.ID).Count(&jobs)
	db.Model(&coreModel.CronJobLog{}).Where("job_id = ?", backup.ID).Count(&jobLogs)
	if jobs != 0 || jobLogs != 0 {
		t.Fatalf("after delete jobs = %d, logs = %d", jobs, jobLogs)
	}
	expectAuthCode(t, r, http.MethodDelete, backupURL, admin, "", 404, "不存在")
}

func TestWebhookCronJob(t *testing.T) {
	type request struct{ method, auth, contentType, body string }
	var (
		mu       sync.Mutex
		received request
		status   = http.StatusOK
	)
	lastRequest := func() request {
		mu.Lock()
		defer mu.Unlock()
		return received
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		b, _ := io.ReadAll(req.Body)
		mu.Lock()
		received = request{req.Method, req.Header.Get("Authorization"), req.Header.Get("Content-Type"), string(b)}
		code := status
		mu.Unlock()
		w.WriteHeader(code)
		w.Write([]byte("pong"))
	}))
	defer srv.Close()
	r, db, admin := newCronRouter(t, func(*kernel.GCore) {})

	for body, msg := range map[string]string{
		`{"type":"mail","name":"x","cron":"@daily","timeout":10}`:                                                     "任务类型",
		`{"type":"webhook","name":"x","cron":"@daily","method":"TRACE","url":"http://a","timeout":10}`:                "请求方法",
		`{"type":"webhook","name":"x","cron":"@daily","method":"POST","url":" ","timeout":10}`:                        "请输入请求地址",
		`{"type":"webhook","name":"x","cron":"@daily","method":"POST","url":"ftp://a/b","timeout":10}`:                "http://",
		`{"type":"webhook","name":"x","cron":"@daily","method":"POST","url":"http://a","headers":"bad","timeout":10}`: "第 1 行请求头",
		`{"type":"webhook","name":"x","cron":"@daily","method":"POST","url":"http://a","timeout":0}`:                  "超时时间",
	} {
		expectAuthCode(t, r, http.MethodPost, "/api/v1/cron-jobs", admin, body, 400, msg)
	}

	create, _ := json.Marshal(customJobBody{
		Type: coreModel.CronJobTypeWebhook, Name: "Notify", Cron: "@daily", Method: "post", URL: " " + srv.URL + "/hook ",
		Headers: "Authorization: Bearer abc\n\n", Body: `{"msg":"hi"}`, Timeout: 5,
		Interpreter: "sh", Script: "echo ignored",
	})
	expectAuthCode(t, r, http.MethodPost, "/api/v1/cron-jobs", admin, string(create), 200, "新增成功")
	var job coreModel.CronJob
	db.Where("name = ?", "Notify").First(&job)
	if job.Type != coreModel.CronJobTypeWebhook || job.Method != "POST" || job.URL != srv.URL+"/hook" ||
		job.Headers != "Authorization: Bearer abc" || job.Script != "" || job.Interpreter != "" {
		t.Fatalf("webhook job = %+v", job)
	}

	jobURL := "/api/v1/cron-jobs/" + strconv.Itoa(int(job.ID))
	expectAuthCode(t, r, http.MethodPost, jobURL+"/trigger", admin, "", 200, "已触发")
	logs := waitCronLogs(t, r, admin, job.ID, 1)
	if last := logs.Data[0]; !last.Success || last.Output != "HTTP/1.1 200 OK\n\npong" {
		t.Fatalf("webhook log = %+v", last)
	}
	if got := lastRequest(); got != (request{"POST", "Bearer abc", "application/json", `{"msg":"hi"}`}) {
		t.Fatalf("received = %+v", got)
	}

	// 编辑时类型不可修改，请求体中的 type 被忽略
	mu.Lock()
	status = http.StatusInternalServerError
	mu.Unlock()
	expectAuthCode(t, r, http.MethodPut, jobURL+"/script", admin,
		`{"type":"script","name":"Notify","cron":"@daily","method":"GET","url":"`+srv.URL+`","timeout":5}`, 200, "编辑成功")
	db.First(&job, job.ID)
	if job.Type != coreModel.CronJobTypeWebhook || job.Method != "GET" || job.Headers != "" || job.Body != "" {
		t.Fatalf("webhook after edit = %+v", job)
	}
	expectAuthCode(t, r, http.MethodPost, jobURL+"/trigger", admin, "", 200, "已触发")
	logs = waitCronLogs(t, r, admin, job.ID, 2)
	if last := logs.Data[0]; last.Success || last.Error != "响应状态码 500" || lastRequest().method != "GET" {
		t.Fatalf("failed webhook log = %+v, request = %+v", last, lastRequest())
	}
}

func TestScriptCronJobRequiresSuperAdmin(t *testing.T) {
	r, db, admin := newCronRouter(t, func(*kernel.GCore) {})
	expectAuthCode(t, r, http.MethodPost, "/api/v1/cron-jobs", admin, validScriptBody("Job"), 200, "新增成功")
	var job coreModel.CronJob
	db.Where("name = ?", "Job").First(&job)
	jobURL := "/api/v1/cron-jobs/" + strconv.Itoa(int(job.ID))

	var routes []kernel.ApiRoute
	for _, route := range r.Routes() {
		routes = append(routes, kernel.ApiRoute{Method: route.Method, Path: route.Path})
	}
	if _, err := kernel.God().SyncApis(db, routes); err != nil {
		t.Fatal(err)
	}
	u := createSecurityUser(t, db, "operator")
	role := model.Role{Name: "operator", DataScope: model.DataScopeSelf}
	db.Create(&role)
	db.Create(&model.UserRole{UserID: u.ID, RoleID: role.ID})
	for _, route := range routes {
		if strings.HasPrefix(route.Path, "/api/v1/cron-jobs") {
			grantSecurityAPI(t, db, role.ID, route.Method, route.Path)
		}
	}
	token := login(t, r, u.Username, "UserPassword123!")

	for _, c := range []struct{ method, url, body string }{
		{http.MethodPost, "/api/v1/cron-jobs", validScriptBody("Other")},
		{http.MethodPut, jobURL + "/script", validScriptBody("Job")},
		{http.MethodDelete, jobURL, ""},
	} {
		if status, resp := authCall(t, r, c.method, c.url, token, c.body); status != http.StatusForbidden {
			t.Fatalf("%s %s by non-admin = %d %v, want 403", c.method, c.url, status, resp)
		}
	}
	expectAuthCode(t, r, http.MethodPut, jobURL, token, `{"cron":"@hourly","remark":""}`, 200, "编辑成功")
	expectAuthCode(t, r, http.MethodPost, jobURL+"/trigger", token, "", 200, "已触发")
}

func TestCleanExpiredLogs(t *testing.T) {
	r, db, admin := newCronRouter(t, func(*kernel.GCore) {})
	old := time.Now().AddDate(0, 0, -defaultLogRetentionDays-1)
	db.Create(&model.OperationLog{CreatedAt: old, Path: "/old"})
	db.Create(&model.OperationLog{Path: "/new"})
	db.Create(&model.LoginLog{CreatedAt: old, Username: "old"})
	db.Create(&coreModel.CronJobLog{CreatedAt: old, JobName: "old"})

	var page cronJobPage
	getAuthJSON(t, r, admin, "/api/v1/cron-jobs?name=CleanExpiredLogs", &page)
	clean := page.Data[0]
	expectAuthCode(t, r, http.MethodPost, "/api/v1/cron-jobs/"+strconv.Itoa(int(clean.ID))+"/trigger", admin, "", 200, "已触发")
	if logs := waitCronLogs(t, r, admin, clean.ID, 1); logs.Page.SumCount != 1 || !logs.Data[0].Success {
		t.Fatalf("clean logs = %+v", logs)
	}

	var opPaths []string
	db.Model(&model.OperationLog{}).Pluck("path", &opPaths)
	var oldLogins, oldCronLogs int64
	db.Model(&model.LoginLog{}).Where("username = ?", "old").Count(&oldLogins)
	db.Model(&coreModel.CronJobLog{}).Where("job_name = ?", "old").Count(&oldCronLogs)
	if len(opPaths) != 1 || opPaths[0] != "/new" || oldLogins != 0 || oldCronLogs != 0 {
		t.Fatalf("paths = %v, old logins = %d, old cron logs = %d", opPaths, oldLogins, oldCronLogs)
	}
}
