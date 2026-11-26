package controller

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/gin-gonic/gin"
	mysqlDriver "github.com/go-sql-driver/mysql"
	"github.com/spf13/viper"
	"github.com/wike2019/wike_core/func/ctl"
	"github.com/wike2019/wike_core/kernel"
	"github.com/xuri/excelize/v2"
	"gorm.io/gorm"

	"github.com/wike2019/server/model"
)

const (
	defaultSqlExportTimeout = 5 * time.Minute
	defaultSqlExportMaxRows = 200000
	// maxSheetRows 为 xlsx 单个工作表的行数上限减去表头
	maxSheetRows    = 1048575
	sqlPreviewRows  = 50
	maxSqlLength    = 65535
	maxExcelDigits  = 15
	xlsxContentType = "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet"
	// mysqlDupFieldName 为 MySQL 错误 ER_DUP_FIELDNAME
	mysqlDupFieldName = 1060
)

var errStopRows = errors.New("stop")

// SqlTemplateController 维护 SQL 导出模板（存于核心库），并在业务库上执行模板完成预览和导出
type SqlTemplateController struct {
	ctl.Controller
	db      *gorm.DB
	biz     *gorm.DB
	timeout time.Duration
	maxRows int
}

func NewSqlTemplateController(coreDb *kernel.CoreDb, bizDb *kernel.BizDb, cfg *viper.Viper) *SqlTemplateController {
	if err := model.Migrate(coreDb.DB); err != nil {
		panic("failed to migrate sql template tables: " + err.Error())
	}
	m := &SqlTemplateController{db: coreDb.DB, biz: bizDb.DB, timeout: defaultSqlExportTimeout, maxRows: defaultSqlExportMaxRows}
	if d := cfg.GetDuration("sql_export.timeout"); d > 0 {
		m.timeout = d
	}
	if n := cfg.GetInt("sql_export.max_rows"); n > 0 {
		m.maxRows = min(n, maxSheetRows)
	}
	return m
}

func (m *SqlTemplateController) Path() string {
	return "/api/v1/sql-templates"
}

func (m *SqlTemplateController) GroupName() string {
	return "SQL导出"
}

func (m *SqlTemplateController) Build(r *kernel.Router, _ *kernel.GCore) {
	r.GET("", "获取SQL模板列表", m.list)
	r.POST("", "新增SQL模板", m.create)
	r.PUT("/:id", "编辑SQL模板", m.update)
	r.DELETE("/:id", "删除SQL模板", m.remove)
	r.POST("/:id/preview", "预览SQL模板数据", m.queryDeadline, m.preview)
	r.POST("/:id/export", "按SQL模板导出数据", m.queryDeadline, m.export)
	r.POST("/columns", "识别SQL的结果字段", m.queryDeadline, m.columns)
}

// 慢查询结束后仍需生成并传输文件，不能沿用服务器普通请求的 30 秒写超时。
// 模板维护只用核心库，关闭 MySQL 后仍可使用，只有查询业务库的接口需要拦下
func (m *SqlTemplateController) queryDeadline(c *gin.Context) {
	if m.biz == nil {
		(&ctl.Controller{Context: c}).Failed(ctl.ParamError, kernel.ErrMysqlDisabled.Error())
		return
	}
	_ = http.NewResponseController(c.Writer).SetWriteDeadline(time.Now().Add(m.timeout + 2*time.Minute))
	c.Next()
}

// columns 返回 SQL 查询结果的字段名，不读取数据：参数中数字绑定 0、其余绑定 NULL，
// 并包一层 LIMIT 0 的子查询，使数据库只解析语句而不扫描数据
func (m *SqlTemplateController) columns(c *gin.Context) {
	r := m.SetContext(c)
	var body model.SqlColumnsRequest
	if err := json.Unmarshal(r.Data, &body); err != nil {
		r.Failed(ctl.ParamError, "请求体格式错误")
		return
	}
	parsed, err := parseSQLTemplate(strings.TrimSpace(body.SQL))
	if err != nil {
		r.Failed(ctl.ParamError, err.Error())
		return
	}
	types := make(map[string]string, len(body.Params))
	for _, p := range body.Params {
		types[p.Name] = p.Type
	}
	values := make(map[string]any, len(parsed.names))
	for _, name := range parsed.names {
		switch types[name] {
		case model.SqlParamNumber:
			values[name] = int64(0)
		case model.SqlParamList:
			values[name] = []any{nil}
		default:
			values[name] = nil
		}
	}
	query, args, err := parsed.build(values)
	ctl.Error(err, 500)
	fields := []string{}
	err = m.run(c.Request.Context(), "SELECT * FROM (\n"+query+"\n) AS t LIMIT 0", args, func(cols []*sql.ColumnType) error {
		for _, col := range cols {
			fields = append(fields, col.Name())
		}
		return nil
	}, func([]any) error { return errStopRows })
	if mysqlErr := (*mysqlDriver.MySQLError)(nil); errors.As(err, &mysqlErr) && mysqlErr.Number == mysqlDupFieldName {
		r.Failed(ctl.ParamError, "查询结果中有重名字段，请用 AS 起不同的别名："+mysqlErr.Message)
		return
	}
	if msg := m.queryError(err); msg != "" {
		r.Failed(ctl.ParamError, msg)
		return
	}
	r.OK(fields)
}

// list 支持按名称或备注模糊搜索
func (m *SqlTemplateController) list(c *gin.Context) {
	r := m.SetContext(c)
	query := m.db.Model(&model.SqlTemplate{})
	if keyword := strings.TrimSpace(c.Query("keyword")); keyword != "" {
		query = query.Where("name LIKE ? OR remark LIKE ?", "%"+keyword+"%", "%"+keyword+"%")
	}
	templates := []model.SqlTemplate{}
	ctl.Error(query.Order("id").Find(&templates).Error, 500)
	for i := range templates {
		if templates[i].Columns == nil {
			templates[i].Columns = []model.SqlColumn{}
		}
	}
	r.OK(templates)
}

func (m *SqlTemplateController) create(c *gin.Context) {
	r := m.SetContext(c)
	tpl, ok := m.bind(r, 0)
	if !ok {
		return
	}
	tpl.CreatedBy = c.GetUint(userIDKey)
	ctl.Error(m.db.Create(tpl).Error, 500)
	r.OKWithMsg("新增成功")
}

func (m *SqlTemplateController) update(c *gin.Context) {
	r := m.SetContext(c)
	id, ok := parseID(r, "模板")
	if !ok {
		return
	}
	if _, ok := m.find(r, id); !ok {
		return
	}
	tpl, ok := m.bind(r, id)
	if !ok {
		return
	}
	ctl.Error(m.db.Omit("created_by").Save(tpl).Error, 500)
	r.OKWithMsg("编辑成功")
}

func (m *SqlTemplateController) remove(c *gin.Context) {
	r := m.SetContext(c)
	id, ok := parseID(r, "模板")
	if !ok {
		return
	}
	if _, ok := m.find(r, id); !ok {
		return
	}
	ctl.Error(m.db.Delete(&model.SqlTemplate{}, id).Error, 500)
	r.OKWithMsg("删除成功")
}

func (m *SqlTemplateController) preview(c *gin.Context) {
	r := m.SetContext(c)
	tpl, query, args, ok := m.prepare(r)
	if !ok {
		return
	}
	title := columnTitle(tpl.Columns)
	result := model.SqlPreview{Columns: []string{}, Rows: [][]any{}}
	var types []string
	err := m.run(c.Request.Context(), query, args, func(cols []*sql.ColumnType) error {
		for _, col := range cols {
			result.Columns = append(result.Columns, title(col.Name()))
			types = append(types, col.DatabaseTypeName())
		}
		return nil
	}, func(values []any) error {
		row := make([]any, len(values))
		for i, v := range values {
			row[i] = cellValue(v, types[i])
		}
		result.Rows = append(result.Rows, row)
		if len(result.Rows) >= sqlPreviewRows {
			return errStopRows
		}
		return nil
	})
	if msg := m.queryError(err); msg != "" {
		r.Failed(ctl.ParamError, msg)
		return
	}
	r.OK(result)
}

// export 先把全部结果写入 excelize 的流式工作表（超出内存阈值时落到临时文件），
// 查询全部成功后才写出响应，因此执行中的任何错误仍能以 JSON 返回
func (m *SqlTemplateController) export(c *gin.Context) {
	r := m.SetContext(c)
	tpl, query, args, ok := m.prepare(r)
	if !ok {
		return
	}
	f := excelize.NewFile()
	defer f.Close()
	sw, err := f.NewStreamWriter("Sheet1")
	ctl.Error(err, 500)
	headerStyle, err := f.NewStyle(&excelize.Style{Font: &excelize.Font{Bold: true}})
	ctl.Error(err, 500)

	title := columnTitle(tpl.Columns)
	var types []string
	rowNum := 1
	err = m.run(c.Request.Context(), query, args, func(cols []*sql.ColumnType) error {
		header := make([]any, len(cols))
		for i, col := range cols {
			header[i] = excelize.Cell{StyleID: headerStyle, Value: title(col.Name())}
			types = append(types, col.DatabaseTypeName())
		}
		if len(cols) > 0 {
			if err := sw.SetColWidth(1, len(cols), 18); err != nil {
				return err
			}
		}
		return sw.SetRow("A1", header)
	}, func(values []any) error {
		if rowNum > m.maxRows {
			return fmt.Errorf("导出结果超过 %d 行，请缩小查询范围", m.maxRows)
		}
		rowNum++
		row := make([]any, len(values))
		for i, v := range values {
			row[i] = cellValue(v, types[i])
		}
		cell, err := excelize.CoordinatesToCellName(1, rowNum)
		if err != nil {
			return err
		}
		return sw.SetRow(cell, row)
	})
	if msg := m.queryError(err); msg != "" {
		r.Failed(ctl.ParamError, msg)
		return
	}
	ctl.Error(sw.Flush(), 500)

	filename := exportFilename(tpl.Name)
	c.Header("Content-Type", xlsxContentType)
	c.Header("Content-Disposition", fmt.Sprintf(`attachment; filename="export.xlsx"; filename*=UTF-8''%s`,
		strings.ReplaceAll(url.QueryEscape(filename), "+", "%20")))
	c.Status(200)
	if err := f.Write(c.Writer); err != nil {
		_ = c.Error(err)
	}
}

// prepare 读取模板并按请求参数生成最终的查询语句和绑定参数
func (m *SqlTemplateController) prepare(r *ctl.Controller) (*model.SqlTemplate, string, []any, bool) {
	id, ok := parseID(r, "模板")
	if !ok {
		return nil, "", nil, false
	}
	tpl, ok := m.find(r, id)
	if !ok {
		return nil, "", nil, false
	}
	var body model.SqlQueryRequest
	if len(bytes.TrimSpace(r.Data)) > 0 {
		dec := json.NewDecoder(bytes.NewReader(r.Data))
		dec.UseNumber()
		if err := dec.Decode(&body); err != nil {
			r.Failed(ctl.ParamError, "请求体格式错误")
			return nil, "", nil, false
		}
	}
	parsed, err := parseSQLTemplate(tpl.SQL)
	if err != nil {
		r.Failed(ctl.ParamError, err.Error())
		return nil, "", nil, false
	}
	values, err := normalizeSqlValues(tpl.Params, body.Params)
	if err != nil {
		r.Failed(ctl.ParamError, err.Error())
		return nil, "", nil, false
	}
	for _, p := range tpl.Params {
		if p.Type != model.SqlParamSelect {
			continue
		}
		var count int64
		ctl.Error(m.db.Model(&model.DictionaryDetail{}).
			Joins("JOIN dictionaries ON dictionaries.id = dictionary_details.dictionary_id").
			Where("dictionaries.type = ? AND dictionaries.enabled = ? AND dictionary_details.enabled = ? AND dictionary_details.value = ?",
				p.DictType, true, true, values[p.Name]).
			Count(&count).Error, 500)
		if count == 0 {
			r.Failed(ctl.ParamError, fmt.Sprintf("「%s」的取值不在字典中", p.Label))
			return nil, "", nil, false
		}
	}
	query, args, err := parsed.build(values)
	if err != nil {
		r.Failed(ctl.ParamError, err.Error())
		return nil, "", nil, false
	}
	return tpl, query, args, true
}

// run 在业务库的只读事务中执行查询并逐行回调；onRow 返回 errStopRows 表示提前结束且不算错误。
// 查询受 sql_export.timeout 限制
func (m *SqlTemplateController) run(ctx context.Context, query string, args []any,
	onColumns func([]*sql.ColumnType) error, onRow func([]any) error) error {
	sqlDB, err := m.biz.DB()
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(ctx, m.timeout)
	defer cancel()
	tx, err := sqlDB.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return err
	}
	defer tx.Rollback()
	rows, err := tx.QueryContext(ctx, query, args...)
	if err != nil {
		return err
	}
	defer rows.Close()
	cols, err := rows.ColumnTypes()
	if err != nil {
		return err
	}
	if err := onColumns(cols); err != nil {
		return err
	}
	values := make([]any, len(cols))
	dest := make([]any, len(cols))
	for i := range values {
		dest[i] = &values[i]
	}
	for rows.Next() {
		if err := rows.Scan(dest...); err != nil {
			return err
		}
		if err := onRow(values); err != nil {
			if errors.Is(err, errStopRows) {
				return nil
			}
			return err
		}
	}
	return rows.Err()
}

// queryError 把查询错误转为提示信息，无错误时返回空字符串
func (m *SqlTemplateController) queryError(err error) string {
	switch {
	case err == nil:
		return ""
	case errors.Is(err, context.DeadlineExceeded):
		return fmt.Sprintf("查询超时（超过 %s），请缩小查询范围", m.timeout)
	}
	return "SQL 执行失败：" + err.Error()
}

func (m *SqlTemplateController) find(r *ctl.Controller, id uint) (*model.SqlTemplate, bool) {
	tpl := new(model.SqlTemplate)
	err := m.db.First(tpl, id).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		r.Failed(ctl.NotFound, "模板不存在")
		return nil, false
	}
	ctl.Error(err, 500)
	return tpl, true
}

// bind 解析并校验模板，id 为 0 表示新增
func (m *SqlTemplateController) bind(r *ctl.Controller, id uint) (*model.SqlTemplate, bool) {
	tpl := new(model.SqlTemplate)
	if err := json.Unmarshal(r.Data, tpl); err != nil {
		r.Failed(ctl.ParamError, "请求体格式错误")
		return nil, false
	}
	tpl.ID = id
	tpl.Name = strings.TrimSpace(tpl.Name)
	tpl.SQL = strings.TrimSpace(tpl.SQL)
	tpl.Remark = strings.TrimSpace(tpl.Remark)
	var msg string
	switch {
	case tpl.Name == "":
		msg = "模板名称不能为空"
	case utf8.RuneCountInString(tpl.Name) > 64:
		msg = "模板名称不能超过64个字符"
	case tpl.SQL == "":
		msg = "SQL 不能为空"
	case len(tpl.SQL) > maxSqlLength:
		msg = fmt.Sprintf("SQL 不能超过%d个字节", maxSqlLength)
	case utf8.RuneCountInString(tpl.Remark) > 255:
		msg = "备注不能超过255个字符"
	}
	if msg != "" {
		r.Failed(ctl.ParamError, msg)
		return nil, false
	}
	parsed, err := parseSQLTemplate(tpl.SQL)
	if err != nil {
		r.Failed(ctl.ParamError, err.Error())
		return nil, false
	}
	if tpl.Params, err = checkSqlParams(parsed.names, tpl.Params); err != nil {
		r.Failed(ctl.ParamError, err.Error())
		return nil, false
	}
	if tpl.Columns, err = checkSqlColumns(tpl.Columns); err != nil {
		r.Failed(ctl.ParamError, err.Error())
		return nil, false
	}
	for _, p := range tpl.Params {
		if p.Type != model.SqlParamSelect {
			continue
		}
		var count int64
		ctl.Error(m.db.Model(&model.Dictionary{}).Where("type = ?", p.DictType).Count(&count).Error, 500)
		if count == 0 {
			r.Failed(ctl.ParamError, fmt.Sprintf("参数「%s」的字典「%s」不存在", p.Label, p.DictType))
			return nil, false
		}
	}
	var count int64
	ctl.Error(m.db.Model(&model.SqlTemplate{}).Where("name = ? AND id <> ?", tpl.Name, tpl.ID).Count(&count).Error, 500)
	if count > 0 {
		r.Failed(ctl.ParamError, fmt.Sprintf("模板名称「%s」已存在", tpl.Name))
		return nil, false
	}
	return tpl, true
}

// cellValue 把查询结果转为 xlsx 单元格和预览使用的值：超过 15 位的整数和 DECIMAL 写成文本，
// 以免 Excel 和 JavaScript 丢失精度；时间按 DATE 列或日期时间格式化
func cellValue(v any, dbType string) any {
	switch val := v.(type) {
	case nil:
		return nil
	case []byte:
		return textCell(string(val), dbType)
	case string:
		return textCell(val, dbType)
	case int64:
		if val > -1e15 && val < 1e15 {
			return val
		}
		return strconv.FormatInt(val, 10)
	case uint64:
		if val < 1e15 {
			return val
		}
		return strconv.FormatUint(val, 10)
	case float32:
		f, _ := strconv.ParseFloat(strconv.FormatFloat(float64(val), 'g', -1, 32), 64)
		return f
	case float64:
		if math.IsNaN(val) || math.IsInf(val, 0) {
			return strconv.FormatFloat(val, 'g', -1, 64)
		}
		return val
	case bool:
		return val
	case time.Time:
		if strings.EqualFold(dbType, "DATE") {
			return val.Format(time.DateOnly)
		}
		return val.Format(time.DateTime)
	}
	return fmt.Sprint(v)
}

func textCell(s, dbType string) any {
	if t := strings.ToUpper(dbType); t == "DECIMAL" || t == "NUMERIC" {
		digits := strings.TrimLeft(strings.NewReplacer("-", "", ".", "").Replace(s), "0")
		if len(digits) <= maxExcelDigits {
			if f, err := strconv.ParseFloat(s, 64); err == nil {
				return f
			}
		}
		return s
	}
	if utf8.RuneCountInString(s) > excelize.TotalCellChars {
		return string([]rune(s)[:excelize.TotalCellChars])
	}
	return s
}

// exportFilename 形如「模板名_20260927.xlsx」，去掉文件名中不允许的字符
func exportFilename(name string) string {
	name = strings.Map(func(r rune) rune {
		if strings.ContainsRune(`/\:*?"<>|`, r) || r < 0x20 {
			return '_'
		}
		return r
	}, name)
	return name + "_" + time.Now().Format("20060102") + ".xlsx"
}
