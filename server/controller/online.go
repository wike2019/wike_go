package controller

import (
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/mssola/useragent"
	"github.com/wike2019/wike_core/func/ctl"
	"github.com/wike2019/wike_core/kernel"
	"gorm.io/gorm"

	"github.com/wike2019/server/auth"
	"github.com/wike2019/server/geoip"
	"github.com/wike2019/server/model"
)

const maxKickSessions = 100

type onlineQuery struct {
	IP       string `form:"ip"`
	Username string `form:"username"`
}

type onlineUser struct {
	SessionID    string    `json:"sessionId"`
	UserID       uint      `json:"userId"`
	Username     string    `json:"username"`
	Nickname     string    `json:"nickname"`
	DeptNames    []string  `json:"deptNames"`
	IP           string    `json:"ip"`
	Location     string    `json:"location"`
	Browser      string    `json:"browser"`
	OS           string    `json:"os"`
	LoginAt      time.Time `json:"loginAt"`
	LastAccessAt time.Time `json:"lastAccessAt"`
	Current      bool      `json:"current"` // 是否为发起查询的会话本身
}

// onlineSession 为当前用户数据范围内、且账号状态仍有效的在线会话
type onlineSession struct {
	auth.OnlineSession
	User model.User
}

type OnlineController struct {
	ctl.Controller
	db      *gorm.DB
	session *auth.Session
	locator *geoip.Locator
}

func NewOnlineController(coreDb *kernel.CoreDb, session *auth.Session, locator *geoip.Locator) *OnlineController {
	return &OnlineController{db: coreDb.DB, session: session, locator: locator}
}

func (m *OnlineController) Path() string {
	return "/api/v1/online-users"
}

func (m *OnlineController) GroupName() string {
	return "在线用户"
}

func (m *OnlineController) Build(r *kernel.Router, _ *kernel.GCore) {
	r.GET("", "分页查询在线用户", m.list)
	r.DELETE("", "强制在线用户下线", m.kick)
}

func (m *OnlineController) list(c *gin.Context) {
	r := m.SetContext(c)
	r.PageInit()
	var q onlineQuery
	if err := c.ShouldBindQuery(&q); err != nil {
		r.Failed(ctl.ParamError, "查询参数格式错误")
		return
	}
	ip := strings.TrimSpace(q.IP)
	username := strings.ToLower(strings.TrimSpace(q.Username))

	sessions := m.visibleSessions(c)
	matched := sessions[:0]
	for _, s := range sessions {
		if strings.Contains(s.IP, ip) && strings.Contains(strings.ToLower(s.User.Username), username) {
			matched = append(matched, s)
		}
	}
	r.FormatTotal(int64(len(matched)))
	start := min(r.Offset, len(matched))
	page := matched[start:min(start+r.Count, len(matched))]

	userIDs := make([]uint, len(page))
	for i, s := range page {
		userIDs[i] = s.UserID
	}
	deptNames := m.deptNames(userIDs)
	current := m.session.SessionID(bearerToken(c))
	rows := make([]onlineUser, len(page))
	for i, s := range page {
		browser, os := parseUserAgent(s.UserAgent)
		rows[i] = onlineUser{
			SessionID:    s.SessionID,
			UserID:       s.UserID,
			Username:     s.User.Username,
			Nickname:     s.User.Nickname,
			DeptNames:    append([]string{}, deptNames[s.UserID]...),
			IP:           s.IP,
			Location:     m.locator.Lookup(s.IP),
			Browser:      browser,
			OS:           os,
			LoginAt:      s.LoginAt,
			LastAccessAt: s.LastAccessAt,
			Current:      s.SessionID == current,
		}
	}
	r.OKWithList(rows)
}

func (m *OnlineController) kick(c *gin.Context) {
	r := m.SetContext(c)
	var body struct {
		SessionIDs []string `json:"sessionIds"`
	}
	if err := json.Unmarshal(r.Data, &body); err != nil {
		r.Failed(ctl.ParamError, "请求体格式错误")
		return
	}
	if len(body.SessionIDs) == 0 || len(body.SessionIDs) > maxKickSessions {
		r.Failed(ctl.ParamError, fmt.Sprintf("请选择1-%d个会话", maxKickSessions))
		return
	}
	current := m.session.SessionID(bearerToken(c))
	for _, id := range body.SessionIDs {
		if id == current {
			r.Failed(ctl.ParamError, "不能强退当前会话，请使用退出登录")
			return
		}
	}

	visible := make(map[string]onlineSession)
	for _, s := range m.visibleSessions(c) {
		visible[s.SessionID] = s
	}
	var targets []string
	for _, id := range body.SessionIDs {
		s, ok := visible[id]
		if !ok {
			continue
		}
		if s.User.IsAdmin && c.GetUint(operatorKey) != 0 {
			forbidden(c, "仅超级管理员可强退管理员会话")
			return
		}
		targets = append(targets, id)
	}

	kicked := 0
	for _, id := range targets {
		ok, err := m.session.Kick(c.Request.Context(), id)
		ctl.Error(err, 500)
		if ok {
			kicked++
		}
	}
	if kicked == 0 {
		r.Failed(ctl.NotFound, "会话不存在或已下线")
		return
	}
	r.OKWithMsg(fmt.Sprintf("已强退%d个会话", kicked))
}

// visibleSessions 过滤掉超出数据范围的会话，以及账号已删除、禁用或重置过密码的失效会话
func (m *OnlineController) visibleSessions(c *gin.Context) []onlineSession {
	sessions, err := m.session.OnlineSessions(c.Request.Context())
	ctl.Error(err, 500)
	if len(sessions) == 0 {
		return nil
	}
	ids := make([]uint, len(sessions))
	for i, s := range sessions {
		ids[i] = s.UserID
	}
	scope, err := loadDataScope(m.db, c)
	ctl.Error(err, 500)
	var users []model.User
	ctl.Error(m.db.Scopes(scope.users()).Select("id", "username", "nickname", "enabled", "is_admin", "session_version").
		Where("id IN ?", uniqueIDs(ids)).Find(&users).Error, 500)
	byID := make(map[uint]model.User, len(users))
	for _, u := range users {
		byID[u.ID] = u
	}
	visible := make([]onlineSession, 0, len(sessions))
	for _, s := range sessions {
		if u, ok := byID[s.UserID]; ok && u.Enabled && u.SessionVersion == s.Version {
			visible = append(visible, onlineSession{OnlineSession: s, User: u})
		}
	}
	return visible
}

// deptNames 返回各用户所属部门名称，按部门排序
func (m *OnlineController) deptNames(userIDs []uint) map[uint][]string {
	names := make(map[uint][]string)
	if len(userIDs) == 0 {
		return names
	}
	var rows []struct {
		UserID uint
		Name   string
	}
	ctl.Error(m.db.Model(&model.UserDept{}).Select("user_depts.user_id, depts.name").
		Joins("JOIN depts ON depts.id = user_depts.dept_id").
		Where("user_depts.user_id IN ?", uniqueIDs(userIDs)).
		Order("depts.sort, depts.id").Scan(&rows).Error, 500)
	for _, row := range rows {
		names[row.UserID] = append(names[row.UserID], row.Name)
	}
	return names
}

func bearerToken(c *gin.Context) string {
	return strings.TrimPrefix(c.GetHeader("Authorization"), "Bearer ")
}

// parseUserAgent 返回浏览器（名称加主版本号）和操作系统
func parseUserAgent(ua string) (browser, os string) {
	u := useragent.New(ua)
	name, version := u.Browser()
	if major, _, _ := strings.Cut(version, "."); name != "" && major != "" {
		browser = name + " " + major
	} else {
		browser = name
	}
	info := u.OSInfo()
	os = strings.TrimSpace(info.Name + " " + strings.ReplaceAll(info.Version, "_", "."))
	return browser, os
}
