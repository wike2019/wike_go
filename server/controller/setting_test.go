package controller

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"

	"github.com/wike2019/server/mailer/mailertest"
	"github.com/wike2019/server/model"
)

func TestPasswordPolicyCheck(t *testing.T) {
	strict := model.PasswordPolicy{MinLength: 8, RequireUpper: true, RequireLower: true, RequireDigit: true, RequireSpecial: true}
	cases := []struct {
		policy   model.PasswordPolicy
		password string
		ok       bool
	}{
		{model.DefaultPasswordPolicy(), "12345678", true},
		{model.DefaultPasswordPolicy(), "1234567", false},
		{model.DefaultPasswordPolicy(), "密码密码密码密码", true},
		{model.DefaultPasswordPolicy(), "123456789012345678901234567890123", false},
		{strict, "Abcdef1!", true},
		{strict, "Abcdefg1", false},
		{strict, "abcdef1!", false},
		{strict, "ABCDEF1!", false},
		{strict, "Abcdefg!", false},
		{strict, "Ab1! ", false},
		{model.PasswordPolicy{MinLength: 6, RequireSpecial: true}, "abc de", false},
		{model.PasswordPolicy{MinLength: 6, RequireSpecial: true}, "abc_de", true},
	}
	for _, tc := range cases {
		if msg := tc.policy.Check(tc.password); (msg == "") != tc.ok {
			t.Errorf("Check(%+v, %q) = %q, want ok=%v", tc.policy, tc.password, msg, tc.ok)
		}
	}
	if got := strict.Describe(); got != "密码需为8-32位，且包含大写字母、小写字母、数字、特殊字符" {
		t.Errorf("Describe = %q", got)
	}
}

func TestPasswordPolicySetting(t *testing.T) {
	r, _, _ := newServerRouter(t)
	policy := getJSON[model.PasswordPolicy](t, r, "/api/v1/settings/password-policy")
	if policy != model.DefaultPasswordPolicy() {
		t.Fatalf("default policy = %+v", policy)
	}

	expectCode(t, call(t, r, http.MethodPut, "/api/v1/settings/password-policy", `{"minLength":5}`), 400, "最小长度")
	expectCode(t, call(t, r, http.MethodPut, "/api/v1/settings/password-policy", `{"minLength":33}`), 400, "最小长度")
	expectCode(t, call(t, r, http.MethodPost, "/api/v1/users", `{"username":"tom","password":"1234567"}`), 400, "密码需为8-32位")

	for i := 0; i < 2; i++ {
		expectCode(t, call(t, r, http.MethodPut, "/api/v1/settings/password-policy",
			`{"minLength":10,"requireUpper":true,"requireDigit":true}`), 200, "")
	}
	policy = getJSON[model.PasswordPolicy](t, r, "/api/v1/settings/password-policy")
	if policy != (model.PasswordPolicy{MinLength: 10, RequireUpper: true, RequireDigit: true}) {
		t.Fatalf("saved policy = %+v", policy)
	}

	expectCode(t, call(t, r, http.MethodPost, "/api/v1/users", `{"username":"tom","password":"abcdefghij1"}`), 400, "包含大写字母、数字")
	expectCode(t, call(t, r, http.MethodPost, "/api/v1/users", `{"username":"tom","password":"Abcdefgh1"}`), 400, "10-32位")
	expectCode(t, call(t, r, http.MethodPost, "/api/v1/users", `{"username":"tom","password":"Abcdefghi1"}`), 200, "")
	expectCode(t, call(t, r, http.MethodPut, "/api/v1/users/1/password", `{"password":"abcdefghij"}`), 400, "包含大写字母")
	expectCode(t, call(t, r, http.MethodPut, "/api/v1/users/1/password", `{"password":"ABCDEFGHI9"}`), 200, "")
}

func TestMailSetting(t *testing.T) {
	r, db, _ := newServerRouter(t)
	smtp := mailertest.NewServer(t, "PLAIN")
	smtp.Password = "auth-code"

	cfg := getJSON[mailConfigView](t, r, "/api/v1/settings/mail")
	if cfg.MailConfig != model.DefaultMailConfig() || cfg.HasPassword {
		t.Fatalf("default mail config = %+v", cfg)
	}
	if err := sendMail(db, []string{"a@example.com"}, "s", "b"); err == nil || !strings.Contains(err.Error(), "未配置发件邮箱") {
		t.Fatalf("sendMail before configured = %v", err)
	}

	body := func(fields string) string {
		return `{"host":"127.0.0.1","port":` + strconv.Itoa(smtp.Port) + `,"encryption":"none","from":"noreply@example.com"` + fields + `}`
	}
	for fields, msg := range map[string]string{
		`,"host":" "`:               "请输入SMTP服务器",
		`,"host":"smtp.qq.com:465"`: "SMTP服务器格式错误",
		`,"port":0`:                 "端口需为1-65535",
		`,"encryption":"tls"`:       "加密方式无效",
		`,"from":"bad"`:             "发件邮箱格式错误",
	} {
		expectCode(t, call(t, r, http.MethodPut, "/api/v1/settings/mail", body(fields)), 400, msg)
	}

	// 未保存时也可以用表单中的配置测试
	expectCode(t, call(t, r, http.MethodPost, "/api/v1/settings/mail/test", body(`,"password":"auth-code","to":"bad"`)), 400, "收件邮箱格式错误")
	expectCode(t, call(t, r, http.MethodPost, "/api/v1/settings/mail/test", body(`,"password":"wrong","to":"me@example.com"`)), 400, "登录失败")
	expectCode(t, call(t, r, http.MethodPost, "/api/v1/settings/mail/test", body(`,"password":"auth-code","to":"me@example.com"`)), 200, "已发送")

	expectCode(t, call(t, r, http.MethodPut, "/api/v1/settings/mail", body(`,"fromName":" 系统通知 ","password":"auth-code"`)), 200, "保存成功")
	cfg = getJSON[mailConfigView](t, r, "/api/v1/settings/mail")
	if cfg.Password != "" || !cfg.HasPassword || cfg.FromName != "系统通知" || cfg.Host != "127.0.0.1" {
		t.Fatalf("saved mail config = %+v", cfg)
	}

	// 密码留空时沿用已保存的密码
	expectCode(t, call(t, r, http.MethodPut, "/api/v1/settings/mail", body(`,"fromName":"新名称"`)), 200, "保存成功")
	expectCode(t, call(t, r, http.MethodPost, "/api/v1/settings/mail/test", body(`,"to":"me@example.com"`)), 200, "已发送")
	if err := sendMail(db, []string{"b@example.com"}, "通知", "<p>hi</p>"); err != nil {
		t.Fatal(err)
	}
	msgs := smtp.Messages()
	if len(msgs) != 3 || msgs[2].To[0] != "b@example.com" || msgs[2].Password != "auth-code" {
		t.Fatalf("messages = %+v", msgs)
	}
	var saved model.MailConfig
	var setting model.Setting
	db.Where("key = ?", model.SettingMail).First(&setting)
	_ = json.Unmarshal([]byte(setting.Value), &saved)
	if saved.Password != "auth-code" || saved.FromName != "新名称" {
		t.Fatalf("stored config = %+v", saved)
	}
}

// newFakeLLM 模拟兼容 OpenAI 的模型服务，只接受 Bearer sk-test
func newFakeLLM(t *testing.T) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		if req.Header.Get("Authorization") != "Bearer sk-test" {
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = w.Write([]byte(`{"error":{"message":"Incorrect API key provided"}}`))
			return
		}
		var body struct {
			Model      string   `json:"model"`
			Input      []string `json:"input"`
			Dimensions int      `json:"dimensions"`
		}
		_ = json.NewDecoder(req.Body).Decode(&body)
		switch req.URL.Path {
		case "/v1/chat/completions":
			_, _ = w.Write([]byte(`{"choices":[{"message":{"role":"assistant","content":" 连接成功 "}}]}`))
		case "/v1/embeddings":
			dims := body.Dimensions
			if dims == 0 {
				dims = 3
			}
			vector, _ := json.Marshal(make([]float32, dims))
			_, _ = w.Write([]byte(`{"data":[{"index":0,"embedding":` + string(vector) + `}]}`))
		default:
			http.NotFound(w, req)
		}
	}))
	t.Cleanup(srv.Close)
	return srv
}

func TestAISetting(t *testing.T) {
	r, db, _ := newServerRouter(t)
	srv := newFakeLLM(t)
	base := srv.URL + "/v1"

	cfg := getJSON[aiConfigView](t, r, "/api/v1/settings/ai")
	if cfg.Chat.Configured() || cfg.Embedding.Configured() || cfg.Chat.HasAPIKey {
		t.Fatalf("default ai config = %+v", cfg)
	}

	for body, msg := range map[string]string{
		`{"chat":{"model":"gpt-4o"}}`:                                             "查询模型：请输入接口地址",
		`{"chat":{"baseUrl":"ftp://x","model":"m"}}`:                              "查询模型：接口地址格式错误",
		`{"chat":{"baseUrl":"https://x/v1?a=1","model":"m"}}`:                     "查询模型：接口地址格式错误",
		`{"chat":{"baseUrl":"https://x/v1"}}`:                                     "查询模型：请输入模型名称",
		`{"embedding":{"baseUrl":"https://x/v1","model":"m","dimensions":-1}}`:    "嵌入模型：向量维度",
		`{"embedding":{"baseUrl":"https://x/v1","model":"m","dimensions":99999}}`: "嵌入模型：向量维度",
	} {
		expectCode(t, call(t, r, http.MethodPut, "/api/v1/settings/ai", body), 400, msg)
	}

	chat := func(fields string) string {
		return `{"target":"chat","config":{"baseUrl":"` + base + `/","model":"gpt-4o"` + fields + `}}`
	}
	embedding := func(fields string) string {
		return `{"target":"embedding","config":{"baseUrl":"` + base + `","model":"text-embedding-3-small"` + fields + `}}`
	}
	expectCode(t, call(t, r, http.MethodPost, "/api/v1/settings/ai/test", `{"target":"x","config":{}}`), 400, "测试对象无效")
	expectCode(t, call(t, r, http.MethodPost, "/api/v1/settings/ai/test", `{"target":"chat","config":{}}`), 400, "请输入接口地址")
	expectCode(t, call(t, r, http.MethodPost, "/api/v1/settings/ai/test", chat(`,"apiKey":"wrong"`)), 400, "Incorrect API key")
	expectCode(t, call(t, r, http.MethodPost, "/api/v1/settings/ai/test", chat(`,"apiKey":"sk-test"`)), 200, "模型回复：连接成功")
	expectCode(t, call(t, r, http.MethodPost, "/api/v1/settings/ai/test", embedding(`,"apiKey":"sk-test"`)), 200, "向量维度：3")
	expectCode(t, call(t, r, http.MethodPost, "/api/v1/settings/ai/test", embedding(`,"apiKey":"sk-test","dimensions":8`)), 200, "向量维度：8")

	save := `{"chat":{"baseUrl":"` + base + `/","apiKey":"sk-test","model":"gpt-4o"},` +
		`"embedding":{"baseUrl":"` + base + `","apiKey":"sk-test","model":"text-embedding-3-small","dimensions":8}}`
	expectCode(t, call(t, r, http.MethodPut, "/api/v1/settings/ai", save), 200, "保存成功")
	cfg = getJSON[aiConfigView](t, r, "/api/v1/settings/ai")
	if cfg.Chat.APIKey != "" || !cfg.Chat.HasAPIKey || cfg.Chat.BaseURL != base || cfg.Embedding.Dimensions != 8 || !cfg.Embedding.HasAPIKey {
		t.Fatalf("saved ai config = %+v", cfg)
	}

	// API Key 留空时沿用已保存的 Key，接口地址改变时要求重新输入
	expectCode(t, call(t, r, http.MethodPost, "/api/v1/settings/ai/test", chat(`,"model":"gpt-4o-mini"`)), 200, "连接成功")
	expectCode(t, call(t, r, http.MethodPost, "/api/v1/settings/ai/test",
		`{"target":"embedding","config":{"baseUrl":"http://127.0.0.1:1/v1","model":"m"}}`), 400, "请重新输入 API Key")
	expectCode(t, call(t, r, http.MethodPut, "/api/v1/settings/ai",
		`{"chat":{"baseUrl":"http://127.0.0.1:1/v1","model":"m"}}`), 400, "查询模型的接口地址已改变")
	expectCode(t, call(t, r, http.MethodPut, "/api/v1/settings/ai",
		`{"chat":{"baseUrl":"`+base+`","model":"gpt-4o-mini"}}`), 200, "保存成功")

	saved, err := loadAIConfig(db)
	if err != nil {
		t.Fatal(err)
	}
	if saved.Chat.APIKey != "sk-test" || saved.Chat.Model != "gpt-4o-mini" || saved.Embedding.Configured() {
		t.Fatalf("stored ai config = %+v", saved)
	}
}
