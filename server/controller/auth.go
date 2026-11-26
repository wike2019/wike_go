package controller

import (
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"strconv"
	"strings"

	"github.com/gin-gonic/gin"
	"github.com/wike2019/wike_core/func/ctl"
	"github.com/wike2019/wike_core/kernel"
	"github.com/wike2019/wike_core/utils"
	"go.uber.org/zap"
	"gorm.io/gorm"

	"github.com/wike2019/server/auth"
	"github.com/wike2019/server/geoip"
	"github.com/wike2019/server/model"
)

const (
	defaultAdminUsername = "admin"
	defaultAdminPassword = "123456"

	// userIDKey 为当前登录用户ID在 gin.Context 中的键，由鉴权中间件写入
	userIDKey = "user_id"
)

type profileResult struct {
	User       model.User           `json:"user"`
	Permission model.RolePermission `json:"permission"`
}

type AuthController struct {
	ctl.Controller
	db      *gorm.DB
	session *auth.Session
	locator *geoip.Locator
	logger  *zap.Logger
}

func NewAuthController(coreDb *kernel.CoreDb, g *kernel.GCore, session *auth.Session, locator *geoip.Locator, logger *zap.Logger) *AuthController {
	if err := model.Migrate(coreDb.DB); err != nil {
		panic("failed to migrate auth tables: " + err.Error())
	}
	if err := seedAdmin(coreDb.DB); err != nil {
		panic("failed to create default admin: " + err.Error())
	}
	m := &AuthController{db: coreDb.DB, session: session, locator: locator, logger: logger}
	// 内核在全部控制器构造完成后才把全局中间件挂到 gin 上，所以在这里注册能对所有路由生效
	g.GlobalUse(m.authenticate)
	return m
}

// seedAdmin 首次初始化或替换旧默认密码时必须提供 WIKE_ADMIN_PASSWORD。
// 已有安全密码的管理员不受影响，已有普通账号不会被提升为超级管理员。
func seedAdmin(db *gorm.DB) error {
	var admins []model.User
	if err := db.Where("is_admin = ?", true).Find(&admins).Error; err != nil {
		return err
	}
	if len(admins) > 0 {
		return db.Transaction(func(tx *gorm.DB) error {
			for _, admin := range admins {
				if demoMode() && os.Getenv("WIKE_ADMIN_PASSWORD") == "" {
					// demo 模式未显式指定密码：admin 的密码不是演示密码就重置并使旧会话失效；已经是时不动，避免重启踢掉已登录的人
					if utils.PasswordVerify(demoAdminPassword, admin.Password) {
						continue
					}
					hash, err := utils.PasswordHash(demoAdminPassword)
					if err != nil {
						return err
					}
					if err := tx.Model(&model.User{}).Where("id = ?", admin.ID).
						Updates(map[string]any{"password": hash, "session_version": gorm.Expr("session_version + 1")}).Error; err != nil {
						return err
					}
					continue
				}
				if !utils.PasswordVerify(defaultAdminPassword, admin.Password) {
					continue
				}
				hash, err := bootstrapPasswordHash()
				if err != nil {
					return errors.New("检测到旧默认管理员密码；" + err.Error())
				}
				if err := tx.Model(&model.User{}).Where("id = ? AND password = ?", admin.ID, admin.Password).
					Updates(map[string]any{"password": hash, "session_version": gorm.Expr("session_version + 1")}).Error; err != nil {
					return err
				}
			}
			return nil
		})
	}
	var existing model.User
	err := db.Select("id").Where("username = ?", defaultAdminUsername).First(&existing).Error
	if err == nil {
		return errors.New("admin 用户已存在但不是超级管理员，请人工确认账号归属后初始化")
	}
	if !errors.Is(err, gorm.ErrRecordNotFound) {
		return err
	}
	hash, err := bootstrapPasswordHash()
	if err != nil {
		return err
	}
	return db.Create(&model.User{
		Username: defaultAdminUsername,
		Password: hash,
		Nickname: "超级管理员",
		Enabled:  true,
		IsAdmin:  true,
	}).Error
}

func bootstrapPasswordHash() (string, error) {
	password := os.Getenv("WIKE_ADMIN_PASSWORD")
	if password == "" && demoMode() {
		// demo 模式未显式指定密码时使用固定演示密码，跳过正式环境的密码策略
		return utils.PasswordHash(demoAdminPassword)
	}
	if password == "" {
		return "", errors.New("首次初始化或替换旧默认管理员密码必须设置 WIKE_ADMIN_PASSWORD")
	}
	policy := model.PasswordPolicy{MinLength: 12, RequireUpper: true, RequireLower: true, RequireDigit: true}
	if msg := policy.Check(password); msg != "" {
		return "", errors.New("请设置 WIKE_ADMIN_PASSWORD：" + msg)
	}
	return utils.PasswordHash(password)
}

func (m *AuthController) Path() string {
	return "/api/v1/auth"
}

func (m *AuthController) GroupName() string {
	return "登录认证"
}

func (m *AuthController) Build(r *kernel.Router, _ *kernel.GCore) {
	r.POST("/login", "账号密码登录", m.login)
	r.POST("/login/verify", "新登录地点邮箱验证码确认", m.loginVerify)
	r.POST("/logout", "退出登录", m.logout)
	r.GET("/profile", "获取当前登录用户及其权限", m.profile)
}

// authenticate 校验 Authorization: Bearer <token>，通过后写入当前用户ID
func (m *AuthController) authenticate(c *gin.Context) {
	if (c.Request.Method == http.MethodPost && (c.FullPath() == "/api/v1/auth/login" || c.FullPath() == "/api/v1/auth/login/verify")) ||
		(c.Request.Method == http.MethodGet && (c.FullPath() == "/api/v1/health" || c.FullPath() == meetingWSPath || c.FullPath() == kbImagePath)) {
		c.Next()
		return
	}
	ctx := c.Request.Context()
	token := strings.TrimPrefix(c.GetHeader("Authorization"), "Bearer ")
	userID, version, err := m.session.Verify(ctx, token)
	if errors.Is(err, auth.ErrInvalidToken) || errors.Is(err, auth.ErrKicked) {
		unauthorized(c, err.Error())
		return
	}
	ctl.Error(err, 500)

	var user model.User
	err = m.db.Select("id", "enabled", "is_admin", "session_version").First(&user, userID).Error
	if errors.Is(err, gorm.ErrRecordNotFound) || (err == nil && !user.Enabled) {
		ctl.Error(m.session.Revoke(ctx, userID), 500)
		unauthorized(c, "账号不存在或已被禁用")
		return
	}
	ctl.Error(err, 500)
	if version != user.SessionVersion {
		unauthorized(c, "登录已失效，请重新登录")
		return
	}
	if err := m.session.Touch(ctx, token, c.ClientIP(), c.Request.UserAgent()); err != nil {
		m.logger.Warn("记录在线会话失败", zap.Uint("user_id", user.ID), zap.Error(err))
	}

	// demo 模式在会话校验之后、写入用户ID之前拦截，失效会话仍返回 401，被拒绝的请求也不写操作日志
	if rejectDemoWrite(c) {
		return
	}

	c.Set(userIDKey, user.ID)
	// 数据权限约定未设置 operatorKey 时不做过滤，超级管理员因此能看到全部数据
	if !user.IsAdmin {
		c.Set(operatorKey, user.ID)
		if !m.authorize(c, user.ID) {
			return
		}
	}
	c.Next()
}

// guardAdmin 拒绝对超级管理员执行 action（如删除、禁用），已拒绝时返回 false
func guardAdmin(db *gorm.DB, r *ctl.Controller, id uint, action string) bool {
	var count int64
	ctl.Error(db.Model(&model.User{}).Where("id = ? AND is_admin = ?", id, true).Count(&count).Error, 500)
	if count > 0 {
		r.Failed(ctl.ParamError, "超级管理员不能"+action)
		return false
	}
	return true
}

func unauthorized(c *gin.Context, msg string) {
	c.Set("error_code", int(ctl.UnAuthorized))
	c.Set("error_msg", msg)
	c.AbortWithStatusJSON(http.StatusUnauthorized, gin.H{
		"code":     ctl.UnAuthorized,
		"msg":      msg,
		"trace_id": c.GetString("trace_id"),
	})
}

func (m *AuthController) login(c *gin.Context) {
	r := m.SetContext(c)
	var body struct {
		Username string `json:"username"`
		Password string `json:"password"`
	}
	if err := json.Unmarshal(r.Data, &body); err != nil {
		r.Failed(ctl.ParamError, "请求体格式错误")
		return
	}
	body.Username = strings.TrimSpace(body.Username)
	if body.Username == "" || body.Password == "" {
		r.Failed(ctl.ParamError, "请输入用户名和密码")
		return
	}
	if len(body.Username) > 32 || len(body.Password) > 128 {
		r.Failed(ctl.ParamError, "用户名或密码错误")
		return
	}
	ip := c.ClientIP()
	retryAfter, err := m.session.LoginBanned(c.Request.Context(), ip)
	ctl.Error(err, 500)
	if retryAfter > 0 {
		rejectLoginBanned(c, retryAfter)
		return
	}

	var user model.User
	err = m.db.Where("username = ?", body.Username).First(&user).Error
	if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
		ctl.Error(err, 500)
	}
	var failMsg string
	switch {
	case err != nil || !utils.PasswordVerify(body.Password, user.Password):
		failMsg = "用户名或密码错误"
	case !user.Enabled:
		failMsg = "账号已被禁用"
	}
	if failMsg != "" {
		saveLoginLog(m.db, m.logger, c, user.ID, body.Username, false, failMsg)
		_, recErr := m.session.RecordLoginFailure(c.Request.Context(), ip)
		ctl.Error(recErr, 500)
		r.Failed(ctl.ParamError, failMsg)
		return
	}

	ctl.Error(m.session.ClearLoginFailures(c.Request.Context(), ip), 500)
	known, err := knownLocation(m.db, m.locator, user.ID, ip)
	ctl.Error(err, 500)
	if !known {
		mailCfg, err := loadMailConfig(m.db)
		ctl.Error(err, 500)
		// 未配置发件邮箱或用户没有邮箱时无法验证，按原流程放行
		if mailCfg.Configured() && model.ValidMailAddress(user.Email) {
			m.startLoginVerify(r, user, mailCfg)
			return
		}
	}

	token, err := m.session.Issue(c.Request.Context(), user.ID, user.SessionVersion)
	ctl.Error(err, 500)
	saveLoginLog(m.db, m.logger, c, user.ID, user.Username, true, "登录成功")
	r.OK(gin.H{"token": token})
}

func rejectLoginBanned(c *gin.Context, retryAfter int) {
	c.Header("Retry-After", strconv.Itoa(retryAfter))
	c.AbortWithStatusJSON(http.StatusTooManyRequests, gin.H{
		"code": 429,
		"msg":  "登录失败次数过多，该IP已被限制1小时",
	})
}

func (m *AuthController) logout(c *gin.Context) {
	r := m.SetContext(c)
	ctl.Error(m.session.Revoke(c.Request.Context(), c.GetUint(userIDKey)), 500)
	r.OKWithMsg("已退出登录")
}

// profile 返回当前用户信息，以及其全部角色合并后的菜单和按钮权限；超级管理员不返回权限明细
func (m *AuthController) profile(c *gin.Context) {
	r := m.SetContext(c)
	var user model.User
	ctl.Error(m.db.First(&user, c.GetUint(userIDKey)).Error, 500)

	var roleIDs, deptIDs []uint
	ctl.Error(m.db.Model(&model.UserRole{}).Where("user_id = ?", user.ID).Order("role_id").Pluck("role_id", &roleIDs).Error, 500)
	ctl.Error(m.db.Model(&model.UserDept{}).Where("user_id = ?", user.ID).Order("dept_id").Pluck("dept_id", &deptIDs).Error, 500)
	user.RoleIDs = nonNilIDs(roleIDs)
	user.DeptIDs = nonNilIDs(deptIDs)

	perm := model.RolePermission{MenuIDs: []uint{}, Buttons: map[uint][]string{}}
	if !user.IsAdmin && len(roleIDs) > 0 {
		var menuIDs []uint
		ctl.Error(m.db.Model(&model.RoleMenu{}).Where("role_id IN ?", roleIDs).
			Distinct("menu_id").Order("menu_id").Pluck("menu_id", &menuIDs).Error, 500)
		perm.MenuIDs = nonNilIDs(menuIDs)
		var buttons []model.RoleButton
		ctl.Error(m.db.Where("role_id IN ?", roleIDs).Order("menu_id, button").Find(&buttons).Error, 500)
		seen := make(map[model.RoleButton]bool)
		for _, b := range buttons {
			b.RoleID = 0
			if !seen[b] {
				seen[b] = true
				perm.Buttons[b.MenuID] = append(perm.Buttons[b.MenuID], b.Button)
			}
		}
	}
	r.OK(profileResult{User: user, Permission: perm})
}
