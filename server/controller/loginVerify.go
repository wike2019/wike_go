package controller

import (
	"encoding/json"
	"errors"
	"html/template"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/gin-gonic/gin"
	"github.com/wike2019/wike_core/func/ctl"
	"go.uber.org/zap"
	"gorm.io/gorm"

	"github.com/wike2019/server/auth"
	"github.com/wike2019/server/geoip"
	"github.com/wike2019/server/mailer"
	"github.com/wike2019/server/model"
)

const (
	// knownIPWindow 内登录成功过的IP及其归属地视为常用登录地点
	knownIPWindow = 90 * 24 * time.Hour
	knownIPLimit  = 100
)

// knownLocation 判断用户近期是否从该IP或同一归属地登录成功过；归属地无法识别时只比较IP
func knownLocation(db *gorm.DB, locator *geoip.Locator, userID uint, ip string) (bool, error) {
	var ips []string
	err := db.Model(&model.LoginLog{}).
		Where("user_id = ? AND success = ? AND created_at > ?", userID, true, time.Now().Add(-knownIPWindow)).
		Group("ip").Order("MAX(id) DESC").Limit(knownIPLimit).Pluck("ip", &ips).Error
	if err != nil {
		return false, err
	}
	region := locator.Lookup(ip)
	for _, known := range ips {
		if known == ip || (region != "" && locator.Lookup(known) == region) {
			return true, nil
		}
	}
	return false, nil
}

// startLoginVerify 向用户邮箱发送登录提醒和验证码，登录需凭返回的 ticket 和验证码完成
func (m *AuthController) startLoginVerify(r *ctl.Controller, user model.User, cfg model.MailConfig) {
	c := r.Context
	ctx := c.Request.Context()
	ticket, code, err := m.session.StartChallenge(ctx, auth.LoginChallenge{UserID: user.ID, Version: user.SessionVersion, IP: c.ClientIP()})
	if errors.Is(err, auth.ErrVerifyTooFrequent) {
		r.Failed(ctl.ParamError, err.Error())
		return
	}
	ctl.Error(err, 500)

	if err := mailer.Send(cfg, []string{user.Email}, "新登录地点验证码", loginVerifyMail(c, user, m.locator.Lookup(c.ClientIP()), code)); err != nil {
		m.logger.Error("发送登录验证码失败", zap.Uint("user_id", user.ID), zap.Error(err))
		ctl.Error(m.session.CancelChallenge(ctx, user.ID, ticket), 500)
		saveLoginLog(m.db, m.logger, c, user.ID, user.Username, false, "新登录地点，验证码邮件发送失败")
		r.Failed(ctl.ParamError, "新登录地点需要邮箱验证，但验证码发送失败，请稍后重试或联系管理员")
		return
	}
	saveLoginLog(m.db, m.logger, c, user.ID, user.Username, false, "新登录地点，已发送邮箱验证码")
	r.OK(gin.H{"verify": gin.H{
		"ticket":    ticket,
		"email":     maskEmail(user.Email),
		"expiresIn": int(auth.VerifyTTL.Seconds()),
	}})
}

func (m *AuthController) loginVerify(c *gin.Context) {
	r := m.SetContext(c)
	var body struct {
		Ticket string `json:"ticket"`
		Code   string `json:"code"`
	}
	if err := json.Unmarshal(r.Data, &body); err != nil {
		r.Failed(ctl.ParamError, "请求体格式错误")
		return
	}
	body.Code = strings.TrimSpace(body.Code)
	if body.Ticket == "" || len(body.Ticket) > 128 {
		r.Failed(ctl.ParamError, auth.ErrVerifyExpired.Error())
		return
	}
	if len(body.Code) != 6 {
		r.Failed(ctl.ParamError, "请输入6位验证码")
		return
	}
	ctx := c.Request.Context()
	ip := c.ClientIP()
	retryAfter, err := m.session.LoginBanned(ctx, ip)
	ctl.Error(err, 500)
	if retryAfter > 0 {
		rejectLoginBanned(c, retryAfter)
		return
	}

	ch, err := m.session.VerifyChallenge(ctx, body.Ticket, body.Code, ip)
	if errors.Is(err, auth.ErrVerifyExpired) {
		r.Failed(ctl.ParamError, err.Error())
		return
	}
	if errors.Is(err, auth.ErrVerifyCode) || errors.Is(err, auth.ErrVerifyTooMany) {
		m.saveVerifyLog(c, ch.UserID, false, "新登录地点，"+err.Error())
		_, recErr := m.session.RecordLoginFailure(ctx, ip)
		ctl.Error(recErr, 500)
		r.Failed(ctl.ParamError, err.Error())
		return
	}
	ctl.Error(err, 500)

	var user model.User
	err = m.db.Select("id", "username", "enabled", "session_version").First(&user, ch.UserID).Error
	if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
		ctl.Error(err, 500)
	}
	if err != nil || !user.Enabled || user.SessionVersion != ch.Version {
		m.saveVerifyLog(c, ch.UserID, false, "新登录地点，验证期间账号状态已变化")
		r.Failed(ctl.ParamError, "账号状态已变化，请重新登录")
		return
	}
	ctl.Error(m.session.ClearLoginFailures(ctx, ip), 500)
	token, err := m.session.Issue(ctx, user.ID, user.SessionVersion)
	ctl.Error(err, 500)
	saveLoginLog(m.db, m.logger, c, user.ID, user.Username, true, "新登录地点，邮箱验证通过，登录成功")
	r.OK(gin.H{"token": token})
}

func (m *AuthController) saveVerifyLog(c *gin.Context, userID uint, success bool, message string) {
	var username string
	if err := m.db.Model(&model.User{}).Where("id = ?", userID).Pluck("username", &username).Error; err != nil {
		m.logger.Error("查询登录用户失败", zap.Uint("user_id", userID), zap.Error(err))
	}
	saveLoginLog(m.db, m.logger, c, userID, username, success, message)
}

func loginVerifyMail(c *gin.Context, user model.User, location, code string) string {
	device := c.Request.UserAgent()
	if utf8.RuneCountInString(device) > 200 {
		device = string([]rune(device)[:200]) + "…"
	}
	if device == "" {
		device = "未知"
	}
	if location == "" {
		location = "未知"
	}
	return "<p>您的账号 <b>" + template.HTMLEscapeString(user.Username) + "</b> 正在新的地点登录：</p>" +
		"<p>地点：" + template.HTMLEscapeString(location) + "<br>" +
		"IP：" + template.HTMLEscapeString(c.ClientIP()) + "<br>" +
		"时间：" + time.Now().Format(logTimeLayout) + "<br>" +
		"设备：" + template.HTMLEscapeString(device) + "</p>" +
		"<p>验证码：<b style=\"font-size:20px;letter-spacing:4px\">" + code + "</b></p>" +
		"<p>验证码" + strconv.Itoa(int(auth.VerifyTTL.Minutes())) + "分钟内有效，请勿泄露给他人。</p>" +
		"<p>如非本人操作，说明您的密码可能已泄露，请勿提供验证码，并尽快联系管理员修改密码。</p>"
}

// maskEmail 仅保留邮箱用户名首字符和域名，如 a***@example.com
func maskEmail(email string) string {
	name, domain, ok := strings.Cut(email, "@")
	if !ok || name == "" {
		return "***"
	}
	first, _ := utf8.DecodeRuneInString(name)
	return string(first) + "***@" + domain
}
