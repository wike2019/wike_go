package controller

import (
	"encoding/json"
	"errors"
	"fmt"
	"regexp"

	"github.com/gin-gonic/gin"
	"github.com/wike2019/wike_core/func/ctl"
	"github.com/wike2019/wike_core/kernel"
	"gorm.io/gorm"

	"github.com/wike2019/server/model"
)

var menuNamePattern = regexp.MustCompile(`^[a-zA-Z][\w-]*$`)

type MenuController struct {
	ctl.Controller
	db *gorm.DB
}

func NewMenuController(coreDb *kernel.CoreDb) *MenuController {
	if err := model.Migrate(coreDb.DB); err != nil {
		panic("failed to migrate menu tables: " + err.Error())
	}
	return &MenuController{db: coreDb.DB}
}

func (m *MenuController) Path() string {
	return "/api/v1/menus"
}

func (m *MenuController) GroupName() string {
	return "菜单管理"
}

func (m *MenuController) Build(r *kernel.Router, _ *kernel.GCore) {
	r.GET("/tree", "获取菜单树", m.tree)
	r.POST("", "新增菜单", m.create)
	r.PUT("/:id", "编辑菜单", m.update)
	r.DELETE("/:id", "删除菜单", m.remove)
	r.GET("/:id/roles", "获取菜单已分配的角色", m.roles)
	r.PUT("/:id/roles", "设置可访问菜单的角色", m.saveRoles)
}

func (m *MenuController) tree(c *gin.Context) {
	r := m.SetContext(c)
	var menus []*model.Menu
	ctl.Error(m.db.Order("sort, id").Find(&menus).Error, 500)
	r.OK(buildMenuTree(menus))
}

func (m *MenuController) create(c *gin.Context) {
	r := m.SetContext(c)
	menu, ok := bindMenu(r)
	if !ok {
		return
	}
	menu.ID = 0
	if msg := m.check(menu); msg != "" {
		r.Failed(ctl.ParamError, msg)
		return
	}
	ctl.Error(m.db.Create(menu).Error, 500)
	r.OKWithMsg("新增成功")
}

func (m *MenuController) update(c *gin.Context) {
	r := m.SetContext(c)
	id, ok := parseID(r, "菜单")
	if !ok {
		return
	}
	menu, ok := bindMenu(r)
	if !ok || !m.exists(r, id) {
		return
	}
	menu.ID = id
	if msg := m.check(menu); msg != "" {
		r.Failed(ctl.ParamError, msg)
		return
	}
	ctl.Error(m.db.Transaction(func(tx *gorm.DB) error {
		if err := tx.Save(menu).Error; err != nil {
			return err
		}
		stale := tx.Where("menu_id = ?", id)
		if names := buttonNames(menu.Buttons); len(names) > 0 {
			stale = stale.Where("button NOT IN ?", names)
		}
		if err := stale.Delete(&model.RoleButton{}).Error; err != nil {
			return err
		}
		// 父节点可能已变更，已拥有该菜单的角色需补齐新的祖先菜单
		var roleIDs []uint
		if err := tx.Model(&model.RoleMenu{}).Where("menu_id = ?", id).Pluck("role_id", &roleIDs).Error; err != nil {
			return err
		}
		idx, err := loadMenuIndex(tx)
		if err != nil {
			return err
		}
		return grantMenus(tx, roleIDs, idx.ancestors(id))
	}), 500)
	r.OKWithMsg("编辑成功")
}

func (m *MenuController) remove(c *gin.Context) {
	r := m.SetContext(c)
	id, ok := parseID(r, "菜单")
	if !ok {
		return
	}
	var children int64
	ctl.Error(m.db.Model(&model.Menu{}).Where("parent_id = ?", id).Count(&children).Error, 500)
	if children > 0 {
		r.Failed(ctl.ParamError, "请先删除子菜单")
		return
	}
	var deleted int64
	ctl.Error(m.db.Transaction(func(tx *gorm.DB) error {
		result := tx.Delete(&model.Menu{}, id)
		if result.Error != nil {
			return result.Error
		}
		deleted = result.RowsAffected
		if err := tx.Where("menu_id = ?", id).Delete(&model.RoleMenu{}).Error; err != nil {
			return err
		}
		return tx.Where("menu_id = ?", id).Delete(&model.RoleButton{}).Error
	}), 500)
	if deleted == 0 {
		r.Failed(ctl.NotFound, "菜单不存在")
		return
	}
	r.OKWithMsg("删除成功")
}

func (m *MenuController) roles(c *gin.Context) {
	r := m.SetContext(c)
	id, ok := parseID(r, "菜单")
	if !ok || !m.exists(r, id) {
		return
	}
	var roleIDs []uint
	ctl.Error(m.db.Model(&model.RoleMenu{}).Where("menu_id = ?", id).Order("role_id").Pluck("role_id", &roleIDs).Error, 500)
	r.OK(nonNilIDs(roleIDs))
}

// saveRoles 设置哪些角色可访问该菜单：新增的角色同时获得祖先菜单，移除的角色同时失去子孙菜单及其按钮
func (m *MenuController) saveRoles(c *gin.Context) {
	r := m.SetContext(c)
	id, ok := parseID(r, "菜单")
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
	want := make(map[uint]bool)
	for _, roleID := range body.RoleIDs {
		want[roleID] = true
	}
	var found int64
	ctl.Error(m.db.Model(&model.Role{}).Where("id IN ?", nonNilIDs(body.RoleIDs)).Count(&found).Error, 500)
	if int(found) != len(want) {
		r.Failed(ctl.ParamError, "部分角色不存在")
		return
	}

	var current []uint
	ctl.Error(m.db.Model(&model.RoleMenu{}).Where("menu_id = ?", id).Pluck("role_id", &current).Error, 500)
	var added, removed []uint
	for _, roleID := range current {
		if !want[roleID] {
			removed = append(removed, roleID)
		}
		delete(want, roleID)
	}
	for roleID := range want {
		added = append(added, roleID)
	}

	idx, err := loadMenuIndex(m.db)
	ctl.Error(err, 500)
	ctl.Error(m.db.Transaction(func(tx *gorm.DB) error {
		if err := grantMenus(tx, added, append(idx.ancestors(id), id)); err != nil {
			return err
		}
		return revokeMenus(tx, removed, idx.subtree(id))
	}), 500)
	r.OKWithMsg("分配成功")
}

func (m *MenuController) exists(r *ctl.Controller, id uint) bool {
	var menu model.Menu
	err := m.db.Select("id").First(&menu, id).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		r.Failed(ctl.NotFound, "菜单不存在")
		return false
	}
	ctl.Error(err, 500)
	return true
}

// check 校验字段、路由Name唯一性以及父节点合法性（menu.ID 为 0 表示新增）
func (m *MenuController) check(menu *model.Menu) string {
	switch {
	case menu.Meta.Title == "":
		return "展示名称不能为空"
	case menu.Name == "":
		return "路由Name不能为空"
	case !menuNamePattern.MatchString(menu.Name):
		return "路由Name需以英文字母开头，仅包含字母、数字、下划线和中划线"
	case menu.Path == "":
		return "路由Path不能为空"
	case menu.Component == "":
		return "文件路径不能为空"
	}

	var count int64
	ctl.Error(m.db.Model(&model.Menu{}).Where("name = ? AND id <> ?", menu.Name, menu.ID).Count(&count).Error, 500)
	if count > 0 {
		return fmt.Sprintf("路由Name「%s」已存在", menu.Name)
	}

	for pid := menu.ParentID; pid != 0; {
		if pid == menu.ID {
			return "不能把自己或自己的子菜单设为父节点"
		}
		var parent model.Menu
		err := m.db.Select("id", "parent_id").First(&parent, pid).Error
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return "父菜单不存在"
		}
		ctl.Error(err, 500)
		pid = parent.ParentID
	}
	return ""
}

func bindMenu(r *ctl.Controller) (*model.Menu, bool) {
	menu := new(model.Menu)
	if err := json.Unmarshal(r.Data, menu); err != nil {
		r.Failed(ctl.ParamError, "请求体格式错误")
		return nil, false
	}
	menu.Children = nil
	if menu.Buttons == nil {
		menu.Buttons = []model.MenuButton{}
	}
	return menu, true
}

func buttonNames(buttons []model.MenuButton) []string {
	names := make([]string, 0, len(buttons))
	for _, b := range buttons {
		names = append(names, b.Name)
	}
	return names
}

// buildMenuTree 要求 menus 已按 sort、id 排序，返回值为空时也保证是 [] 而不是 null
func buildMenuTree(menus []*model.Menu) []*model.Menu {
	byParent := make(map[uint][]*model.Menu)
	for _, menu := range menus {
		if menu.Buttons == nil {
			menu.Buttons = []model.MenuButton{}
		}
		byParent[menu.ParentID] = append(byParent[menu.ParentID], menu)
	}
	for _, menu := range menus {
		menu.Children = byParent[menu.ID]
	}
	roots := byParent[0]
	if roots == nil {
		roots = []*model.Menu{}
	}
	return roots
}
