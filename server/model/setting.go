package model

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"

	"gorm.io/gorm"
)

// Setting 为系统配置，每项配置以 JSON 存在 Value 中
type Setting struct {
	Key   string `gorm:"primaryKey"`
	Value string
}

const (
	SettingPasswordPolicy = "password_policy"
	SettingMail           = "mail"
	SettingAI             = "ai"
)

// AIModelConfig 为兼容 OpenAI 接口的模型服务配置；BaseURL 如 https://api.openai.com/v1，本地 Ollama 等可不填 APIKey
type AIModelConfig struct {
	BaseURL string `json:"baseUrl"`
	APIKey  string `json:"apiKey"`
	Model   string `json:"model"`
}

// AIEmbeddingConfig 为嵌入模型配置，Dimensions 为 0 时使用模型默认维度
type AIEmbeddingConfig struct {
	AIModelConfig
	Dimensions int `json:"dimensions"`
}

// AIConfig 为大模型配置：Chat 用于问答查询，Embedding 用于生成文本向量，Vision 用于把知识库文档中的图片转成文字，
// Rerank 用于对知识库召回结果重新排序；各项留空表示不启用
type AIConfig struct {
	Chat      AIModelConfig     `json:"chat"`
	Embedding AIEmbeddingConfig `json:"embedding"`
	Vision    AIModelConfig     `json:"vision"`
	Rerank    AIModelConfig     `json:"rerank"`
}

const AIMaxDimensions = 16384

// Configured 表示是否已配置该模型，未配置时不能调用
func (c AIModelConfig) Configured() bool {
	return c.BaseURL != ""
}

// Normalize 去掉各字段首尾空白和接口地址末尾的斜杠
func (c *AIModelConfig) Normalize() {
	c.BaseURL = strings.TrimRight(strings.TrimSpace(c.BaseURL), "/")
	c.APIKey = strings.TrimSpace(c.APIKey)
	c.Model = strings.TrimSpace(c.Model)
}

// Validate 校验配置本身是否合法，不检查 APIKey 是否为空；全部留空视为不启用
func (c AIModelConfig) Validate() string {
	if c == (AIModelConfig{}) {
		return ""
	}
	u, err := url.Parse(c.BaseURL)
	switch {
	case c.BaseURL == "":
		return "请输入接口地址"
	case len(c.BaseURL) > 256 || err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" ||
		u.User != nil || u.RawQuery != "" || u.Fragment != "":
		return "接口地址格式错误，需为 http:// 或 https:// 开头的地址"
	case c.Model == "":
		return "请输入模型名称"
	case utf8.RuneCountInString(c.Model) > 128:
		return "模型名称不能超过128个字符"
	case len(c.APIKey) > 512:
		return "API Key 不能超过512个字符"
	}
	return ""
}

func (c *AIConfig) Normalize() {
	c.Chat.Normalize()
	c.Embedding.Normalize()
	c.Vision.Normalize()
	c.Rerank.Normalize()
}

func (c AIConfig) Validate() string {
	if msg := c.Chat.Validate(); msg != "" {
		return "查询模型：" + msg
	}
	if msg := c.Embedding.Validate(); msg != "" {
		return msg
	}
	if msg := c.Vision.Validate(); msg != "" {
		return "视觉模型：" + msg
	}
	if msg := c.Rerank.Validate(); msg != "" {
		return "重排序模型：" + msg
	}
	return ""
}

// LoadAIConfig 未保存过配置时返回空配置，此时各模型均未启用
func LoadAIConfig(db *gorm.DB) (AIConfig, error) {
	var cfg AIConfig
	var setting Setting
	err := db.Where(&Setting{Key: SettingAI}).First(&setting).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return cfg, nil
	}
	if err != nil {
		return cfg, err
	}
	return cfg, json.Unmarshal([]byte(setting.Value), &cfg)
}

func (c AIEmbeddingConfig) Validate() string {
	if msg := c.AIModelConfig.Validate(); msg != "" {
		return "嵌入模型：" + msg
	}
	if c.Dimensions < 0 || c.Dimensions > AIMaxDimensions {
		return fmt.Sprintf("嵌入模型：向量维度需为0-%d", AIMaxDimensions)
	}
	return ""
}

// 发件邮箱的连接加密方式
const (
	MailEncryptionSSL      = "ssl"      // 连接即加密，常用端口 465
	MailEncryptionStartTLS = "starttls" // 明文连接后升级加密，常用端口 587
	MailEncryptionNone     = "none"     // 不加密，密码明文传输
)

// MailConfig 为发件邮箱（SMTP）配置；Username 为空时用 From 登录，Password 多为邮箱服务商提供的授权码
type MailConfig struct {
	Host       string `json:"host"`
	Port       int    `json:"port"`
	Encryption string `json:"encryption"`
	From       string `json:"from"`
	FromName   string `json:"fromName"`
	Username   string `json:"username"`
	Password   string `json:"password"`
}

func DefaultMailConfig() MailConfig {
	return MailConfig{Port: 465, Encryption: MailEncryptionSSL}
}

// Configured 表示是否已配置发件邮箱，未配置时不能发送邮件
func (c MailConfig) Configured() bool {
	return c.Host != ""
}

// LoginName 返回 SMTP 登录账号
func (c MailConfig) LoginName() string {
	if c.Username != "" {
		return c.Username
	}
	return c.From
}

// Normalize 去掉各字段首尾空白，密码除外
func (c *MailConfig) Normalize() {
	c.Host = strings.TrimSpace(c.Host)
	c.Encryption = strings.TrimSpace(c.Encryption)
	c.From = strings.TrimSpace(c.From)
	c.FromName = strings.TrimSpace(c.FromName)
	c.Username = strings.TrimSpace(c.Username)
}

// Validate 校验配置本身是否合法，不检查密码是否为空
func (c MailConfig) Validate() string {
	switch {
	case c.Host == "":
		return "请输入SMTP服务器"
	case utf8.RuneCountInString(c.Host) > 128 || strings.ContainsAny(c.Host, " /:"):
		return "SMTP服务器格式错误"
	case c.Port < 1 || c.Port > 65535:
		return "端口需为1-65535"
	case c.Encryption != MailEncryptionSSL && c.Encryption != MailEncryptionStartTLS && c.Encryption != MailEncryptionNone:
		return "加密方式无效"
	case !ValidMailAddress(c.From):
		return "发件邮箱格式错误"
	case utf8.RuneCountInString(c.FromName) > 64:
		return "发件人名称不能超过64个字符"
	case utf8.RuneCountInString(c.Username) > 128:
		return "账号不能超过128个字符"
	case utf8.RuneCountInString(c.Password) > 256:
		return "密码不能超过256个字符"
	}
	return ""
}

var mailPattern = regexp.MustCompile(`^[^\s@<>",;]+@[^\s@<>",;]+\.[^\s@<>",;]+$`)

// ValidMailAddress 校验单个邮箱地址，不接受带名称的形式
func ValidMailAddress(addr string) bool {
	return len(addr) <= 254 && mailPattern.MatchString(addr)
}

const (
	PasswordMinLengthLimit = 6
	PasswordMaxLength      = 32
)

// PasswordPolicy 为新增用户和重置密码时的密码复杂度要求
type PasswordPolicy struct {
	MinLength      int  `json:"minLength"`
	RequireUpper   bool `json:"requireUpper"`
	RequireLower   bool `json:"requireLower"`
	RequireDigit   bool `json:"requireDigit"`
	RequireSpecial bool `json:"requireSpecial"`
}

func DefaultPasswordPolicy() PasswordPolicy {
	return PasswordPolicy{MinLength: 8}
}

// Validate 校验策略本身是否合法
func (p PasswordPolicy) Validate() string {
	if p.MinLength < PasswordMinLengthLimit || p.MinLength > PasswordMaxLength {
		return fmt.Sprintf("最小长度需为%d-%d位", PasswordMinLengthLimit, PasswordMaxLength)
	}
	return ""
}

// Check 返回密码不满足策略的原因，满足时返回空字符串；特殊字符指字母、数字和空白以外的字符
func (p PasswordPolicy) Check(password string) string {
	if utf8.RuneCountInString(password) > PasswordMaxLength {
		return fmt.Sprintf("密码不能超过%d位", PasswordMaxLength)
	}
	var upper, lower, digit, special bool
	for _, r := range password {
		switch {
		case unicode.IsUpper(r):
			upper = true
		case unicode.IsLower(r):
			lower = true
		case unicode.IsDigit(r):
			digit = true
		case !unicode.IsLetter(r) && !unicode.IsSpace(r):
			special = true
		}
	}
	if utf8.RuneCountInString(password) >= p.MinLength &&
		(upper || !p.RequireUpper) && (lower || !p.RequireLower) &&
		(digit || !p.RequireDigit) && (special || !p.RequireSpecial) {
		return ""
	}
	return p.Describe()
}

// Describe 返回策略的文字描述，如「密码至少8位，且需包含大写字母、数字」
func (p PasswordPolicy) Describe() string {
	var kinds []string
	for _, k := range []struct {
		on   bool
		name string
	}{
		{p.RequireUpper, "大写字母"}, {p.RequireLower, "小写字母"}, {p.RequireDigit, "数字"}, {p.RequireSpecial, "特殊字符"},
	} {
		if k.on {
			kinds = append(kinds, k.name)
		}
	}
	msg := fmt.Sprintf("密码需为%d-%d位", p.MinLength, PasswordMaxLength)
	if len(kinds) > 0 {
		msg += "，且包含" + strings.Join(kinds, "、")
	}
	return msg
}
