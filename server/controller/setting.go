package controller

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"html/template"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"net"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/wike2019/wike_core/func/ctl"
	"github.com/wike2019/wike_core/kernel"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"github.com/wike2019/server/llm"
	"github.com/wike2019/server/mailer"
	"github.com/wike2019/server/model"
)

type SettingController struct {
	ctl.Controller
	db *gorm.DB
}

func NewSettingController(coreDb *kernel.CoreDb) *SettingController {
	if err := model.Migrate(coreDb.DB); err != nil {
		panic("failed to migrate setting tables: " + err.Error())
	}
	return &SettingController{db: coreDb.DB}
}

func (m *SettingController) Path() string {
	return "/api/v1/settings"
}

func (m *SettingController) GroupName() string {
	return "系统配置"
}

func (m *SettingController) Build(r *kernel.Router, _ *kernel.GCore) {
	r.GET("/password-policy", "获取密码复杂度配置", m.passwordPolicy)
	r.PUT("/password-policy", "保存密码复杂度配置", m.savePasswordPolicy)
	r.GET("/mail", "获取发件邮箱配置", m.mailConfig)
	r.PUT("/mail", "保存发件邮箱配置", m.saveMailConfig)
	r.POST("/mail/test", "发送测试邮件", m.testMail)
	r.GET("/ai", "获取大模型配置", m.aiConfig)
	r.PUT("/ai", "保存大模型配置", m.saveAIConfig)
	r.POST("/ai/test", "测试大模型连接", m.testAI)
}

// aiTestTimeout 需小于 HTTP 服务的写超时，否则前端收不到失败原因
const aiTestTimeout = 25 * time.Second

// aiModelView 不返回 API Key，只告知是否已设置
type aiModelView struct {
	model.AIModelConfig
	HasAPIKey bool `json:"hasApiKey"`
}

type aiEmbeddingView struct {
	model.AIEmbeddingConfig
	HasAPIKey bool `json:"hasApiKey"`
}

type aiConfigView struct {
	Chat      aiModelView     `json:"chat"`
	Embedding aiEmbeddingView `json:"embedding"`
	Vision    aiModelView     `json:"vision"`
	Rerank    aiModelView     `json:"rerank"`
}

func newAIModelView(cfg model.AIModelConfig) aiModelView {
	view := aiModelView{AIModelConfig: cfg, HasAPIKey: cfg.APIKey != ""}
	view.APIKey = ""
	return view
}

func (m *SettingController) aiConfig(c *gin.Context) {
	r := m.SetContext(c)
	cfg, err := loadAIConfig(m.db)
	ctl.Error(err, 500)
	view := aiConfigView{
		Chat:      newAIModelView(cfg.Chat),
		Embedding: aiEmbeddingView{AIEmbeddingConfig: cfg.Embedding, HasAPIKey: cfg.Embedding.APIKey != ""},
		Vision:    newAIModelView(cfg.Vision),
		Rerank:    newAIModelView(cfg.Rerank),
	}
	view.Embedding.APIKey = ""
	r.OK(view)
}

func (m *SettingController) saveAIConfig(c *gin.Context) {
	r := m.SetContext(c)
	var cfg model.AIConfig
	if err := json.Unmarshal(r.Data, &cfg); err != nil {
		r.Failed(ctl.ParamError, "请求体格式错误")
		return
	}
	cfg.Normalize()
	if msg := cfg.Validate(); msg != "" {
		r.Failed(ctl.ParamError, msg)
		return
	}
	saved, err := loadAIConfig(m.db)
	ctl.Error(err, 500)
	if !keepAIKey(r, "查询模型", &cfg.Chat, saved.Chat) || !keepAIKey(r, "嵌入模型", &cfg.Embedding.AIModelConfig, saved.Embedding.AIModelConfig) ||
		!keepAIKey(r, "视觉模型", &cfg.Vision, saved.Vision) || !keepAIKey(r, "重排序模型", &cfg.Rerank, saved.Rerank) {
		return
	}
	value, err := json.Marshal(cfg)
	ctl.Error(err, 500)
	ctl.Error(m.db.Clauses(clause.OnConflict{UpdateAll: true}).
		Create(&model.Setting{Key: model.SettingAI, Value: string(value)}).Error, 500)
	r.OKWithMsg("保存成功")
}

// testAI 使用请求中的配置（未保存也可以）调用一次查询模型或嵌入模型
func (m *SettingController) testAI(c *gin.Context) {
	r := m.SetContext(c)
	var body struct {
		Target string                  `json:"target"`
		Config model.AIEmbeddingConfig `json:"config"`
	}
	if err := json.Unmarshal(r.Data, &body); err != nil {
		r.Failed(ctl.ParamError, "请求体格式错误")
		return
	}
	cfg := body.Config
	cfg.Normalize()
	saved, err := loadAIConfig(m.db)
	ctl.Error(err, 500)
	var name, msg string
	var savedModel model.AIModelConfig
	switch body.Target {
	case "chat":
		name, savedModel, msg = "查询模型", saved.Chat, cfg.AIModelConfig.Validate()
	case "embedding":
		name, savedModel, msg = "嵌入模型", saved.Embedding.AIModelConfig, cfg.Validate()
	case "vision":
		name, savedModel, msg = "视觉模型", saved.Vision, cfg.AIModelConfig.Validate()
	case "rerank":
		name, savedModel, msg = "重排序模型", saved.Rerank, cfg.AIModelConfig.Validate()
	default:
		r.Failed(ctl.ParamError, "测试对象无效")
		return
	}
	if msg == "" && !cfg.Configured() {
		msg = "请输入接口地址"
	}
	if msg != "" {
		r.Failed(ctl.ParamError, strings.TrimPrefix(msg, name+"："))
		return
	}
	if !keepAIKey(r, name, &cfg.AIModelConfig, savedModel) {
		return
	}

	ctx, cancel := context.WithTimeout(c.Request.Context(), aiTestTimeout)
	defer cancel()
	switch body.Target {
	case "chat":
		reply, err := llm.Chat(ctx, cfg.AIModelConfig, []llm.Message{{Role: "user", Content: "你好，请简短回复“连接成功”"}})
		if err != nil {
			r.Failed(ctl.ParamError, err.Error())
			return
		}
		r.OKWithMsg("连接成功，模型回复：" + truncateRunes(strings.TrimSpace(reply), 100))
		return
	case "vision":
		reply, err := llm.Describe(ctx, cfg.AIModelConfig, "这张图片主要是什么颜色？请简短回答。", testImageDataURL())
		if err != nil {
			r.Failed(ctl.ParamError, err.Error())
			return
		}
		r.OKWithMsg("连接成功，模型回复：" + truncateRunes(strings.TrimSpace(reply), 100))
		return
	case "rerank":
		results, err := llm.Rerank(ctx, cfg.AIModelConfig, "知识库是什么", []string{"今天天气晴朗", "知识库用于存放和检索企业文档"}, 2)
		if err != nil {
			r.Failed(ctl.ParamError, err.Error())
			return
		}
		if len(results) == 0 {
			r.Failed(ctl.ParamError, "模型未返回排序结果")
			return
		}
		r.OKWithMsg(fmt.Sprintf("连接成功，最相关的是第%d条，分数 %.3f", results[0].Index+1, results[0].Score))
		return
	}
	vectors, err := llm.Embed(ctx, cfg, []string{"连接测试"})
	if err != nil {
		r.Failed(ctl.ParamError, err.Error())
		return
	}
	r.OKWithMsg(fmt.Sprintf("连接成功，向量维度：%d", len(vectors[0])))
}

// keepAIKey 在 API Key 留空时沿用已保存的 Key；接口地址改变时要求重新输入，避免已保存的 Key 被发往其他地址。
// 校验失败时已写出失败响应
func keepAIKey(r *ctl.Controller, name string, cfg *model.AIModelConfig, saved model.AIModelConfig) bool {
	if cfg.APIKey != "" || !cfg.Configured() || saved.APIKey == "" {
		return true
	}
	if cfg.BaseURL != saved.BaseURL {
		r.Failed(ctl.ParamError, name+"的接口地址已改变，请重新输入 API Key")
		return false
	}
	cfg.APIKey = saved.APIKey
	return true
}

// testImageDataURL 生成一张 64x64 的纯红色 PNG，部分视觉模型拒绝过小的图片
func testImageDataURL() string {
	img := image.NewRGBA(image.Rect(0, 0, 64, 64))
	draw.Draw(img, img.Bounds(), &image.Uniform{C: color.RGBA{R: 220, A: 255}}, image.Point{}, draw.Src)
	var buf bytes.Buffer
	_ = png.Encode(&buf, img)
	return "data:image/png;base64," + base64.StdEncoding.EncodeToString(buf.Bytes())
}

func truncateRunes(s string, n int) string {
	if r := []rune(s); len(r) > n {
		return string(r[:n]) + "…"
	}
	return s
}

func loadAIConfig(db *gorm.DB) (model.AIConfig, error) {
	return model.LoadAIConfig(db)
}

// mailConfigView 不返回密码，只告知是否已设置
type mailConfigView struct {
	model.MailConfig
	HasPassword bool `json:"hasPassword"`
}

func (m *SettingController) mailConfig(c *gin.Context) {
	r := m.SetContext(c)
	cfg, err := loadMailConfig(m.db)
	ctl.Error(err, 500)
	view := mailConfigView{MailConfig: cfg, HasPassword: cfg.Password != ""}
	view.Password = ""
	r.OK(view)
}

func (m *SettingController) saveMailConfig(c *gin.Context) {
	r := m.SetContext(c)
	var cfg model.MailConfig
	if err := json.Unmarshal(r.Data, &cfg); err != nil {
		r.Failed(ctl.ParamError, "请求体格式错误")
		return
	}
	if !m.prepareMailConfig(r, &cfg) {
		return
	}
	value, err := json.Marshal(cfg)
	ctl.Error(err, 500)
	ctl.Error(m.db.Clauses(clause.OnConflict{UpdateAll: true}).
		Create(&model.Setting{Key: model.SettingMail, Value: string(value)}).Error, 500)
	r.OKWithMsg("保存成功")
}

// testMail 使用请求中的配置（未保存也可以）向指定邮箱发送一封测试邮件
func (m *SettingController) testMail(c *gin.Context) {
	r := m.SetContext(c)
	var body struct {
		model.MailConfig
		To string `json:"to"`
	}
	if err := json.Unmarshal(r.Data, &body); err != nil {
		r.Failed(ctl.ParamError, "请求体格式错误")
		return
	}
	body.To = strings.TrimSpace(body.To)
	if !model.ValidMailAddress(body.To) {
		r.Failed(ctl.ParamError, "收件邮箱格式错误")
		return
	}
	cfg := body.MailConfig
	if !m.prepareMailConfig(r, &cfg) {
		return
	}
	html := "<p>这是一封测试邮件，收到说明发件邮箱配置正确。</p>" +
		"<p>SMTP服务器：" + template.HTMLEscapeString(net.JoinHostPort(cfg.Host, strconv.Itoa(cfg.Port))) + "</p>" +
		"<p>发送时间：" + time.Now().Format(logTimeLayout) + "</p>"
	if err := mailer.Send(cfg, []string{body.To}, "测试邮件", html); err != nil {
		r.Failed(ctl.ParamError, err.Error())
		return
	}
	r.OKWithMsg("测试邮件已发送，请查收")
}

// prepareMailConfig 规范化并校验配置，密码留空时沿用已保存的密码；校验失败时已写出失败响应
func (m *SettingController) prepareMailConfig(r *ctl.Controller, cfg *model.MailConfig) bool {
	cfg.Normalize()
	if msg := cfg.Validate(); msg != "" {
		r.Failed(ctl.ParamError, msg)
		return false
	}
	if cfg.Password == "" {
		saved, err := loadMailConfig(m.db)
		ctl.Error(err, 500)
		if saved.Password != "" && (cfg.Host != saved.Host || cfg.Port != saved.Port ||
			cfg.Encryption != saved.Encryption || cfg.LoginName() != saved.LoginName()) {
			r.Failed(ctl.ParamError, "服务器、端口、加密方式或账号已改变，请重新输入邮箱密码")
			return false
		}
		cfg.Password = saved.Password
	}
	return true
}

// loadMailConfig 未保存过配置时返回默认配置，此时 Configured 为 false
func loadMailConfig(db *gorm.DB) (model.MailConfig, error) {
	cfg := model.DefaultMailConfig()
	var setting model.Setting
	err := db.Where(&model.Setting{Key: model.SettingMail}).First(&setting).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return cfg, nil
	}
	if err != nil {
		return cfg, err
	}
	return cfg, json.Unmarshal([]byte(setting.Value), &cfg)
}

// sendMail 使用已保存的发件邮箱发送 HTML 邮件，供其他业务调用
func sendMail(db *gorm.DB, to []string, subject, html string) error {
	cfg, err := loadMailConfig(db)
	if err != nil {
		return err
	}
	return mailer.Send(cfg, to, subject, html)
}

func (m *SettingController) passwordPolicy(c *gin.Context) {
	r := m.SetContext(c)
	policy, err := loadPasswordPolicy(m.db)
	ctl.Error(err, 500)
	r.OK(policy)
}

func (m *SettingController) savePasswordPolicy(c *gin.Context) {
	r := m.SetContext(c)
	var policy model.PasswordPolicy
	if err := json.Unmarshal(r.Data, &policy); err != nil {
		r.Failed(ctl.ParamError, "请求体格式错误")
		return
	}
	if msg := policy.Validate(); msg != "" {
		r.Failed(ctl.ParamError, msg)
		return
	}
	value, err := json.Marshal(policy)
	ctl.Error(err, 500)
	ctl.Error(m.db.Clauses(clause.OnConflict{UpdateAll: true}).
		Create(&model.Setting{Key: model.SettingPasswordPolicy, Value: string(value)}).Error, 500)
	r.OKWithMsg("保存成功")
}

// loadPasswordPolicy 未保存过配置时返回默认策略
func loadPasswordPolicy(db *gorm.DB) (model.PasswordPolicy, error) {
	policy := model.DefaultPasswordPolicy()
	var setting model.Setting
	err := db.Where(&model.Setting{Key: model.SettingPasswordPolicy}).First(&setting).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return policy, nil
	}
	if err != nil {
		return policy, err
	}
	return policy, json.Unmarshal([]byte(setting.Value), &policy)
}
