package kernel

import (
	"net/http"
	"path"
	"strings"

	"github.com/gin-gonic/gin"
)

// ApiRoute 是一条通过 Router 注册的路由，Path 为包含控制器前缀的完整路径
type ApiRoute struct {
	Method      string
	Path        string
	Group       string
	Description string
}

// Router 包装 gin.RouterGroup，注册路由时必须附带 API 简介，
// 通过它注册的路由会在启动时同步到 API 表，直接操作 gin 注册的路由不会被记录
type Router struct {
	group  *gin.RouterGroup
	name   string
	routes *[]ApiRoute
}

// BuildController 在 r 下挂载控制器并返回它注册的全部路由
func BuildController(r gin.IRouter, c Controller, g *GCore) []ApiRoute {
	router := &Router{group: r.Group(c.Path()), name: c.GroupName(), routes: new([]ApiRoute)}
	c.Build(router, g)
	return *router.routes
}

func (r *Router) Handle(method, relativePath, description string, handlers ...gin.HandlerFunc) *Router {
	r.group.Handle(method, relativePath, handlers...)
	*r.routes = append(*r.routes, ApiRoute{
		Method:      method,
		Path:        joinPaths(r.group.BasePath(), relativePath),
		Group:       r.name,
		Description: description,
	})
	return r
}

func (r *Router) GET(relativePath, description string, handlers ...gin.HandlerFunc) *Router {
	return r.Handle(http.MethodGet, relativePath, description, handlers...)
}

func (r *Router) POST(relativePath, description string, handlers ...gin.HandlerFunc) *Router {
	return r.Handle(http.MethodPost, relativePath, description, handlers...)
}

func (r *Router) PUT(relativePath, description string, handlers ...gin.HandlerFunc) *Router {
	return r.Handle(http.MethodPut, relativePath, description, handlers...)
}

func (r *Router) PATCH(relativePath, description string, handlers ...gin.HandlerFunc) *Router {
	return r.Handle(http.MethodPatch, relativePath, description, handlers...)
}

func (r *Router) DELETE(relativePath, description string, handlers ...gin.HandlerFunc) *Router {
	return r.Handle(http.MethodDelete, relativePath, description, handlers...)
}

// Group 创建子路由组，子组中的路由仍归属于当前控制器的分组
func (r *Router) Group(relativePath string, handlers ...gin.HandlerFunc) *Router {
	return &Router{group: r.group.Group(relativePath, handlers...), name: r.name, routes: r.routes}
}

func (r *Router) Use(middleware ...gin.HandlerFunc) *Router {
	r.group.Use(middleware...)
	return r
}

// joinPaths 与 gin 内部拼接路径的规则保持一致，保证记录的路径与实际匹配的路径相同
func joinPaths(absolutePath, relativePath string) string {
	if relativePath == "" {
		return absolutePath
	}
	finalPath := path.Join(absolutePath, relativePath)
	if strings.HasSuffix(relativePath, "/") && !strings.HasSuffix(finalPath, "/") {
		return finalPath + "/"
	}
	return finalPath
}
