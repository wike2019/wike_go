package controller

import (
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/wike2019/server/model"
)

const (
	maxListValues = 1000
	maxSqlColumns = 500
)

var (
	placeholderNamePattern = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9_]{0,63}$`)
	// embeddedPlaceholder 用于发现写在引号或注释里、不会被替换的占位符
	embeddedPlaceholder = regexp.MustCompile(`\{\{\s*[A-Za-z][A-Za-z0-9_]*\s*\}\}`)
	numberPattern       = regexp.MustCompile(`^-?\d+(\.\d+)?$`)

	errMultiStatement = errors.New("SQL 只能包含一条语句")
	errNotSelect      = errors.New("只支持以 SELECT 或 WITH 开头的查询语句")
)

// deniedSQLWords 均为 MySQL 保留字，不加反引号无法用作标识符，出现即说明语句不是单纯的查询
var deniedSQLWords = map[string]bool{
	"INTO": true, "INSERT": true, "UPDATE": true, "DELETE": true, "DROP": true, "ALTER": true,
	"CREATE": true, "GRANT": true, "REVOKE": true, "CALL": true,
}

var sqlParamTypes = map[string]bool{
	model.SqlParamString: true, model.SqlParamNumber: true, model.SqlParamDate: true,
	model.SqlParamDatetime: true, model.SqlParamSelect: true, model.SqlParamList: true,
}

// parsedSQL 为拆分后的 SQL 模板，parts 中 param 非空的片段是占位符
type parsedSQL struct {
	parts []sqlPart
	names []string // 去重后按首次出现的顺序排列
}

type sqlPart struct {
	text  string
	param string
}

// parseSQLTemplate 按 MySQL 词法跳过字符串、带引号的标识符和注释，提取 {{name}} 占位符，
// 并限制为以 SELECT 或 WITH 开头的单条查询；末尾的分号会被去掉
func parseSQLTemplate(src string) (*parsedSQL, error) {
	p := &parsedSQL{}
	seen := make(map[string]bool)
	var buf strings.Builder
	flush := func() {
		if buf.Len() > 0 {
			p.parts = append(p.parts, sqlPart{text: buf.String()})
			buf.Reset()
		}
	}
	firstWord := ""
	ended := false
	n := len(src)
	for i := 0; i < n; {
		ch := src[i]
		switch {
		case ch == '\'' || ch == '"' || ch == '`':
			end := skipQuoted(src, i)
			if end < 0 {
				return nil, errors.New("SQL 中的引号未闭合")
			}
			if embeddedPlaceholder.MatchString(src[i:end]) {
				return nil, errors.New("占位符不要加引号，参数会按类型自动绑定")
			}
			if ended {
				return nil, errMultiStatement
			}
			buf.WriteString(src[i:end])
			i = end
		case ch == '#' || strings.HasPrefix(src[i:], "--") && (i+2 == n || isSQLSpace(src[i+2])):
			end := strings.IndexByte(src[i:], '\n')
			if end < 0 {
				end = n
			} else {
				end += i
			}
			if embeddedPlaceholder.MatchString(src[i:end]) {
				return nil, errors.New("占位符不能写在注释里")
			}
			buf.WriteString(src[i:end])
			i = end
		case strings.HasPrefix(src[i:], "/*"):
			if strings.HasPrefix(src[i:], "/*!") {
				return nil, errors.New("不支持 /*! */ 形式的注释")
			}
			end := strings.Index(src[i+2:], "*/")
			if end < 0 {
				return nil, errors.New("SQL 中的注释未闭合")
			}
			end += i + 4
			if embeddedPlaceholder.MatchString(src[i:end]) {
				return nil, errors.New("占位符不能写在注释里")
			}
			buf.WriteString(src[i:end])
			i = end
		case strings.HasPrefix(src[i:], "{{"):
			end := strings.Index(src[i:], "}}")
			if end < 0 {
				return nil, errors.New("占位符 {{ 未闭合")
			}
			name := strings.TrimSpace(src[i+2 : i+end])
			if !placeholderNamePattern.MatchString(name) {
				return nil, fmt.Errorf("占位符「%s」无效，参数名需以英文字母开头，仅包含字母、数字和下划线", name)
			}
			if ended {
				return nil, errMultiStatement
			}
			if firstWord == "" {
				return nil, errNotSelect
			}
			flush()
			p.parts = append(p.parts, sqlPart{param: name})
			if !seen[name] {
				seen[name] = true
				p.names = append(p.names, name)
			}
			i += end + 2
		case ch == '?':
			return nil, errors.New("请使用 {{参数名}} 作为占位符，不要直接写 ?")
		case ch == ';':
			ended = true
			i++
		case isSQLWordStart(ch):
			j := i + 1
			for j < n && (isSQLWordStart(src[j]) || src[j] >= '0' && src[j] <= '9') {
				j++
			}
			if ended {
				return nil, errMultiStatement
			}
			word := strings.ToUpper(src[i:j])
			if firstWord == "" {
				firstWord = word
				if word != "SELECT" && word != "WITH" {
					return nil, errNotSelect
				}
			}
			if deniedSQLWords[word] {
				return nil, fmt.Errorf("SQL 只能用于查询，不允许使用 %s", word)
			}
			buf.WriteString(src[i:j])
			i = j
		default:
			if ended && !isSQLSpace(ch) {
				return nil, errMultiStatement
			}
			buf.WriteByte(ch)
			i++
		}
	}
	flush()
	if firstWord == "" {
		return nil, errNotSelect
	}
	return p, nil
}

// skipQuoted 返回从 start 处引号开始的字符串或标识符结束后的下标，未闭合时返回 -1；
// 连续两个引号视为转义，反引号以外的引号内反斜杠转义下一个字符
func skipQuoted(src string, start int) int {
	q := src[start]
	for j := start + 1; j < len(src); j++ {
		switch src[j] {
		case '\\':
			if q != '`' {
				j++
			}
		case q:
			if j+1 < len(src) && src[j+1] == q {
				j++
				continue
			}
			return j + 1
		}
	}
	return -1
}

func isSQLSpace(ch byte) bool {
	return ch == ' ' || ch == '\t' || ch == '\n' || ch == '\r' || ch == '\f' || ch == '\v'
}

// isSQLWordStart 中的非 ASCII 字节对应 MySQL 允许的 Unicode 标识符
func isSQLWordStart(ch byte) bool {
	return ch >= 'a' && ch <= 'z' || ch >= 'A' && ch <= 'Z' || ch == '_' || ch == '$' || ch >= 0x80
}

// build 把占位符替换为 ?，list 类型展开为多个 ?；values 须由 normalizeSqlValues 生成
func (p *parsedSQL) build(values map[string]any) (string, []any, error) {
	var sb strings.Builder
	args := []any{}
	for _, part := range p.parts {
		if part.param == "" {
			sb.WriteString(part.text)
			continue
		}
		v, ok := values[part.param]
		if !ok {
			return "", nil, fmt.Errorf("缺少参数「%s」", part.param)
		}
		if list, ok := v.([]any); ok {
			for i, item := range list {
				if i > 0 {
					sb.WriteString(", ")
				}
				sb.WriteByte('?')
				args = append(args, item)
			}
			continue
		}
		sb.WriteByte('?')
		args = append(args, v)
	}
	return strings.TrimSpace(sb.String()), args, nil
}

// checkSqlParams 规整参数配置并校验其与 SQL 中的占位符一一对应；select 类型的字典是否存在由调用方校验
func checkSqlParams(names []string, params []model.SqlParam) ([]model.SqlParam, error) {
	inSQL := make(map[string]bool, len(names))
	for _, name := range names {
		inSQL[name] = true
	}
	configured := make(map[string]bool, len(params))
	out := make([]model.SqlParam, 0, len(params))
	for _, p := range params {
		p.Name = strings.TrimSpace(p.Name)
		p.Label = strings.TrimSpace(p.Label)
		p.DictType = strings.TrimSpace(p.DictType)
		switch {
		case !inSQL[p.Name]:
			return nil, fmt.Errorf("参数「%s」在 SQL 中不存在", p.Name)
		case configured[p.Name]:
			return nil, fmt.Errorf("参数「%s」重复", p.Name)
		case !sqlParamTypes[p.Type]:
			return nil, fmt.Errorf("参数「%s」的类型无效", p.Name)
		}
		configured[p.Name] = true
		if p.Label == "" {
			p.Label = p.Name
		}
		if utf8.RuneCountInString(p.Label) > 32 {
			return nil, fmt.Errorf("参数「%s」的名称不能超过32个字符", p.Name)
		}
		if p.Type != model.SqlParamSelect {
			p.DictType = ""
		} else if !dictTypePattern.MatchString(p.DictType) {
			return nil, fmt.Errorf("参数「%s」需选择字典", p.Label)
		}
		out = append(out, p)
	}
	for _, name := range names {
		if !configured[name] {
			return nil, fmt.Errorf("缺少参数「%s」的配置", name)
		}
	}
	return out, nil
}

// checkSqlColumns 规整列名配置：去掉字段名和列名都为空的行，字段名忽略大小写不可重复
func checkSqlColumns(columns []model.SqlColumn) ([]model.SqlColumn, error) {
	if len(columns) > maxSqlColumns {
		return nil, fmt.Errorf("列名配置不能超过%d个", maxSqlColumns)
	}
	seen := make(map[string]bool, len(columns))
	out := make([]model.SqlColumn, 0, len(columns))
	for _, col := range columns {
		col.Field = strings.TrimSpace(col.Field)
		col.Title = strings.TrimSpace(col.Title)
		key := strings.ToLower(col.Field)
		switch {
		case col.Field == "" && col.Title == "":
			continue
		case col.Field == "":
			return nil, fmt.Errorf("请填写列名「%s」对应的字段名", col.Title)
		case col.Title == "":
			return nil, fmt.Errorf("请填写字段「%s」的列名", col.Field)
		case utf8.RuneCountInString(col.Field) > 64:
			return nil, fmt.Errorf("字段名「%s」不能超过64个字符", col.Field)
		case utf8.RuneCountInString(col.Title) > 64:
			return nil, fmt.Errorf("字段「%s」的列名不能超过64个字符", col.Field)
		case seen[key]:
			return nil, fmt.Errorf("字段「%s」的列名重复配置", col.Field)
		}
		seen[key] = true
		out = append(out, col)
	}
	return out, nil
}

// columnTitle 返回按列名配置把字段名转为列名的函数，字段名忽略大小写，未配置时返回原字段名
func columnTitle(columns []model.SqlColumn) func(string) string {
	titles := make(map[string]string, len(columns))
	for _, col := range columns {
		titles[strings.ToLower(col.Field)] = col.Title
	}
	return func(field string) string {
		if title, ok := titles[strings.ToLower(field)]; ok {
			return title
		}
		return field
	}
}

// normalizeSqlValues 按参数类型校验并规整取值，所有参数均必填；select 的取值是否在字典内由调用方校验。
// list 类型的结果为 []any，number 类型的整数转为 int64 以便用于 LIMIT，其余均为字符串
func normalizeSqlValues(params []model.SqlParam, raw map[string]any) (map[string]any, error) {
	out := make(map[string]any, len(params))
	for _, p := range params {
		label := p.Label
		if label == "" {
			label = p.Name
		}
		v := raw[p.Name]
		if p.Type == model.SqlParamList {
			items, _ := v.([]any)
			if len(items) == 0 {
				return nil, fmt.Errorf("请填写「%s」", label)
			}
			if len(items) > maxListValues {
				return nil, fmt.Errorf("「%s」最多 %d 个值", label, maxListValues)
			}
			list := make([]any, 0, len(items))
			for _, item := range items {
				s, ok := scalarString(item)
				if !ok || s == "" {
					return nil, fmt.Errorf("「%s」包含无效的值", label)
				}
				list = append(list, s)
			}
			out[p.Name] = list
			continue
		}
		s, ok := scalarString(v)
		if !ok || s == "" {
			return nil, fmt.Errorf("请填写「%s」", label)
		}
		switch p.Type {
		case model.SqlParamNumber:
			if !numberPattern.MatchString(s) {
				return nil, fmt.Errorf("「%s」必须是数字", label)
			}
			if i, err := strconv.ParseInt(s, 10, 64); err == nil {
				out[p.Name] = i
				continue
			}
		case model.SqlParamDate:
			if _, err := time.Parse(time.DateOnly, s); err != nil {
				return nil, fmt.Errorf("「%s」的日期格式应为 YYYY-MM-DD", label)
			}
		case model.SqlParamDatetime:
			if _, err := time.Parse(time.DateTime, s); err != nil {
				return nil, fmt.Errorf("「%s」的时间格式应为 YYYY-MM-DD HH:mm:ss", label)
			}
		}
		out[p.Name] = s
	}
	return out, nil
}

// scalarString 把 JSON 中的字符串或数字转为去除首尾空白的字符串
func scalarString(v any) (string, bool) {
	switch val := v.(type) {
	case string:
		return strings.TrimSpace(val), true
	case json.Number:
		return val.String(), true
	case float64:
		return strconv.FormatFloat(val, 'f', -1, 64), true
	}
	return "", false
}
