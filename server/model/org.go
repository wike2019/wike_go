package model

type Dept struct {
	ID       uint    `json:"id" gorm:"primaryKey"`
	ParentID uint    `json:"parentId" gorm:"index"`
	Name     string  `json:"name"`
	Sort     int     `json:"sort"`
	// LeaderID 为部门负责人，工作流的「部门负责人」审批人据此查找，0 表示未设置
	LeaderID uint    `json:"leaderId" gorm:"not null;default:0"`
	Children []*Dept `json:"children,omitempty" gorm:"-"`
}

type User struct {
	ID             uint   `json:"id" gorm:"primaryKey"`
	Username       string `json:"username" gorm:"uniqueIndex"`
	Password       string `json:"-"`
	SessionVersion uint   `json:"-" gorm:"not null;default:0"`
	Nickname       string `json:"nickname"`
	Phone          string `json:"phone"`
	Email          string `json:"email"`
	Avatar         string `json:"avatar"`
	Enabled        bool   `json:"enabled"`
	IsAdmin        bool   `json:"isAdmin"` // 超级管理员拥有全部权限，不受角色和数据权限限制，仅由初始化创建
	RoleIDs        []uint `json:"roleIds" gorm:"-"`
	DeptIDs        []uint `json:"deptIds" gorm:"-"`
}

type UserRole struct {
	UserID uint `gorm:"primaryKey"`
	RoleID uint `gorm:"primaryKey;index"`
}

type UserDept struct {
	UserID uint `gorm:"primaryKey"`
	DeptID uint `gorm:"primaryKey;index"`
}
