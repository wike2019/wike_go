package controller

import (
	"net/http"

	"github.com/gin-gonic/gin"
	"github.com/spf13/viper"
)

// demoRejectMessage 为 demo 模式下拒绝修改时返回给前端的提示
const demoRejectMessage = "demo不允许修改"

// demoAdminPassword 为 demo 模式下超级管理员 admin 的固定演示密码，仅在没有设置 WIKE_ADMIN_PASSWORD 时使用；
// 它不满足正式环境的初始化密码策略，所以只在 demo 模式下生效，演示站点之外不要使用
const demoAdminPassword = "admin888"

// demoMode 读取配置项 demo；开启后除退出登录外，所有非只读请求都会被拒绝
func demoMode() bool {
	return viper.GetBool("demo")
}

// rejectDemoWrite 在 demo 模式下拒绝修改类请求，已拒绝时返回 true。
// GET、HEAD、OPTIONS 和退出登录放行，其余方法一律拒绝，包括超级管理员
func rejectDemoWrite(c *gin.Context) bool {
	if !demoMode() {
		return false
	}
	switch c.Request.Method {
	case http.MethodGet, http.MethodHead, http.MethodOptions:
		return false
	}
	if c.Request.Method == http.MethodPost && c.FullPath() == "/api/v1/auth/logout" {
		return false
	}
	forbidden(c, demoRejectMessage)
	return true
}
