package controller

import (
	"encoding/json"
	"errors"

	"github.com/gin-gonic/gin"
	"github.com/wike2019/wike_core/func/ctl"
	"github.com/wike2019/wike_core/kernel"
	coreModel "github.com/wike2019/wike_core/model"
	"gorm.io/gorm"

	"github.com/wike2019/server/model"
)

// apiOrderColumns 为允许排序的字段白名单，键为前端传入的 orderKey
var apiOrderColumns = map[string]string{
	"id":     "id",
	"path":   "path",
	"group":  "api_group",
	"method": "method",
}

type apiQuery struct {
	Path        string `form:"path"`
	Description string `form:"description"`
	Group       string `form:"group"`
	Method      string `form:"method"`
	OrderKey    string `form:"orderKey"`
	Desc        bool   `form:"desc"`
}

// ApiController 管理由内核自动同步的 API，路径、方法、分组和简介以代码为准，这里只负责查询和授权
type ApiController struct {
	ctl.Controller
	db *gorm.DB
}

func NewApiController(coreDb *kernel.CoreDb, g *kernel.GCore) *ApiController {
	if err := model.Migrate(coreDb.DB); err != nil {
		panic("failed to migrate api tables: " + err.Error())
	}
	g.OnApiRemoved(func(tx *gorm.DB, ids []uint) error {
		return tx.Where("api_id IN ?", ids).Delete(&model.RoleApi{}).Error
	})
	return &ApiController{db: coreDb.DB}
}

func (m *ApiController) Path() string {
	return "/api/v1/apis"
}

func (m *ApiController) GroupName() string {
	return "API管理"
}

func (m *ApiController) Build(r *kernel.Router, _ *kernel.GCore) {
	r.GET("", "分页查询API列表", m.list)
	r.GET("/all", "获取全部API", m.all)
	r.GET("/groups", "获取API分组列表", m.groups)
	r.GET("/:id/roles", "获取API已分配的角色", m.roles)
	r.PUT("/:id/roles", "设置可访问API的角色", m.saveRoles)
}

func (m *ApiController) list(c *gin.Context) {
	r := m.SetContext(c)
	r.PageInit()
	var q apiQuery
	if err := c.ShouldBindQuery(&q); err != nil {
		r.Failed(ctl.ParamError, "查询参数格式错误")
		return
	}

	query := m.db.Model(&coreModel.Api{})
	if q.Path != "" {
		query = query.Where("path LIKE ?", "%"+q.Path+"%")
	}
	if q.Description != "" {
		query = query.Where("description LIKE ?", "%"+q.Description+"%")
	}
	if q.Group != "" {
		query = query.Where("api_group = ?", q.Group)
	}
	if q.Method != "" {
		query = query.Where("method = ?", q.Method)
	}
	query = query.Session(&gorm.Session{})

	var total int64
	ctl.Error(query.Count(&total).Error, 500)
	r.FormatTotal(total)

	order, ok := apiOrderColumns[q.OrderKey]
	if !ok {
		order = "id"
	}
	if q.Desc {
		order += " DESC"
	}
	apis := []coreModel.Api{}
	ctl.Error(query.Order(order).Order("id").Offset(r.Offset).Limit(r.Count).Find(&apis).Error, 500)
	r.OKWithList(apis)
}

func (m *ApiController) all(c *gin.Context) {
	r := m.SetContext(c)
	apis := []coreModel.Api{}
	ctl.Error(m.db.Order("api_group, path, method").Find(&apis).Error, 500)
	r.OK(apis)
}

func (m *ApiController) groups(c *gin.Context) {
	r := m.SetContext(c)
	groups := []string{}
	ctl.Error(m.db.Model(&coreModel.Api{}).Distinct("api_group").Order("api_group").Pluck("api_group", &groups).Error, 500)
	r.OK(groups)
}

func (m *ApiController) roles(c *gin.Context) {
	r := m.SetContext(c)
	id, ok := parseID(r, "API")
	if !ok || !m.exists(r, id) {
		return
	}
	var roleIDs []uint
	ctl.Error(m.db.Model(&model.RoleApi{}).Where("api_id = ?", id).Order("role_id").Pluck("role_id", &roleIDs).Error, 500)
	r.OK(nonNilIDs(roleIDs))
}

// saveRoles 整体覆盖可访问该 API 的角色
func (m *ApiController) saveRoles(c *gin.Context) {
	r := m.SetContext(c)
	id, ok := parseID(r, "API")
	if !ok || !m.exists(r, id) {
		return
	}
	var body struct {
		RoleIDs []uint `json:"roleIds"`
	}
	if err := json.Unmarshal(r.Data, &body); err != nil {
		r.Failed(ctl.ParamError, "请求体格式错误")
		return
	}
	roleIDs := uniqueIDs(body.RoleIDs)
	found, err := allExist(m.db, &model.Role{}, roleIDs)
	ctl.Error(err, 500)
	if !found {
		r.Failed(ctl.ParamError, "部分角色不存在")
		return
	}
	rows := make([]model.RoleApi, 0, len(roleIDs))
	for _, roleID := range roleIDs {
		rows = append(rows, model.RoleApi{RoleID: roleID, ApiID: id})
	}
	ctl.Error(m.db.Transaction(func(tx *gorm.DB) error {
		if err := tx.Where("api_id = ?", id).Delete(&model.RoleApi{}).Error; err != nil {
			return err
		}
		if len(rows) == 0 {
			return nil
		}
		return tx.Create(&rows).Error
	}), 500)
	r.OKWithMsg("分配成功")
}

func (m *ApiController) exists(r *ctl.Controller, id uint) bool {
	var api coreModel.Api
	err := m.db.Select("id").First(&api, id).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		r.Failed(ctl.NotFound, "API不存在")
		return false
	}
	ctl.Error(err, 500)
	return true
}
