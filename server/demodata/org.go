package demodata

import (
	"fmt"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"github.com/wike2019/server/model"
)

type deptSpec struct {
	name, parent string
	sort         int
}

// 父部门必须排在子部门之前
var deptSpecs = []deptSpec{
	{"集团总部", "", 1},
	{"技术中心", "集团总部", 1},
	{"后端开发组", "技术中心", 1},
	{"前端开发组", "技术中心", 2},
	{"市场部", "集团总部", 2},
	{"财务部", "集团总部", 3},
	{"人事行政部", "集团总部", 4},
}

type roleSpec struct {
	name, remark string
	scope        model.DataScope
}

var roleSpecs = []roleSpec{
	{"部门经理", "可查看本部门及下级部门的数据", model.DataScopeDeptAndChild},
	{"普通员工", "只能查看本人的数据", model.DataScopeSelf},
	{"财务专员", "可查看本部门的数据", model.DataScopeDept},
	{"审计员", "可查看全部数据", model.DataScopeAll},
}

type userSpec struct {
	username, nickname, role, dept string
	enabled                        bool
}

var userSpecs = []userSpec{
	{"zhangwei", "张伟", "部门经理", "技术中心", true},
	{"lina", "李娜", "普通员工", "后端开发组", true},
	{"wangfang", "王芳", "财务专员", "财务部", true},
	{"liuyang", "刘洋", "普通员工", "前端开发组", true},
	{"chenjing", "陈静", "部门经理", "市场部", true},
	{"yangmin", "杨敏", "普通员工", "市场部", true},
	{"zhaolei", "赵磊", "普通员工", "后端开发组", true},
	{"huangxin", "黄鑫", "审计员", "集团总部", true},
	{"zhoujie", "周杰", "普通员工", "前端开发组", true},
	{"wuhao", "吴昊", "财务专员", "财务部", true},
	{"xuting", "徐婷", "部门经理", "人事行政部", true},
	{"sunqiang", "孙强", "普通员工", "技术中心", false},
}

// seedOrg 写入部门、角色和用户，返回本次涉及的演示用户（新建或已存在）
func seedOrg(tx *gorm.DB, hash string) ([]model.User, error) {
	deptIDs, err := seedDepts(tx)
	if err != nil {
		return nil, err
	}
	roleIDs, err := seedRoles(tx)
	if err != nil {
		return nil, err
	}
	users := make([]model.User, 0, len(userSpecs))
	for i, s := range userSpecs {
		u, created, err := ensureUser(tx, model.User{
			Username: s.username,
			Password: hash,
			Nickname: s.nickname,
			Phone:    fmt.Sprintf("1380001%04d", i+1),
			Email:    s.username + "@example.com",
			Enabled:  s.enabled,
		})
		if err != nil {
			return nil, err
		}
		users = append(users, u)
		if !created {
			continue // 已存在的账号不改动其角色和部门
		}
		if err := tx.Clauses(clause.OnConflict{DoNothing: true}).
			Create(&model.UserRole{UserID: u.ID, RoleID: roleIDs[s.role]}).Error; err != nil {
			return nil, err
		}
		if err := tx.Clauses(clause.OnConflict{DoNothing: true}).
			Create(&model.UserDept{UserID: u.ID, DeptID: deptIDs[s.dept]}).Error; err != nil {
			return nil, err
		}
	}
	return users, nil
}

func seedDepts(tx *gorm.DB) (map[string]uint, error) {
	ids := make(map[string]uint, len(deptSpecs))
	for _, s := range deptSpecs {
		d := model.Dept{ParentID: ids[s.parent], Name: s.name, Sort: s.sort}
		if err := tx.Create(&d).Error; err != nil {
			return nil, err
		}
		ids[s.name] = d.ID
	}
	return ids, nil
}

func seedRoles(tx *gorm.DB) (map[string]uint, error) {
	ids := make(map[string]uint, len(roleSpecs))
	for _, s := range roleSpecs {
		var existing model.Role
		if err := tx.Where("name = ?", s.name).Limit(1).Find(&existing).Error; err != nil {
			return nil, err
		}
		if existing.ID != 0 {
			ids[s.name] = existing.ID
			continue
		}
		r := model.Role{Name: s.name, Remark: s.remark, DataScope: s.scope}
		if err := tx.Create(&r).Error; err != nil {
			return nil, err
		}
		ids[s.name] = r.ID
	}
	return ids, nil
}

// ensureUser 用户名已存在时返回现有记录（created 为 false），否则创建
func ensureUser(tx *gorm.DB, u model.User) (model.User, bool, error) {
	var existing model.User
	if err := tx.Where("username = ?", u.Username).Limit(1).Find(&existing).Error; err != nil {
		return u, false, err
	}
	if existing.ID != 0 {
		return existing, false, nil
	}
	if err := tx.Create(&u).Error; err != nil {
		return u, false, err
	}
	return u, true, nil
}
