package controller

import (
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"
	"github.com/wike2019/server/model"
	"github.com/wike2019/wike_core/func/ctl"
	coreModel "github.com/wike2019/wike_core/model"
)

// Session bootstrap endpoints are available to every authenticated account.
// Everything else is denied unless an explicit method + route-template grant exists.
func (m *AuthController) authorize(c *gin.Context, userID uint) bool {
	method, path := c.Request.Method, c.FullPath()
	if (method == http.MethodGet && (path == "/api/v1/auth/profile" || path == "/api/v1/menus/tree")) ||
		(method == http.MethodPost && path == "/api/v1/auth/logout") {
		return true
	}
	if method != http.MethodGet && method != http.MethodHead {
		for _, prefix := range []string{"/api/v1/roles", "/api/v1/menus", "/api/v1/apis", "/api/v1/settings", "/api/v1/depts"} {
			if path == prefix || strings.HasPrefix(path, prefix+"/") {
				return forbidden(c, "仅超级管理员可维护授权、组织和系统配置")
			}
		}
		if path == "/api/v1/users/:id/roles" || path == "/api/v1/users/:id/depts" {
			return forbidden(c, "仅超级管理员可分配角色和部门")
		}
		if (method == http.MethodPost && path == "/api/v1/cron-jobs") || path == "/api/v1/cron-jobs/:id/script" ||
			(method == http.MethodDelete && path == "/api/v1/cron-jobs/:id") {
			return forbidden(c, "脚本和Webhook任务可在服务器上执行任意命令或请求内网地址，仅超级管理员可维护")
		}
		if path == "/api/v1/monitor/alert-rules" || strings.HasPrefix(path, "/api/v1/monitor/alert-rules/") {
			return forbidden(c, "告警规则决定通知的收件人，仅超级管理员可维护")
		}
	}
	var count int64
	ctl.Error(m.db.Model(&coreModel.Api{}).
		Where("method = ? AND path = ?", method, path).
		Where("id IN (?)", m.db.Model(&model.RoleApi{}).Select("api_id").
			Where("role_id IN (?)", m.db.Model(&model.UserRole{}).Select("role_id").Where("user_id = ?", userID))).
		Count(&count).Error, 500)
	if count == 0 {
		return forbidden(c, "无权访问该接口")
	}
	return true
}

func forbidden(c *gin.Context, message string) bool {
	c.Set("error_code", http.StatusForbidden)
	c.Set("error_msg", message)
	c.AbortWithStatusJSON(http.StatusForbidden, gin.H{"code": http.StatusForbidden, "msg": message, "trace_id": c.GetString("trace_id")})
	return false
}
