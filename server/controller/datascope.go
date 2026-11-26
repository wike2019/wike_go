package controller

import (
	"github.com/gin-gonic/gin"
	"gorm.io/gorm"

	"github.com/wike2019/server/model"
)

// operatorKey 为受数据权限约束的当前用户ID在 gin.Context 中的键，由鉴权中间件写入；未写入时不做数据过滤
const operatorKey = "operator_id"

// dataScope 为当前用户可见的数据范围：All 为 true 时不过滤，否则可见 DeptIDs 内的数据以及本人的数据
type dataScope struct {
	All     bool
	UserID  uint
	DeptIDs []uint
}

// loadDataScope 合并当前用户所有角色的数据权限，任一角色为全部数据即不过滤
func loadDataScope(db *gorm.DB, c *gin.Context) (*dataScope, error) {
	userID := c.GetUint(operatorKey)
	if userID == 0 {
		return &dataScope{All: true}, nil
	}
	var roles []model.Role
	err := db.Where("id IN (?)", db.Model(&model.UserRole{}).Select("role_id").Where("user_id = ?", userID)).
		Find(&roles).Error
	if err != nil {
		return nil, err
	}

	var ownDept, withChildren bool
	var customRoleIDs []uint
	for _, role := range roles {
		switch role.DataScope {
		case model.DataScopeAll:
			return &dataScope{All: true}, nil
		case model.DataScopeDept:
			ownDept = true
		case model.DataScopeDeptAndChild:
			ownDept, withChildren = true, true
		case model.DataScopeCustom:
			customRoleIDs = append(customRoleIDs, role.ID)
		}
	}

	var deptIDs []uint
	if ownDept {
		var own []uint
		if err := db.Model(&model.UserDept{}).Where("user_id = ?", userID).Pluck("dept_id", &own).Error; err != nil {
			return nil, err
		}
		if withChildren {
			if own, err = deptSubtree(db, own); err != nil {
				return nil, err
			}
		}
		deptIDs = append(deptIDs, own...)
	}
	if len(customRoleIDs) > 0 {
		var custom []uint
		if err := db.Model(&model.RoleDept{}).Where("role_id IN ?", customRoleIDs).Pluck("dept_id", &custom).Error; err != nil {
			return nil, err
		}
		deptIDs = append(deptIDs, custom...)
	}
	return &dataScope{UserID: userID, DeptIDs: uniqueIDs(deptIDs)}, nil
}

// filter 按数据范围过滤查询：deptCond 判断记录是否属于部门集合，其唯一占位符接收部门ID列表；userColumn 为记录归属人所在的列
func (s *dataScope) filter(deptCond, userColumn string) func(*gorm.DB) *gorm.DB {
	return func(db *gorm.DB) *gorm.DB {
		switch {
		case s.All:
			return db
		case len(s.DeptIDs) == 0:
			return db.Where(userColumn+" = ?", s.UserID)
		default:
			return db.Where("("+deptCond+" OR "+userColumn+" = ?)", s.DeptIDs, s.UserID)
		}
	}
}

// users 为用户表的数据范围，用户通过 user_depts 关联部门
func (s *dataScope) users() func(*gorm.DB) *gorm.DB {
	return s.filter("id IN (SELECT user_id FROM user_depts WHERE dept_id IN ?)", "id")
}

// dictionaries 为字典表的数据范围，字典按创建人所在部门归属
func (s *dataScope) dictionaries() func(*gorm.DB) *gorm.DB {
	return s.filter("created_by IN (SELECT user_id FROM user_depts WHERE dept_id IN ?)", "created_by")
}

// deptSubtree 返回 roots 及其所有子孙部门
func deptSubtree(db *gorm.DB, roots []uint) ([]uint, error) {
	if len(roots) == 0 {
		return nil, nil
	}
	var depts []model.Dept
	if err := db.Select("id", "parent_id").Find(&depts).Error; err != nil {
		return nil, err
	}
	children := make(map[uint][]uint)
	for _, dept := range depts {
		children[dept.ParentID] = append(children[dept.ParentID], dept.ID)
	}
	ids := uniqueIDs(roots)
	seen := make(map[uint]bool, len(depts))
	for _, id := range ids {
		seen[id] = true
	}
	for i := 0; i < len(ids); i++ {
		for _, child := range children[ids[i]] {
			if !seen[child] {
				seen[child] = true
				ids = append(ids, child)
			}
		}
	}
	return ids, nil
}
