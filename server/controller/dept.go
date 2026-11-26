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
	"gorm.io/gorm"

	"github.com/wike2019/server/model"
)

type DeptController struct {
	ctl.Controller
	db *gorm.DB
}

func NewDeptController(coreDb *kernel.CoreDb) *DeptController {
	if err := model.Migrate(coreDb.DB); err != nil {
		panic("failed to migrate dept tables: " + err.Error())
	}
	return &DeptController{db: coreDb.DB}
}

func (m *DeptController) Path() string {
	return "/api/v1/depts"
}

func (m *DeptController) GroupName() string {
	return "部门管理"
}

func (m *DeptController) Build(r *kernel.Router, _ *kernel.GCore) {
	r.GET("/tree", "获取部门树", m.tree)
	r.POST("", "新增部门", m.create)
	r.PUT("/:id", "编辑部门", m.update)
	r.DELETE("/:id", "删除部门", m.remove)
	r.GET("/:id/users", "获取部门成员", m.users)
	r.PUT("/:id/users", "保存部门成员", m.saveUsers)
}

func (m *DeptController) tree(c *gin.Context) {
	r := m.SetContext(c)
	var depts []*model.Dept
	ctl.Error(m.db.Order("sort, id").Find(&depts).Error, 500)
	r.OK(buildDeptTree(depts))
}

func (m *DeptController) create(c *gin.Context) {
	r := m.SetContext(c)
	dept, ok := m.bindDept(r, 0)
	if !ok {
		return
	}
	ctl.Error(m.db.Create(dept).Error, 500)
	r.OKWithMsg("新增成功")
}

func (m *DeptController) update(c *gin.Context) {
	r := m.SetContext(c)
	id, ok := parseID(r, "部门")
	if !ok || !m.exists(r, id) {
		return
	}
	dept, ok := m.bindDept(r, id)
	if !ok {
		return
	}
	ctl.Error(m.db.Save(dept).Error, 500)
	r.OKWithMsg("编辑成功")
}

func (m *DeptController) remove(c *gin.Context) {
	r := m.SetContext(c)
	id, ok := parseID(r, "部门")
	if !ok || !m.exists(r, id) {
		return
	}
	var children int64
	ctl.Error(m.db.Model(&model.Dept{}).Where("parent_id = ?", id).Count(&children).Error, 500)
	if children > 0 {
		r.Failed(ctl.ParamError, "请先删除子部门")
		return
	}
	ctl.Error(m.db.Transaction(func(tx *gorm.DB) error {
		if err := tx.Delete(&model.Dept{}, id).Error; err != nil {
			return err
		}
		if err := tx.Where("dept_id = ?", id).Delete(&model.RoleDept{}).Error; err != nil {
			return err
		}
		return tx.Where("dept_id = ?", id).Delete(&model.UserDept{}).Error
	}), 500)
	r.OKWithMsg("删除成功")
}

func (m *DeptController) users(c *gin.Context) {
	r := m.SetContext(c)
	id, ok := parseID(r, "部门")
	if !ok || !m.exists(r, id) {
		return
	}
	var userIDs []uint
	ctl.Error(m.db.Model(&model.UserDept{}).Where("dept_id = ?", id).Order("user_id").Pluck("user_id", &userIDs).Error, 500)
	r.OK(nonNilIDs(userIDs))
}

// saveUsers 整体覆盖部门成员
func (m *DeptController) saveUsers(c *gin.Context) {
	r := m.SetContext(c)
	id, ok := parseID(r, "部门")
	if !ok || !m.exists(r, id) {
		return
	}
	var body struct {
		UserIDs []uint `json:"userIds"`
	}
	if err := json.Unmarshal(r.Data, &body); err != nil {
		r.Failed(ctl.ParamError, "请求体格式错误")
		return
	}
	userIDs := uniqueIDs(body.UserIDs)
	found, err := allExist(m.db, &model.User{}, userIDs)
	ctl.Error(err, 500)
	if !found {
		r.Failed(ctl.ParamError, "部分用户不存在")
		return
	}
	rows := make([]model.UserDept, 0, len(userIDs))
	for _, userID := range userIDs {
		rows = append(rows, model.UserDept{UserID: userID, DeptID: id})
	}
	ctl.Error(m.db.Transaction(func(tx *gorm.DB) error {
		if err := tx.Where("dept_id = ?", id).Delete(&model.UserDept{}).Error; err != nil {
			return err
		}
		if len(rows) == 0 {
			return nil
		}
		return tx.Create(&rows).Error
	}), 500)
	r.OKWithMsg("成员已保存")
}

func (m *DeptController) exists(r *ctl.Controller, id uint) bool {
	var dept model.Dept
	err := m.db.Select("id").First(&dept, id).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		r.Failed(ctl.NotFound, "部门不存在")
		return false
	}
	ctl.Error(err, 500)
	return true
}

// bindDept 解析并校验部门（id 为 0 表示新增），同一上级下名称不可重复，上级不能是自己或自己的子部门
func (m *DeptController) bindDept(r *ctl.Controller, id uint) (*model.Dept, bool) {
	dept := new(model.Dept)
	if err := json.Unmarshal(r.Data, dept); err != nil {
		r.Failed(ctl.ParamError, "请求体格式错误")
		return nil, false
	}
	dept.ID = id
	dept.Children = nil
	dept.Name = strings.TrimSpace(dept.Name)
	switch {
	case dept.Name == "":
		r.Failed(ctl.ParamError, "部门名称不能为空")
		return nil, false
	case utf8.RuneCountInString(dept.Name) > 32:
		r.Failed(ctl.ParamError, "部门名称不能超过32个字符")
		return nil, false
	}

	if dept.LeaderID != 0 {
		found, err := allExist(m.db, &model.User{}, []uint{dept.LeaderID})
		ctl.Error(err, 500)
		if !found {
			r.Failed(ctl.ParamError, "部门负责人不存在")
			return nil, false
		}
	}

	for pid := dept.ParentID; pid != 0; {
		if pid == id {
			r.Failed(ctl.ParamError, "不能把自己或自己的子部门设为上级部门")
			return nil, false
		}
		var parent model.Dept
		err := m.db.Select("id", "parent_id").First(&parent, pid).Error
		if errors.Is(err, gorm.ErrRecordNotFound) {
			r.Failed(ctl.ParamError, "上级部门不存在")
			return nil, false
		}
		ctl.Error(err, 500)
		pid = parent.ParentID
	}

	var count int64
	ctl.Error(m.db.Model(&model.Dept{}).
		Where("parent_id = ? AND name = ? AND id <> ?", dept.ParentID, dept.Name, id).
		Count(&count).Error, 500)
	if count > 0 {
		r.Failed(ctl.ParamError, fmt.Sprintf("同级部门「%s」已存在", dept.Name))
		return nil, false
	}
	return dept, true
}

// buildDeptTree 要求 depts 已按 sort、id 排序，返回值为空时也保证是 [] 而不是 null
func buildDeptTree(depts []*model.Dept) []*model.Dept {
	byParent := make(map[uint][]*model.Dept)
	for _, dept := range depts {
		byParent[dept.ParentID] = append(byParent[dept.ParentID], dept)
	}
	for _, dept := range depts {
		dept.Children = byParent[dept.ID]
	}
	roots := byParent[0]
	if roots == nil {
		roots = []*model.Dept{}
	}
	return roots
}
