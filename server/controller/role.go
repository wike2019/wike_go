package controller

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"unicode/utf8"

	"github.com/gin-gonic/gin"
	"github.com/wike2019/wike_core/func/ctl"
	"github.com/wike2019/wike_core/kernel"
	coreModel "github.com/wike2019/wike_core/model"
	"gorm.io/gorm"

	"github.com/wike2019/server/model"
)

type RoleController struct {
	ctl.Controller
	db *gorm.DB
}

func NewRoleController(coreDb *kernel.CoreDb) *RoleController {
	if err := model.Migrate(coreDb.DB); err != nil {
		panic("failed to migrate role tables: " + err.Error())
	}
	return &RoleController{db: coreDb.DB}
}

func (m *RoleController) Path() string {
	return "/api/v1/roles"
}

func (m *RoleController) GroupName() string {
	return "角色管理"
}

func (m *RoleController) Build(r *kernel.Router, _ *kernel.GCore) {
	r.GET("", "获取角色列表", m.list)
	r.POST("", "新增角色", m.create)
	r.PUT("/:id", "编辑角色", m.update)
	r.DELETE("/:id", "删除角色", m.remove)
	r.GET("/:id/permissions", "获取角色的菜单和按钮权限", m.permissions)
	r.PUT("/:id/permissions", "保存角色的菜单和按钮权限", m.savePermissions)
	r.GET("/:id/apis", "获取角色的API权限", m.apis)
	r.PUT("/:id/apis", "保存角色的API权限", m.saveApis)
	r.GET("/:id/data-scope", "获取角色的数据权限", m.dataScope)
	r.PUT("/:id/data-scope", "保存角色的数据权限", m.saveDataScope)
}

func (m *RoleController) list(c *gin.Context) {
	r := m.SetContext(c)
	roles := []model.Role{}
	ctl.Error(m.db.Order("id").Find(&roles).Error, 500)
	r.OK(roles)
}

func (m *RoleController) create(c *gin.Context) {
	r := m.SetContext(c)
	role, ok := m.bindRole(r, 0)
	if !ok {
		return
	}
	role.DataScope = model.DataScopeSelf
	ctl.Error(m.db.Create(role).Error, 500)
	r.OKWithMsg("新增成功")
}

func (m *RoleController) update(c *gin.Context) {
	r := m.SetContext(c)
	id, ok := parseID(r, "角色")
	if !ok || !m.exists(r, id) {
		return
	}
	role, ok := m.bindRole(r, id)
	if !ok {
		return
	}
	ctl.Error(m.db.Model(role).Select("name", "remark").Updates(role).Error, 500)
	r.OKWithMsg("编辑成功")
}

func (m *RoleController) remove(c *gin.Context) {
	r := m.SetContext(c)
	id, ok := parseID(r, "角色")
	if !ok || !m.exists(r, id) {
		return
	}
	ctl.Error(m.db.Transaction(func(tx *gorm.DB) error {
		if err := tx.Delete(&model.Role{}, id).Error; err != nil {
			return err
		}
		if err := tx.Where("role_id = ?", id).Delete(&model.RoleMenu{}).Error; err != nil {
			return err
		}
		if err := tx.Where("role_id = ?", id).Delete(&model.RoleApi{}).Error; err != nil {
			return err
		}
		if err := tx.Where("role_id = ?", id).Delete(&model.UserRole{}).Error; err != nil {
			return err
		}
		if err := tx.Where("role_id = ?", id).Delete(&model.RoleDept{}).Error; err != nil {
			return err
		}
		return tx.Where("role_id = ?", id).Delete(&model.RoleButton{}).Error
	}), 500)
	r.OKWithMsg("删除成功")
}

func (m *RoleController) dataScope(c *gin.Context) {
	r := m.SetContext(c)
	id, ok := parseID(r, "角色")
	if !ok || !m.exists(r, id) {
		return
	}
	var role model.Role
	ctl.Error(m.db.Select("id", "data_scope").First(&role, id).Error, 500)
	var deptIDs []uint
	ctl.Error(m.db.Model(&model.RoleDept{}).Where("role_id = ?", id).Order("dept_id").Pluck("dept_id", &deptIDs).Error, 500)
	r.OK(model.RoleDataScope{DataScope: role.DataScope, DeptIDs: nonNilIDs(deptIDs)})
}

// saveDataScope 整体覆盖角色的数据权限，非自定义部门时清空已选部门
func (m *RoleController) saveDataScope(c *gin.Context) {
	r := m.SetContext(c)
	id, ok := parseID(r, "角色")
	if !ok || !m.exists(r, id) {
		return
	}
	var body model.RoleDataScope
	if err := json.Unmarshal(r.Data, &body); err != nil {
		r.Failed(ctl.ParamError, "请求体格式错误")
		return
	}
	if !body.DataScope.Valid() {
		r.Failed(ctl.ParamError, "数据权限范围无效")
		return
	}
	var deptIDs []uint
	if body.DataScope == model.DataScopeCustom {
		deptIDs = uniqueIDs(body.DeptIDs)
		if len(deptIDs) == 0 {
			r.Failed(ctl.ParamError, "自定义部门时请至少选择一个部门")
			return
		}
		found, err := allExist(m.db, &model.Dept{}, deptIDs)
		ctl.Error(err, 500)
		if !found {
			r.Failed(ctl.ParamError, "部分部门不存在")
			return
		}
	}
	rows := make([]model.RoleDept, 0, len(deptIDs))
	for _, deptID := range deptIDs {
		rows = append(rows, model.RoleDept{RoleID: id, DeptID: deptID})
	}
	ctl.Error(m.db.Transaction(func(tx *gorm.DB) error {
		if err := tx.Model(&model.Role{ID: id}).Update("data_scope", body.DataScope).Error; err != nil {
			return err
		}
		if err := tx.Where("role_id = ?", id).Delete(&model.RoleDept{}).Error; err != nil {
			return err
		}
		if len(rows) == 0 {
			return nil
		}
		return tx.Create(&rows).Error
	}), 500)
	r.OKWithMsg("数据权限已保存")
}

func (m *RoleController) apis(c *gin.Context) {
	r := m.SetContext(c)
	id, ok := parseID(r, "角色")
	if !ok || !m.exists(r, id) {
		return
	}
	var apiIDs []uint
	ctl.Error(m.db.Model(&model.RoleApi{}).Where("role_id = ?", id).Order("api_id").Pluck("api_id", &apiIDs).Error, 500)
	r.OK(nonNilIDs(apiIDs))
}

// saveApis 整体覆盖角色可访问的 API
func (m *RoleController) saveApis(c *gin.Context) {
	r := m.SetContext(c)
	id, ok := parseID(r, "角色")
	if !ok || !m.exists(r, id) {
		return
	}
	var body struct {
		ApiIDs []uint `json:"apiIds"`
	}
	if err := json.Unmarshal(r.Data, &body); err != nil {
		r.Failed(ctl.ParamError, "请求体格式错误")
		return
	}
	apiIDs := uniqueIDs(body.ApiIDs)
	found, err := allExist(m.db, &coreModel.Api{}, apiIDs)
	ctl.Error(err, 500)
	if !found {
		r.Failed(ctl.ParamError, "部分API不存在")
		return
	}
	rows := make([]model.RoleApi, 0, len(apiIDs))
	for _, apiID := range apiIDs {
		rows = append(rows, model.RoleApi{RoleID: id, ApiID: apiID})
	}
	ctl.Error(m.db.Transaction(func(tx *gorm.DB) error {
		if err := tx.Where("role_id = ?", id).Delete(&model.RoleApi{}).Error; err != nil {
			return err
		}
		if len(rows) == 0 {
			return nil
		}
		return tx.Create(&rows).Error
	}), 500)
	r.OKWithMsg("API权限已保存")
}

func (m *RoleController) permissions(c *gin.Context) {
	r := m.SetContext(c)
	id, ok := parseID(r, "角色")
	if !ok || !m.exists(r, id) {
		return
	}
	var menuIDs []uint
	ctl.Error(m.db.Model(&model.RoleMenu{}).Where("role_id = ?", id).Order("menu_id").Pluck("menu_id", &menuIDs).Error, 500)
	var buttons []model.RoleButton
	ctl.Error(m.db.Where("role_id = ?", id).Order("menu_id, button").Find(&buttons).Error, 500)

	perm := model.RolePermission{MenuIDs: nonNilIDs(menuIDs), Buttons: map[uint][]string{}}
	for _, b := range buttons {
		perm.Buttons[b.MenuID] = append(perm.Buttons[b.MenuID], b.Button)
	}
	r.OK(perm)
}

// savePermissions 整体覆盖角色权限，勾选的菜单会自动补齐祖先菜单
func (m *RoleController) savePermissions(c *gin.Context) {
	r := m.SetContext(c)
	id, ok := parseID(r, "角色")
	if !ok || !m.exists(r, id) {
		return
	}
	var perm struct {
		model.RolePermission
		// Omitted for legacy menu-only requests; [] explicitly clears API grants.
		ApiIDs *[]uint `json:"apiIds"`
	}
	if err := json.Unmarshal(r.Data, &perm); err != nil {
		r.Failed(ctl.ParamError, "请求体格式错误")
		return
	}
	var apiRows []model.RoleApi
	if perm.ApiIDs != nil {
		ids := uniqueIDs(*perm.ApiIDs)
		found, err := allExist(m.db, &coreModel.Api{}, ids)
		ctl.Error(err, 500)
		if !found {
			r.Failed(ctl.ParamError, "部分API不存在")
			return
		}
		for _, apiID := range ids {
			apiRows = append(apiRows, model.RoleApi{RoleID: id, ApiID: apiID})
		}
	}
	idx, err := loadMenuIndex(m.db)
	ctl.Error(err, 500)

	granted := make(map[uint]bool)
	for _, menuID := range perm.MenuIDs {
		if idx[menuID] == nil {
			r.Failed(ctl.ParamError, fmt.Sprintf("菜单ID %d 不存在", menuID))
			return
		}
		granted[menuID] = true
		for _, pid := range idx.ancestors(menuID) {
			granted[pid] = true
		}
	}

	var buttons []model.RoleButton
	for menuID, names := range perm.Buttons {
		if len(names) == 0 {
			continue
		}
		menu := idx[menuID]
		if menu == nil {
			r.Failed(ctl.ParamError, fmt.Sprintf("菜单ID %d 不存在", menuID))
			return
		}
		if !granted[menuID] {
			r.Failed(ctl.ParamError, fmt.Sprintf("请先勾选菜单「%s」再分配它的按钮", menu.Meta.Title))
			return
		}
		seen := make(map[string]bool)
		for _, name := range names {
			if !idx.hasButton(menuID, name) {
				r.Failed(ctl.ParamError, fmt.Sprintf("菜单「%s」没有按钮「%s」", menu.Meta.Title, name))
				return
			}
			if !seen[name] {
				seen[name] = true
				buttons = append(buttons, model.RoleButton{RoleID: id, MenuID: menuID, Button: name})
			}
		}
	}

	menuIDs := make([]uint, 0, len(granted))
	for menuID := range granted {
		menuIDs = append(menuIDs, menuID)
	}
	ctl.Error(m.db.Transaction(func(tx *gorm.DB) error {
		if err := tx.Where("role_id = ?", id).Delete(&model.RoleMenu{}).Error; err != nil {
			return err
		}
		if err := tx.Where("role_id = ?", id).Delete(&model.RoleButton{}).Error; err != nil {
			return err
		}
		if err := grantMenus(tx, []uint{id}, menuIDs); err != nil {
			return err
		}
		if perm.ApiIDs != nil {
			if err := tx.Where("role_id = ?", id).Delete(&model.RoleApi{}).Error; err != nil {
				return err
			}
			if len(apiRows) > 0 {
				if err := tx.Create(&apiRows).Error; err != nil {
					return err
				}
			}
		}
		if len(buttons) == 0 {
			return nil
		}
		return tx.Create(&buttons).Error
	}), 500)
	r.OKWithMsg("权限已保存")
}

func (m *RoleController) exists(r *ctl.Controller, id uint) bool {
	var role model.Role
	err := m.db.Select("id").First(&role, id).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		r.Failed(ctl.NotFound, "角色不存在")
		return false
	}
	ctl.Error(err, 500)
	return true
}

func (m *RoleController) bindRole(r *ctl.Controller, id uint) (*model.Role, bool) {
	role := new(model.Role)
	if err := json.Unmarshal(r.Data, role); err != nil {
		r.Failed(ctl.ParamError, "请求体格式错误")
		return nil, false
	}
	role.ID = id
	role.Name = strings.TrimSpace(role.Name)
	switch {
	case role.Name == "":
		r.Failed(ctl.ParamError, "角色名称不能为空")
		return nil, false
	case utf8.RuneCountInString(role.Name) > 32:
		r.Failed(ctl.ParamError, "角色名称不能超过32个字符")
		return nil, false
	}
	var count int64
	ctl.Error(m.db.Model(&model.Role{}).Where("name = ? AND id <> ?", role.Name, id).Count(&count).Error, 500)
	if count > 0 {
		r.Failed(ctl.ParamError, fmt.Sprintf("角色「%s」已存在", role.Name))
		return nil, false
	}
	return role, true
}
