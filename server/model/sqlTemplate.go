package model

import "time"

// SQL 模板参数类型
const (
	SqlParamString   = "string"
	SqlParamNumber   = "number"
	SqlParamDate     = "date"     // 2006-01-02
	SqlParamDatetime = "datetime" // 2006-01-02 15:04:05
	SqlParamSelect   = "select"   // 取值来自 DictType 指定字典的启用字典项
	SqlParamList     = "list"     // 多个值，用于 IN ({{name}})
)

// SqlTemplate 为数据导出用的 SQL 模板，SQL 中的 {{name}} 占位符与 Params 一一对应，
// 执行时替换为 ? 绑定参数，在业务库（BizDb）的只读事务中执行
type SqlTemplate struct {
	ID     uint       `json:"id" gorm:"primaryKey"`
	Name   string     `json:"name" gorm:"uniqueIndex"`
	SQL    string     `json:"sql" gorm:"column:sql"`
	Params []SqlParam `json:"params" gorm:"serializer:json"`
	// Columns 为导出时的列名，未配置的字段沿用查询结果中的字段名
	Columns   []SqlColumn `json:"columns" gorm:"serializer:json"`
	Remark    string      `json:"remark"`
	CreatedBy uint        `json:"createdBy" gorm:"index"`
	UpdatedAt time.Time   `json:"updatedAt"`
}

type SqlParam struct {
	Name     string `json:"name"`
	Label    string `json:"label"`
	Type     string `json:"type"`
	DictType string `json:"dictType,omitempty"` // 仅 Type 为 select 时有效
	Sort     int    `json:"sort"`
}

// SqlColumn 把查询结果中的字段（Field，忽略大小写）显示为 Title
type SqlColumn struct {
	Field string `json:"field"`
	Title string `json:"title"`
}

// SqlColumnsRequest 为识别结果字段的请求体，Params 只用到 Name 和 Type
type SqlColumnsRequest struct {
	SQL    string     `json:"sql"`
	Params []SqlParam `json:"params"`
}

// SqlQueryRequest 为预览、导出的请求体，Params 以参数名为键，list 类型的值为数组
type SqlQueryRequest struct {
	Params map[string]any `json:"params"`
}

// SqlPreview 为预览结果，Rows 中每行与 Columns 一一对应
type SqlPreview struct {
	Columns []string `json:"columns"`
	Rows    [][]any  `json:"rows"`
}
