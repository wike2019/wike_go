package controller

import (
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/gin-gonic/gin"
	"github.com/wike2019/wike_core/func/ctl"
	"github.com/wike2019/wike_core/kernel"
	"github.com/wike2019/wike_core/utils"
	"gorm.io/gorm"

	"github.com/wike2019/server/model"
)

var (
	usernamePattern = regexp.MustCompile(`^[a-zA-Z0-9_]{3,32}$`)
	phonePattern    = regexp.MustCompile(`^1\d{10}$`)
	emailPattern    = regexp.MustCompile(`^[^\s@]+@[^\s@]+\.[^\s@]+$`)
)

// userOrderColumns 为允许排序的字段白名单，键为前端传入的 orderKey
var userOrderColumns = map[string]string{
	"id":       "id",
	"username": "username",
}

type userQuery struct {
	Username string `form:"username"`
	Nickname string `form:"nickname"`
	Phone    string `form:"phone"`
	Email    string `form:"email"`
	OrderKey string `form:"orderKey"`
	Desc     bool   `form:"desc"`
}

// userForm 为新增和编辑用户的请求体，Password 仅在新增时使用，编辑时请走重置密码接口
type userForm struct {
	Username string `json:"username"`
	Password string `json:"password"`
	Nickname string `json:"nickname"`
	Phone    string `json:"phone"`
	Email    string `json:"email"`
	Avatar   string `json:"avatar"`
	Enabled  bool   `json:"enabled"`
	RoleIDs  []uint `json:"roleIds"`
	DeptIDs  []uint `json:"deptIds"`
}

type UserController struct {
	ctl.Controller
	db *gorm.DB
}

func NewUserController(coreDb *kernel.CoreDb) *UserController {
	if err := model.Migrate(coreDb.DB); err != nil {
		panic("failed to migrate user tables: " + err.Error())
	}
	return &UserController{db: coreDb.DB}
}

func (m *UserController) Path() string {
	return "/api/v1/users"
}

func (m *UserController) GroupName() string {
	return "用户管理"
}

func (m *UserController) Build(r *kernel.Router, _ *kernel.GCore) {
	r.GET("", "分页查询用户列表", m.list)
	r.POST("", "新增用户", m.create)
	r.PUT("/:id", "编辑用户", m.update)
	r.DELETE("/:id", "删除用户", m.remove)
	r.PUT("/:id/roles", "设置用户角色", m.saveRoles)
	r.PUT("/:id/depts", "设置用户所属部门", m.saveDepts)
	r.PUT("/:id/enabled", "启用或禁用用户", m.saveEnabled)
	r.PUT("/:id/password", "重置用户密码", m.resetPassword)
}

func (m *UserController) list(c *gin.Context) {
	r := m.SetContext(c)
	r.PageInit()
	var q userQuery
	if err := c.ShouldBindQuery(&q); err != nil {
		r.Failed(ctl.ParamError, "查询参数格式错误")
		return
	}

	scope, err := loadDataScope(m.db, c)
	ctl.Error(err, 500)
	query := m.db.Model(&model.User{}).Scopes(scope.users())
	for column, value := range map[string]string{
		"username": q.Username,
		"nickname": q.Nickname,
		"phone":    q.Phone,
		"email":    q.Email,
	} {
		if value = strings.TrimSpace(value); value != "" {
			query = query.Where(column+" LIKE ?", "%"+value+"%")
		}
	}
	query = query.Session(&gorm.Session{})

	var total int64
	ctl.Error(query.Count(&total).Error, 500)
	r.FormatTotal(total)

	order, ok := userOrderColumns[q.OrderKey]
	if !ok {
		order = "id"
	}
	if q.Desc {
		order += " DESC"
	}
	users := []model.User{}
	ctl.Error(query.Order(order).Order("id").Offset(r.Offset).Limit(r.Count).Find(&users).Error, 500)
	ctl.Error(m.fillRelations(users), 500)
	r.OKWithList(users)
}

func (m *UserController) create(c *gin.Context) {
	r := m.SetContext(c)
	form, ok := m.bindUser(r, 0)
	if !ok {
		return
	}
	if !m.checkPassword(r, form.Password) {
		return
	}
	hash, err := utils.PasswordHash(form.Password)
	ctl.Error(err, 500)
	user := form.toUser(0)
	user.Password = hash
	ctl.Error(m.db.Transaction(func(tx *gorm.DB) error {
		if err := tx.Create(user).Error; err != nil {
			return err
		}
		if err := replaceUserRoles(tx, user.ID, form.RoleIDs); err != nil {
			return err
		}
		return replaceUserDepts(tx, user.ID, form.DeptIDs)
	}), 500)
	r.OKWithMsg("新增成功")
}

func (m *UserController) update(c *gin.Context) {
	r := m.SetContext(c)
	id, ok := parseID(r, "用户")
	if !ok || !m.exists(r, id) {
		return
	}
	form, ok := m.bindUser(r, id)
	if !ok || (!form.Enabled && !guardAdmin(m.db, r, id, "禁用")) {
		return
	}
	user := form.toUser(id)
	ctl.Error(m.db.Transaction(func(tx *gorm.DB) error {
		err := tx.Model(user).Select("username", "nickname", "phone", "email", "avatar", "enabled").Updates(user).Error
		if err != nil {
			return err
		}
		if !form.Enabled {
			if err := tx.Model(user).Update("session_version", gorm.Expr("session_version + 1")).Error; err != nil {
				return err
			}
		}
		if r.GetUint(operatorKey) != 0 {
			return nil // ordinary editors must never rewrite authorization relations
		}
		if err := replaceUserRoles(tx, id, form.RoleIDs); err != nil {
			return err
		}
		return replaceUserDepts(tx, id, form.DeptIDs)
	}), 500)
	r.OKWithMsg("编辑成功")
}

func (m *UserController) remove(c *gin.Context) {
	r := m.SetContext(c)
	id, ok := parseID(r, "用户")
	if !ok || !m.exists(r, id) || !guardAdmin(m.db, r, id, "删除") {
		return
	}
	ctl.Error(m.db.Transaction(func(tx *gorm.DB) error {
		if err := tx.Delete(&model.User{}, id).Error; err != nil {
			return err
		}
		if err := tx.Where("user_id = ?", id).Delete(&model.UserRole{}).Error; err != nil {
			return err
		}
		return tx.Where("user_id = ?", id).Delete(&model.UserDept{}).Error
	}), 500)
	r.OKWithMsg("删除成功")
}

func (m *UserController) saveRoles(c *gin.Context) {
	r := m.SetContext(c)
	id, ok := parseID(r, "用户")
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
	if !m.checkLinks(r, &model.Role{}, body.RoleIDs, "部分角色不存在") {
		return
	}
	ctl.Error(m.db.Transaction(func(tx *gorm.DB) error {
		return replaceUserRoles(tx, id, body.RoleIDs)
	}), 500)
	r.OKWithMsg("角色已保存")
}

func (m *UserController) saveDepts(c *gin.Context) {
	r := m.SetContext(c)
	id, ok := parseID(r, "用户")
	if !ok || !m.exists(r, id) {
		return
	}
	var body struct {
		DeptIDs []uint `json:"deptIds"`
	}
	if err := json.Unmarshal(r.Data, &body); err != nil {
		r.Failed(ctl.ParamError, "请求体格式错误")
		return
	}
	if !m.checkLinks(r, &model.Dept{}, body.DeptIDs, "部分部门不存在") {
		return
	}
	ctl.Error(m.db.Transaction(func(tx *gorm.DB) error {
		return replaceUserDepts(tx, id, body.DeptIDs)
	}), 500)
	r.OKWithMsg("部门已保存")
}

func (m *UserController) saveEnabled(c *gin.Context) {
	r := m.SetContext(c)
	id, ok := parseID(r, "用户")
	if !ok || !m.exists(r, id) {
		return
	}
	var body struct {
		Enabled *bool `json:"enabled"`
	}
	if err := json.Unmarshal(r.Data, &body); err != nil || body.Enabled == nil {
		r.Failed(ctl.ParamError, "请求体格式错误")
		return
	}
	if !*body.Enabled && !guardAdmin(m.db, r, id, "禁用") {
		return
	}
	updates := map[string]any{"enabled": *body.Enabled}
	if !*body.Enabled {
		updates["session_version"] = gorm.Expr("session_version + 1")
	}
	ctl.Error(m.db.Model(&model.User{ID: id}).Updates(updates).Error, 500)
	if *body.Enabled {
		r.OKWithMsg("已启用")
	} else {
		r.OKWithMsg("已禁用")
	}
}

func (m *UserController) resetPassword(c *gin.Context) {
	r := m.SetContext(c)
	id, ok := parseID(r, "用户")
	if !ok || !m.exists(r, id) {
		return
	}
	var body struct {
		Password string `json:"password"`
	}
	if err := json.Unmarshal(r.Data, &body); err != nil {
		r.Failed(ctl.ParamError, "请求体格式错误")
		return
	}
	if !m.checkPassword(r, body.Password) {
		return
	}
	hash, err := utils.PasswordHash(body.Password)
	ctl.Error(err, 500)
	ctl.Error(m.db.Model(&model.User{ID: id}).Updates(map[string]any{
		"password": hash, "session_version": gorm.Expr("session_version + 1"),
	}).Error, 500)
	r.OKWithMsg("密码已重置")
}

// exists 同时校验数据权限，超出当前用户数据范围的用户视为不存在
func (m *UserController) exists(r *ctl.Controller, id uint) bool {
	scope, err := loadDataScope(m.db, r.Context)
	ctl.Error(err, 500)
	var user model.User
	err = m.db.Scopes(scope.users()).Select("id", "is_admin").First(&user, id).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		r.Failed(ctl.NotFound, "用户不存在")
		return false
	}
	ctl.Error(err, 500)
	if user.IsAdmin && r.GetUint(operatorKey) != 0 {
		return forbidden(r.Context, "仅超级管理员可修改管理员账号")
	}
	return true
}

func (m *UserController) checkLinks(r *ctl.Controller, table any, ids []uint, msg string) bool {
	found, err := allExist(m.db, table, uniqueIDs(ids))
	ctl.Error(err, 500)
	if !found {
		r.Failed(ctl.ParamError, msg)
	}
	return found
}

// bindUser 解析并校验用户基本信息（id 为 0 表示新增），不校验密码
func (m *UserController) bindUser(r *ctl.Controller, id uint) (*userForm, bool) {
	form := new(userForm)
	if err := json.Unmarshal(r.Data, form); err != nil {
		r.Failed(ctl.ParamError, "请求体格式错误")
		return nil, false
	}
	form.Username = strings.TrimSpace(form.Username)
	form.Nickname = strings.TrimSpace(form.Nickname)
	form.Phone = strings.TrimSpace(form.Phone)
	form.Email = strings.TrimSpace(form.Email)
	form.Avatar = strings.TrimSpace(form.Avatar)

	var msg string
	switch {
	case !usernamePattern.MatchString(form.Username):
		msg = "用户名需为3-32位字母、数字或下划线"
	case utf8.RuneCountInString(form.Nickname) > 32:
		msg = "昵称不能超过32个字符"
	case form.Phone != "" && !phonePattern.MatchString(form.Phone):
		msg = "手机号格式错误"
	case form.Email != "" && !emailPattern.MatchString(form.Email):
		msg = "邮箱格式错误"
	}
	if msg != "" {
		r.Failed(ctl.ParamError, msg)
		return nil, false
	}

	var count int64
	ctl.Error(m.db.Model(&model.User{}).Where("username = ? AND id <> ?", form.Username, id).Count(&count).Error, 500)
	if count > 0 {
		r.Failed(ctl.ParamError, fmt.Sprintf("用户名「%s」已存在", form.Username))
		return nil, false
	}
	if !m.checkLinks(r, &model.Role{}, form.RoleIDs, "部分角色不存在") ||
		!m.checkLinks(r, &model.Dept{}, form.DeptIDs, "部分部门不存在") {
		return nil, false
	}
	if r.GetUint(operatorKey) != 0 {
		var roles, depts []uint
		if id != 0 {
			ctl.Error(m.db.Model(&model.UserRole{}).Where("user_id = ?", id).Pluck("role_id", &roles).Error, 500)
			ctl.Error(m.db.Model(&model.UserDept{}).Where("user_id = ?", id).Pluck("dept_id", &depts).Error, 500)
		}
		if !sameIDs(roles, form.RoleIDs) || !sameIDs(depts, form.DeptIDs) {
			forbidden(r.Context, "仅超级管理员可分配角色和部门")
			return nil, false
		}
	}
	return form, true
}

func sameIDs(a, b []uint) bool {
	a, b = uniqueIDs(a), uniqueIDs(b)
	slices.Sort(a)
	slices.Sort(b)
	return slices.Equal(a, b)
}

func (f *userForm) toUser(id uint) *model.User {
	return &model.User{
		ID:       id,
		Username: f.Username,
		Nickname: f.Nickname,
		Phone:    f.Phone,
		Email:    f.Email,
		Avatar:   f.Avatar,
		Enabled:  f.Enabled,
	}
}

// fillRelations 为当前页用户填充角色ID和部门ID
func (m *UserController) fillRelations(users []model.User) error {
	if len(users) == 0 {
		return nil
	}
	ids := make([]uint, len(users))
	for i := range users {
		ids[i] = users[i].ID
	}
	var roles []model.UserRole
	if err := m.db.Where("user_id IN ?", ids).Order("role_id").Find(&roles).Error; err != nil {
		return err
	}
	var depts []model.UserDept
	if err := m.db.Where("user_id IN ?", ids).Order("dept_id").Find(&depts).Error; err != nil {
		return err
	}
	roleMap := make(map[uint][]uint)
	for _, row := range roles {
		roleMap[row.UserID] = append(roleMap[row.UserID], row.RoleID)
	}
	deptMap := make(map[uint][]uint)
	for _, row := range depts {
		deptMap[row.UserID] = append(deptMap[row.UserID], row.DeptID)
	}
	for i := range users {
		users[i].RoleIDs = nonNilIDs(roleMap[users[i].ID])
		users[i].DeptIDs = nonNilIDs(deptMap[users[i].ID])
	}
	return nil
}

// checkPassword 按系统配置中的密码复杂度校验密码
func (m *UserController) checkPassword(r *ctl.Controller, password string) bool {
	policy, err := loadPasswordPolicy(m.db)
	ctl.Error(err, 500)
	if msg := policy.Check(password); msg != "" {
		r.Failed(ctl.ParamError, msg)
		return false
	}
	return true
}

func replaceUserRoles(tx *gorm.DB, userID uint, roleIDs []uint) error {
	if err := tx.Where("user_id = ?", userID).Delete(&model.UserRole{}).Error; err != nil {
		return err
	}
	roleIDs = uniqueIDs(roleIDs)
	if len(roleIDs) == 0 {
		return nil
	}
	rows := make([]model.UserRole, 0, len(roleIDs))
	for _, roleID := range roleIDs {
		rows = append(rows, model.UserRole{UserID: userID, RoleID: roleID})
	}
	return tx.Create(&rows).Error
}

func replaceUserDepts(tx *gorm.DB, userID uint, deptIDs []uint) error {
	if err := tx.Where("user_id = ?", userID).Delete(&model.UserDept{}).Error; err != nil {
		return err
	}
	deptIDs = uniqueIDs(deptIDs)
	if len(deptIDs) == 0 {
		return nil
	}
	rows := make([]model.UserDept, 0, len(deptIDs))
	for _, deptID := range deptIDs {
		rows = append(rows, model.UserDept{UserID: userID, DeptID: deptID})
	}
	return tx.Create(&rows).Error
}
