package model

import (
	coreModel "github.com/wike2019/wike_core/model"
	"gorm.io/gorm"
)

// DataScope 为角色的数据权限范围，用户拥有多个角色时取各角色范围的并集
type DataScope int

const (
	DataScopeAll          DataScope = iota + 1 // 全部数据
	DataScopeDept                              // 本部门
	DataScopeDeptAndChild                      // 本部门及以下
	DataScopeSelf                              // 仅本人
	DataScopeCustom                            // 自定义部门
)

func (s DataScope) Valid() bool {
	return s >= DataScopeAll && s <= DataScopeCustom
}

type Role struct {
	ID        uint      `json:"id" gorm:"primaryKey"`
	Name      string    `json:"name" gorm:"uniqueIndex"`
	Remark    string    `json:"remark"`
	DataScope DataScope `json:"dataScope" gorm:"not null;default:4"`
}

// RoleDept 为数据权限是「自定义部门」时角色可见的部门
type RoleDept struct {
	RoleID uint `gorm:"primaryKey"`
	DeptID uint `gorm:"primaryKey;index"`
}

// RoleDataScope 的 DeptIDs 仅在 DataScope 为自定义部门时有意义
type RoleDataScope struct {
	DataScope DataScope `json:"dataScope"`
	DeptIDs   []uint    `json:"deptIds"`
}

type RoleMenu struct {
	RoleID uint `gorm:"primaryKey"`
	MenuID uint `gorm:"primaryKey;index"`
}

type RoleButton struct {
	RoleID uint   `gorm:"primaryKey"`
	MenuID uint   `gorm:"primaryKey;index"`
	Button string `gorm:"primaryKey"`
}

type RoleApi struct {
	RoleID uint `gorm:"primaryKey"`
	ApiID  uint `gorm:"primaryKey;index"`
}

// RolePermission 的 Buttons 以菜单ID为键，值为该菜单下授予的按钮名称
type RolePermission struct {
	MenuIDs []uint            `json:"menuIds"`
	Buttons map[uint][]string `json:"buttons"`
}

func Migrate(db *gorm.DB) error {
	return db.AutoMigrate(&Menu{}, &Role{}, &RoleMenu{}, &RoleButton{}, &RoleApi{}, &RoleDept{}, &coreModel.Api{},
		&Dept{}, &User{}, &UserRole{}, &UserDept{}, &Dictionary{}, &DictionaryDetail{}, &Setting{}, &OperationLog{}, &LoginLog{},
		&coreModel.CronJob{}, &coreModel.CronJobLog{}, &SqlTemplate{}, &ChatSession{}, &ChatMessage{})
}
