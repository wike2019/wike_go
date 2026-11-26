package demodata

import (
	"fmt"
	"math/rand"
	"sort"
	"time"

	"gorm.io/gorm"

	"github.com/wike2019/server/model"
)

const (
	loginLogCount = 80
	opLogCount    = 80
	logSpanDays   = 14
	logRandSeed   = 20260126 // 固定种子，每次生成的分布一致，只有时间随当前时间平移
)

// IP 只用内网和文档保留地址
var clientIPs = []string{"10.0.1.21", "10.0.1.35", "192.168.3.18", "192.168.3.52", "172.16.8.9", "203.0.113.24"}

var userAgents = []string{
	"Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/126.0 Safari/537.36",
	"Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/125.0 Safari/537.36",
	"Mozilla/5.0 (Windows NT 10.0; Win64; x64; rv:127.0) Gecko/20100101 Firefox/127.0",
	"Mozilla/5.0 (iPhone; CPU iPhone OS 17_5 like Mac OS X) AppleWebKit/605.1.15 Version/17.5 Mobile Safari/604.1",
}

type opSpec struct{ method, path, group, desc, body string }

var opSpecs = []opSpec{
	{"POST", "/api/v1/users", "用户管理", "新增用户", `{"username":"demo","nickname":"演示"}`},
	{"PUT", "/api/v1/users/3", "用户管理", "编辑用户", `{"nickname":"演示"}`},
	{"PUT", "/api/v1/users/5/enabled", "用户管理", "启用或禁用用户", `{"enabled":false}`},
	{"PUT", "/api/v1/roles/2/permissions", "角色管理", "保存角色的菜单和按钮权限", `{"menuIds":[1,2]}`},
	{"POST", "/api/v1/depts", "部门管理", "新增部门", `{"name":"演示部门"}`},
	{"PUT", "/api/v1/dictionaries/2", "字典管理", "编辑字典", `{"name":"优先级"}`},
	{"DELETE", "/api/v1/online", "在线用户", "强制在线用户下线", ""},
	{"POST", "/api/v1/cron-jobs/1/trigger", "定时任务", "手动触发定时任务", ""},
}

// seedLogs 写入最近 logSpanDays 天内的登录日志和操作日志，按时间升序入库
func seedLogs(tx *gorm.DB, users []model.User) error {
	if len(users) == 0 {
		return nil
	}
	rng := rand.New(rand.NewSource(logRandSeed))
	now := time.Now()
	if err := tx.CreateInBatches(loginLogs(rng, now, users), 50).Error; err != nil {
		return err
	}
	return tx.CreateInBatches(operationLogs(rng, now, users), 50).Error
}

func randomTime(rng *rand.Rand, now time.Time) time.Time {
	return now.Add(-time.Duration(rng.Int63n(int64(logSpanDays * 24 * time.Hour))))
}

func loginLogs(rng *rand.Rand, now time.Time, users []model.User) []model.LoginLog {
	logs := make([]model.LoginLog, 0, loginLogCount)
	for i := 0; i < loginLogCount; i++ {
		u := users[rng.Intn(len(users))]
		entry := model.LoginLog{
			CreatedAt: randomTime(rng, now), UserID: u.ID, Username: u.Username,
			IP: clientIPs[rng.Intn(len(clientIPs))], Success: true, Message: "登录成功",
			UserAgent: userAgents[rng.Intn(len(userAgents))],
		}
		switch {
		case i%17 == 0: // 试探不存在的账号
			entry.UserID, entry.Username, entry.IP = 0, "root", "203.0.113.24"
			entry.Success, entry.Message = false, "用户名或密码错误"
		case rng.Intn(10) == 0:
			entry.Success, entry.Message = false, "用户名或密码错误"
		}
		logs = append(logs, entry)
	}
	sort.Slice(logs, func(a, b int) bool { return logs[a].CreatedAt.Before(logs[b].CreatedAt) })
	return logs
}

func operationLogs(rng *rand.Rand, now time.Time, users []model.User) []model.OperationLog {
	logs := make([]model.OperationLog, 0, opLogCount)
	for i := 0; i < opLogCount; i++ {
		u := users[rng.Intn(len(users))]
		spec := opSpecs[rng.Intn(len(opSpecs))]
		entry := model.OperationLog{
			CreatedAt: randomTime(rng, now), UserID: u.ID, Username: u.Username, Nickname: u.Nickname,
			IP: clientIPs[rng.Intn(len(clientIPs))], Method: spec.method, Path: spec.path,
			ApiGroup: spec.group, ApiDesc: spec.desc, Status: 200,
			Latency: int64(5 + rng.Intn(295)), TraceID: fmt.Sprintf("demo-%08x", rng.Uint32()),
			UserAgent: userAgents[rng.Intn(len(userAgents))],
			Request:   spec.body, Response: `{"code":200,"msg":"ok"}`,
		}
		switch rng.Intn(20) {
		case 0:
			entry.Status, entry.ErrorMsg, entry.Response = 403, "无权访问该接口", `{"code":403,"msg":"无权访问该接口"}`
		case 1:
			entry.Status, entry.ErrorMsg, entry.Response = 400, "参数错误", `{"code":400,"msg":"参数错误"}`
		}
		logs = append(logs, entry)
	}
	sort.Slice(logs, func(a, b int) bool { return logs[a].CreatedAt.Before(logs[b].CreatedAt) })
	return logs
}
