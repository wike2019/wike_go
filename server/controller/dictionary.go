package controller

import (
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"unicode/utf8"

	"github.com/gin-gonic/gin"
	"github.com/wike2019/wike_core/func/ctl"
	"github.com/wike2019/wike_core/kernel"
	"gorm.io/gorm"

	"github.com/wike2019/server/model"
)

var dictTypePattern = regexp.MustCompile(`^[a-zA-Z][a-zA-Z0-9_]{0,63}$`)

type DictionaryController struct {
	ctl.Controller
	db *gorm.DB
}

func NewDictionaryController(coreDb *kernel.CoreDb) *DictionaryController {
	if err := model.Migrate(coreDb.DB); err != nil {
		panic("failed to migrate dictionary tables: " + err.Error())
	}
	return &DictionaryController{db: coreDb.DB}
}

func (m *DictionaryController) Path() string {
	return "/api/v1/dictionaries"
}

func (m *DictionaryController) GroupName() string {
	return "字典管理"
}

func (m *DictionaryController) Build(r *kernel.Router, _ *kernel.GCore) {
	r.GET("", "获取字典列表", m.list)
	r.POST("", "新增字典", m.create)
	r.PUT("/:id", "编辑字典", m.update)
	r.DELETE("/:id", "删除字典", m.remove)
	r.GET("/:id/details", "获取字典项列表", m.details)
	r.GET("/:id/export", "导出字典", m.export)
	r.POST("/import", "导入字典", m.importDict)
	r.GET("/options/:type", "按字典类型获取启用的字典项", m.options)
}

// list 支持按名称或类型编码模糊搜索
func (m *DictionaryController) list(c *gin.Context) {
	r := m.SetContext(c)
	scope, err := loadDataScope(m.db, c)
	ctl.Error(err, 500)
	query := m.db.Model(&model.Dictionary{}).Scopes(scope.dictionaries())
	if keyword := strings.TrimSpace(c.Query("keyword")); keyword != "" {
		query = query.Where("name LIKE ? OR type LIKE ?", "%"+keyword+"%", "%"+keyword+"%")
	}
	dicts := []model.Dictionary{}
	ctl.Error(query.Order("sort, id").Find(&dicts).Error, 500)
	r.OK(dicts)
}

func (m *DictionaryController) create(c *gin.Context) {
	r := m.SetContext(c)
	dict, ok := m.bindDictionary(r, 0)
	if !ok {
		return
	}
	dict.CreatedBy = c.GetUint(userIDKey)
	ctl.Error(m.db.Create(dict).Error, 500)
	r.OKWithMsg("新增成功")
}

func (m *DictionaryController) update(c *gin.Context) {
	r := m.SetContext(c)
	id, ok := parseID(r, "字典")
	if !ok || !m.exists(r, id) {
		return
	}
	dict, ok := m.bindDictionary(r, id)
	if !ok {
		return
	}
	ctl.Error(m.db.Omit("created_by").Save(dict).Error, 500)
	r.OKWithMsg("编辑成功")
}

func (m *DictionaryController) remove(c *gin.Context) {
	r := m.SetContext(c)
	id, ok := parseID(r, "字典")
	if !ok || !m.exists(r, id) {
		return
	}
	ctl.Error(m.db.Transaction(func(tx *gorm.DB) error {
		if err := tx.Where("dictionary_id = ?", id).Delete(&model.DictionaryDetail{}).Error; err != nil {
			return err
		}
		return tx.Delete(&model.Dictionary{}, id).Error
	}), 500)
	r.OKWithMsg("删除成功")
}

func (m *DictionaryController) details(c *gin.Context) {
	r := m.SetContext(c)
	id, ok := parseID(r, "字典")
	if !ok || !m.exists(r, id) {
		return
	}
	details := []model.DictionaryDetail{}
	ctl.Error(m.db.Where("dictionary_id = ?", id).Order("sort, id").Find(&details).Error, 500)
	r.OK(details)
}

// options 供业务页面使用：字典被禁用时返回空列表，被禁用的字典项不返回；超出数据范围的字典视为不存在
func (m *DictionaryController) options(c *gin.Context) {
	r := m.SetContext(c)
	scope, err := loadDataScope(m.db, c)
	ctl.Error(err, 500)
	var dict model.Dictionary
	err = m.db.Scopes(scope.dictionaries()).Where("type = ?", c.Param("type")).First(&dict).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		r.Failed(ctl.NotFound, "字典不存在")
		return
	}
	ctl.Error(err, 500)
	details := []model.DictionaryDetail{}
	if dict.Enabled {
		ctl.Error(m.db.Where("dictionary_id = ? AND enabled = ?", dict.ID, true).
			Order("sort, id").Find(&details).Error, 500)
	}
	r.OK(details)
}

func (m *DictionaryController) export(c *gin.Context) {
	r := m.SetContext(c)
	id, ok := parseID(r, "字典")
	if !ok || !m.exists(r, id) {
		return
	}
	var dict model.Dictionary
	ctl.Error(m.db.First(&dict, id).Error, 500)
	var details []model.DictionaryDetail
	ctl.Error(m.db.Where("dictionary_id = ?", id).Order("sort, id").Find(&details).Error, 500)
	r.OK(model.DictionaryExport{
		Name:    dict.Name,
		Type:    dict.Type,
		Enabled: dict.Enabled,
		Sort:    dict.Sort,
		Remark:  dict.Remark,
		Details: toDetailExports(details),
	})
}

// importDict 按导出格式新建字典，字典类型已存在时拒绝导入
func (m *DictionaryController) importDict(c *gin.Context) {
	r := m.SetContext(c)
	var body model.DictionaryExport
	if err := json.Unmarshal(r.Data, &body); err != nil {
		r.Failed(ctl.ParamError, "字典文件格式错误")
		return
	}
	dict := &model.Dictionary{Name: body.Name, Type: body.Type, Enabled: body.Enabled, Sort: body.Sort, Remark: body.Remark,
		CreatedBy: c.GetUint(userIDKey)}
	if !m.checkDictionary(r, dict) {
		return
	}
	if msg := checkDetailExports(body.Details); msg != "" {
		r.Failed(ctl.ParamError, msg)
		return
	}
	ctl.Error(m.db.Transaction(func(tx *gorm.DB) error {
		if err := tx.Create(dict).Error; err != nil {
			return err
		}
		return createDetailExports(tx, dict.ID, body.Details)
	}), 500)
	r.OKWithMsg("导入成功")
}

func (m *DictionaryController) exists(r *ctl.Controller, id uint) bool {
	return dictionaryExists(m.db, r, id)
}

func (m *DictionaryController) bindDictionary(r *ctl.Controller, id uint) (*model.Dictionary, bool) {
	dict := new(model.Dictionary)
	if err := json.Unmarshal(r.Data, dict); err != nil {
		r.Failed(ctl.ParamError, "请求体格式错误")
		return nil, false
	}
	dict.ID = id
	return dict, m.checkDictionary(r, dict)
}

// checkDictionary 规整并校验字典字段，字典类型全局唯一（dict.ID 为 0 表示新增）
func (m *DictionaryController) checkDictionary(r *ctl.Controller, dict *model.Dictionary) bool {
	dict.Name = strings.TrimSpace(dict.Name)
	dict.Type = strings.TrimSpace(dict.Type)
	dict.Remark = strings.TrimSpace(dict.Remark)
	var msg string
	switch {
	case dict.Name == "":
		msg = "字典名称不能为空"
	case utf8.RuneCountInString(dict.Name) > 32:
		msg = "字典名称不能超过32个字符"
	case !dictTypePattern.MatchString(dict.Type):
		msg = "字典类型需以英文字母开头，仅包含字母、数字和下划线，且不超过64个字符"
	case utf8.RuneCountInString(dict.Remark) > 255:
		msg = "备注不能超过255个字符"
	}
	if msg != "" {
		r.Failed(ctl.ParamError, msg)
		return false
	}
	var count int64
	ctl.Error(m.db.Model(&model.Dictionary{}).Where("type = ? AND id <> ?", dict.Type, dict.ID).Count(&count).Error, 500)
	if count > 0 {
		r.Failed(ctl.ParamError, fmt.Sprintf("字典类型「%s」已存在", dict.Type))
		return false
	}
	return true
}

type DictionaryDetailController struct {
	ctl.Controller
	db *gorm.DB
}

func NewDictionaryDetailController(coreDb *kernel.CoreDb) *DictionaryDetailController {
	if err := model.Migrate(coreDb.DB); err != nil {
		panic("failed to migrate dictionary tables: " + err.Error())
	}
	return &DictionaryDetailController{db: coreDb.DB}
}

func (m *DictionaryDetailController) Path() string {
	return "/api/v1/dictionary-details"
}

func (m *DictionaryDetailController) GroupName() string {
	return "字典项管理"
}

func (m *DictionaryDetailController) Build(r *kernel.Router, _ *kernel.GCore) {
	r.POST("", "新增字典项", m.create)
	r.PUT("/:id", "编辑字典项", m.update)
	r.DELETE("/:id", "删除字典项", m.remove)
}

func (m *DictionaryDetailController) create(c *gin.Context) {
	r := m.SetContext(c)
	detail, ok := bindDetail(r)
	if !ok || !dictionaryExists(m.db, r, detail.DictionaryID) || !m.check(r, detail) {
		return
	}
	ctl.Error(m.db.Create(detail).Error, 500)
	r.OKWithMsg("新增成功")
}

// update 不允许把字典项移动到其他字典
func (m *DictionaryDetailController) update(c *gin.Context) {
	r := m.SetContext(c)
	id, ok := parseID(r, "字典项")
	if !ok {
		return
	}
	current, ok := m.find(r, id)
	if !ok {
		return
	}
	detail, ok := bindDetail(r)
	if !ok {
		return
	}
	detail.ID = id
	detail.DictionaryID = current.DictionaryID
	if !m.check(r, detail) {
		return
	}
	ctl.Error(m.db.Save(detail).Error, 500)
	r.OKWithMsg("编辑成功")
}

func (m *DictionaryDetailController) remove(c *gin.Context) {
	r := m.SetContext(c)
	id, ok := parseID(r, "字典项")
	if !ok {
		return
	}
	if _, ok := m.find(r, id); !ok {
		return
	}
	ctl.Error(m.db.Delete(&model.DictionaryDetail{}, id).Error, 500)
	r.OKWithMsg("删除成功")
}

// find 同时校验所属字典的数据权限，所属字典超出数据范围的字典项视为不存在
func (m *DictionaryDetailController) find(r *ctl.Controller, id uint) (*model.DictionaryDetail, bool) {
	scope, err := loadDataScope(m.db, r.Context)
	ctl.Error(err, 500)
	visible := m.db.Model(&model.Dictionary{}).Select("id").Scopes(scope.dictionaries())
	detail := new(model.DictionaryDetail)
	err = m.db.Where("dictionary_id IN (?)", visible).First(detail, id).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		r.Failed(ctl.NotFound, "字典项不存在")
		return nil, false
	}
	ctl.Error(err, 500)
	return detail, true
}

// check 校验字典项字段以及字典值在同一字典内唯一（detail.ID 为 0 表示新增）
func (m *DictionaryDetailController) check(r *ctl.Controller, detail *model.DictionaryDetail) bool {
	if msg := checkDetailFields(&detail.Label, &detail.Value, &detail.Extend1, &detail.Extend2); msg != "" {
		r.Failed(ctl.ParamError, msg)
		return false
	}
	var count int64
	ctl.Error(m.db.Model(&model.DictionaryDetail{}).
		Where("dictionary_id = ? AND value = ? AND id <> ?", detail.DictionaryID, detail.Value, detail.ID).
		Count(&count).Error, 500)
	if count > 0 {
		r.Failed(ctl.ParamError, fmt.Sprintf("字典值「%s」已存在", detail.Value))
		return false
	}
	return true
}

func bindDetail(r *ctl.Controller) (*model.DictionaryDetail, bool) {
	detail := new(model.DictionaryDetail)
	if err := json.Unmarshal(r.Data, detail); err != nil {
		r.Failed(ctl.ParamError, "请求体格式错误")
		return nil, false
	}
	detail.ID = 0
	return detail, true
}

// dictionaryExists 同时校验数据权限，超出当前用户数据范围的字典视为不存在
func dictionaryExists(db *gorm.DB, r *ctl.Controller, id uint) bool {
	scope, err := loadDataScope(db, r.Context)
	ctl.Error(err, 500)
	var dict model.Dictionary
	err = db.Scopes(scope.dictionaries()).Select("id").First(&dict, id).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		r.Failed(ctl.NotFound, "字典不存在")
		return false
	}
	ctl.Error(err, 500)
	return true
}

// checkDetailFields 去除首尾空白后校验字典项字段长度
func checkDetailFields(label, value, extend1, extend2 *string) string {
	for _, s := range []*string{label, value, extend1, extend2} {
		*s = strings.TrimSpace(*s)
	}
	switch {
	case *label == "":
		return "展示值不能为空"
	case utf8.RuneCountInString(*label) > 64:
		return "展示值不能超过64个字符"
	case *value == "":
		return "字典值不能为空"
	case utf8.RuneCountInString(*value) > 64:
		return "字典值不能超过64个字符"
	case utf8.RuneCountInString(*extend1) > 255 || utf8.RuneCountInString(*extend2) > 255:
		return "扩展值不能超过255个字符"
	}
	return ""
}

// checkDetailExports 校验导入的字典项，同一文件内字典值不可重复
func checkDetailExports(details []*model.DictionaryDetailExport) string {
	seen := make(map[string]bool, len(details))
	for _, d := range details {
		if d == nil {
			return "字典文件格式错误"
		}
		if msg := checkDetailFields(&d.Label, &d.Value, &d.Extend1, &d.Extend2); msg != "" {
			return fmt.Sprintf("字典项「%s」：%s", d.Label, msg)
		}
		if seen[d.Value] {
			return fmt.Sprintf("字典值「%s」重复", d.Value)
		}
		seen[d.Value] = true
	}
	return ""
}

func createDetailExports(tx *gorm.DB, dictID uint, details []*model.DictionaryDetailExport) error {
	for _, d := range details {
		row := &model.DictionaryDetail{
			DictionaryID: dictID,
			Label:        d.Label,
			Value:        d.Value,
			Extend1:      d.Extend1,
			Extend2:      d.Extend2,
			Enabled:      d.Enabled,
			Sort:         d.Sort,
		}
		if err := tx.Create(row).Error; err != nil {
			return err
		}
	}
	return nil
}

func toDetailExports(details []model.DictionaryDetail) []*model.DictionaryDetailExport {
	out := make([]*model.DictionaryDetailExport, 0, len(details))
	for _, d := range details {
		out = append(out, &model.DictionaryDetailExport{
			Label:   d.Label,
			Value:   d.Value,
			Extend1: d.Extend1,
			Extend2: d.Extend2,
			Enabled: d.Enabled,
			Sort:    d.Sort,
		})
	}
	return out
}
