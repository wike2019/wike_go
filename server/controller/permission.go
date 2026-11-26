package controller

import (
	"strconv"

	"github.com/wike2019/wike_core/func/ctl"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"github.com/wike2019/server/model"
)

type menuIndex map[uint]*model.Menu

func loadMenuIndex(db *gorm.DB) (menuIndex, error) {
	var menus []*model.Menu
	if err := db.Find(&menus).Error; err != nil {
		return nil, err
	}
	idx := make(menuIndex, len(menus))
	for _, menu := range menus {
		idx[menu.ID] = menu
	}
	return idx, nil
}

// ancestors 返回 id 的所有祖先菜单（不含自身）
func (idx menuIndex) ancestors(id uint) []uint {
	var ids []uint
	seen := map[uint]bool{id: true}
	for menu := idx[id]; menu != nil && menu.ParentID != 0 && !seen[menu.ParentID]; menu = idx[menu.ParentID] {
		seen[menu.ParentID] = true
		ids = append(ids, menu.ParentID)
	}
	return ids
}

// subtree 返回 id 自身及其所有子孙菜单
func (idx menuIndex) subtree(id uint) []uint {
	children := make(map[uint][]uint)
	for _, menu := range idx {
		children[menu.ParentID] = append(children[menu.ParentID], menu.ID)
	}
	ids := []uint{id}
	for i := 0; i < len(ids); i++ {
		ids = append(ids, children[ids[i]]...)
	}
	return ids
}

func (idx menuIndex) hasButton(menuID uint, name string) bool {
	for _, b := range idx[menuID].Buttons {
		if b.Name == name {
			return true
		}
	}
	return false
}

func grantMenus(tx *gorm.DB, roleIDs, menuIDs []uint) error {
	rows := make([]model.RoleMenu, 0, len(roleIDs)*len(menuIDs))
	for _, roleID := range roleIDs {
		for _, menuID := range menuIDs {
			rows = append(rows, model.RoleMenu{RoleID: roleID, MenuID: menuID})
		}
	}
	if len(rows) == 0 {
		return nil
	}
	return tx.Clauses(clause.OnConflict{DoNothing: true}).Create(&rows).Error
}

func revokeMenus(tx *gorm.DB, roleIDs, menuIDs []uint) error {
	if len(roleIDs) == 0 || len(menuIDs) == 0 {
		return nil
	}
	if err := tx.Where("role_id IN ? AND menu_id IN ?", roleIDs, menuIDs).Delete(&model.RoleMenu{}).Error; err != nil {
		return err
	}
	return tx.Where("role_id IN ? AND menu_id IN ?", roleIDs, menuIDs).Delete(&model.RoleButton{}).Error
}

func parseID(r *ctl.Controller, label string) (uint, bool) {
	id, err := strconv.ParseUint(r.Param("id"), 10, 64)
	if err != nil || id == 0 {
		r.Failed(ctl.ParamError, label+"ID无效")
		return 0, false
	}
	return uint(id), true
}

func nonNilIDs(ids []uint) []uint {
	if ids == nil {
		return []uint{}
	}
	return ids
}

func uniqueIDs(ids []uint) []uint {
	seen := make(map[uint]bool, len(ids))
	out := make([]uint, 0, len(ids))
	for _, id := range ids {
		if !seen[id] {
			seen[id] = true
			out = append(out, id)
		}
	}
	return out
}

// allExist 判断 ids（需已去重）对应的记录是否都存在
func allExist(db *gorm.DB, table any, ids []uint) (bool, error) {
	if len(ids) == 0 {
		return true, nil
	}
	var count int64
	if err := db.Model(table).Where("id IN ?", ids).Count(&count).Error; err != nil {
		return false, err
	}
	return int(count) == len(ids), nil
}
