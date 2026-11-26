package workflow

import (
	"encoding/json"
	"fmt"
	"math"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode/utf8"
)

// 表单字段类型
const (
	FieldText      = "text"
	FieldTextarea  = "textarea"
	FieldNumber    = "number"
	FieldDate      = "date"
	FieldDateRange = "daterange"
	FieldSelect    = "select"
	FieldUser      = "user"
)

const (
	maxFormFields   = 30
	maxTextLen      = 200
	maxTextareaLen  = 5000
	maxSelectOption = 50
)

var identPattern = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]{0,31}$`)

// reservedNames 为表达式环境中的保留名称，表单字段和变量不能使用
var reservedNames = map[string]bool{"form": true, "vars": true, "initiator": true, "true": true, "false": true,
	"nil": true, "in": true, "not": true, "and": true, "or": true, "matches": true, "contains": true,
	"startsWith": true, "endsWith": true, "let": true, "if": true, "else": true}

type FormField struct {
	Key         string   `json:"key"`
	Label       string   `json:"label"`
	Type        string   `json:"type"`
	Required    bool     `json:"required"`
	Placeholder string   `json:"placeholder,omitempty"`
	Options     []string `json:"options,omitempty"`
	Multiple    bool     `json:"multiple,omitempty"`
	Min         *float64 `json:"min,omitempty"`
	Max         *float64 `json:"max,omitempty"`
	Precision   int      `json:"precision,omitempty"`
	// Half 为 true 时在表单中占半行
	Half bool `json:"half,omitempty"`
}

type FormSchema struct {
	Fields []FormField `json:"fields"`
}

func ParseForm(raw string) (*FormSchema, error) {
	f := &FormSchema{Fields: []FormField{}}
	if strings.TrimSpace(raw) == "" {
		return f, nil
	}
	if err := json.Unmarshal([]byte(raw), f); err != nil {
		return nil, bizErrf("表单格式错误：%w", err)
	}
	if f.Fields == nil {
		f.Fields = []FormField{}
	}
	return f, nil
}

// Check 校验表单设计本身
func (f *FormSchema) Check() error {
	if len(f.Fields) > maxFormFields {
		return bizErrf("表单字段不能超过%d个", maxFormFields)
	}
	seen := map[string]bool{}
	for i := range f.Fields {
		field := &f.Fields[i]
		field.Key = strings.TrimSpace(field.Key)
		field.Label = strings.TrimSpace(field.Label)
		label := field.Label
		if label == "" {
			return bizErrf("第%d个字段缺少名称", i+1)
		}
		switch {
		case !identPattern.MatchString(field.Key):
			return bizErrf("字段「%s」的标识只能包含字母、数字和下划线，且以字母开头", label)
		case reservedNames[field.Key]:
			return bizErrf("字段「%s」的标识「%s」是保留字，请换一个", label, field.Key)
		case seen[field.Key]:
			return bizErrf("字段标识「%s」重复", field.Key)
		case utf8.RuneCountInString(label) > 32:
			return bizErrf("字段「%s」的名称不能超过32个字符", label)
		}
		seen[field.Key] = true
		switch field.Type {
		case FieldText, FieldTextarea, FieldDate, FieldDateRange, FieldUser:
		case FieldNumber:
			if field.Min != nil && field.Max != nil && *field.Min > *field.Max {
				return bizErrf("字段「%s」的最小值不能大于最大值", label)
			}
			if field.Precision < 0 || field.Precision > 4 {
				return bizErrf("字段「%s」的小数位数应为0-4", label)
			}
		case FieldSelect:
			opts := make([]string, 0, len(field.Options))
			for _, o := range field.Options {
				if o = strings.TrimSpace(o); o != "" && !slices.Contains(opts, o) {
					opts = append(opts, o)
				}
			}
			if len(opts) == 0 {
				return bizErrf("下拉字段「%s」至少需要一个选项", label)
			}
			if len(opts) > maxSelectOption {
				return bizErrf("下拉字段「%s」的选项不能超过%d个", label, maxSelectOption)
			}
			field.Options = opts
		default:
			return bizErrf("字段「%s」的类型无效", label)
		}
	}
	return nil
}

// Normalize 按表单设计校验并清洗提交的数据，未定义的字段会被丢弃；userExists 用于校验人员字段
func (f *FormSchema) Normalize(data map[string]any, userExists func([]uint) bool) (map[string]any, error) {
	out := make(map[string]any, len(f.Fields))
	for _, field := range f.Fields {
		v, present := data[field.Key]
		if present && isEmpty(v) {
			present = false
		}
		if !present {
			if field.Required {
				return nil, bizErrf("请填写「%s」", field.Label)
			}
			continue
		}
		val, err := normalizeValue(field, v, userExists)
		if err != nil {
			return nil, err
		}
		out[field.Key] = val
	}
	return out, nil
}

func isEmpty(v any) bool {
	switch val := v.(type) {
	case nil:
		return true
	case string:
		return strings.TrimSpace(val) == ""
	case []any:
		return len(val) == 0
	}
	return false
}

func normalizeValue(field FormField, v any, userExists func([]uint) bool) (any, error) {
	label := field.Label
	switch field.Type {
	case FieldText, FieldTextarea:
		s, ok := v.(string)
		if !ok {
			return nil, bizErrf("「%s」应为文本", label)
		}
		s = strings.TrimSpace(s)
		limit := maxTextLen
		if field.Type == FieldTextarea {
			limit = maxTextareaLen
		}
		if utf8.RuneCountInString(s) > limit {
			return nil, bizErrf("「%s」不能超过%d个字符", label, limit)
		}
		return s, nil
	case FieldNumber:
		n, ok := toFloat(v)
		if !ok || math.IsNaN(n) || math.IsInf(n, 0) {
			return nil, bizErrf("「%s」应为数字", label)
		}
		if field.Min != nil && n < *field.Min {
			return nil, bizErrf("「%s」不能小于%s", label, formatNumber(*field.Min))
		}
		if field.Max != nil && n > *field.Max {
			return nil, bizErrf("「%s」不能大于%s", label, formatNumber(*field.Max))
		}
		scale := math.Pow10(field.Precision)
		return math.Round(n*scale) / scale, nil
	case FieldDate:
		s, ok := v.(string)
		if !ok || !validDate(s) {
			return nil, bizErrf("「%s」应为 YYYY-MM-DD 格式的日期", label)
		}
		return s, nil
	case FieldDateRange:
		arr, ok := v.([]any)
		if !ok || len(arr) != 2 {
			return nil, bizErrf("「%s」应包含开始和结束日期", label)
		}
		start, ok1 := arr[0].(string)
		end, ok2 := arr[1].(string)
		if !ok1 || !ok2 || !validDate(start) || !validDate(end) {
			return nil, bizErrf("「%s」应为 YYYY-MM-DD 格式的日期", label)
		}
		if start > end {
			return nil, bizErrf("「%s」的开始日期不能晚于结束日期", label)
		}
		return []any{start, end}, nil
	case FieldSelect:
		values, err := stringList(v, field.Multiple)
		if err != nil {
			return nil, bizErrf("「%s」%s", label, err.Error())
		}
		for _, s := range values {
			if !slices.Contains(field.Options, s) {
				return nil, bizErrf("「%s」的选项「%s」无效", label, s)
			}
		}
		if field.Multiple {
			return toAnyList(values), nil
		}
		return values[0], nil
	case FieldUser:
		ids, err := idList(v, field.Multiple)
		if err != nil {
			return nil, bizErrf("「%s」%s", label, err.Error())
		}
		if userExists != nil && !userExists(ids) {
			return nil, bizErrf("「%s」中的人员不存在", label)
		}
		if field.Multiple {
			out := make([]any, len(ids))
			for i, id := range ids {
				out[i] = float64(id)
			}
			return out, nil
		}
		return float64(ids[0]), nil
	}
	return nil, bizErrf("「%s」的类型无效", label)
}

func validDate(s string) bool {
	_, err := time.Parse(time.DateOnly, s)
	return err == nil
}

func toFloat(v any) (float64, bool) {
	switch n := v.(type) {
	case float64:
		return n, true
	case json.Number:
		f, err := n.Float64()
		return f, err == nil
	case int:
		return float64(n), true
	}
	return 0, false
}

func formatNumber(n float64) string {
	return fmt.Sprintf("%g", n)
}

func stringList(v any, multiple bool) ([]string, error) {
	if s, ok := v.(string); ok && !multiple {
		return []string{s}, nil
	}
	arr, ok := v.([]any)
	if !ok || !multiple || len(arr) == 0 {
		return nil, bizErrf("的取值无效")
	}
	out := make([]string, 0, len(arr))
	for _, item := range arr {
		s, ok := item.(string)
		if !ok {
			return nil, bizErrf("的取值无效")
		}
		if !slices.Contains(out, s) {
			out = append(out, s)
		}
	}
	return out, nil
}

func idList(v any, multiple bool) ([]uint, error) {
	var raw []any
	if arr, ok := v.([]any); ok {
		if !multiple && len(arr) != 1 {
			return nil, bizErrf("只能选择一人")
		}
		raw = arr
	} else {
		raw = []any{v}
	}
	out := make([]uint, 0, len(raw))
	for _, item := range raw {
		n, ok := toFloat(item)
		if !ok || n <= 0 || n != math.Trunc(n) || n > math.MaxUint32 {
			return nil, bizErrf("的人员无效")
		}
		if id := uint(n); !slices.Contains(out, id) {
			out = append(out, id)
		}
	}
	if len(out) == 0 {
		return nil, bizErrf("的人员无效")
	}
	return out, nil
}

func toAnyList(values []string) []any {
	out := make([]any, len(values))
	for i, v := range values {
		out[i] = v
	}
	return out
}

// sampleEnv 为校验表达式时使用的类型样例，使表达式在发布时就能发现字段名写错、类型不匹配等问题
func (f *FormSchema) sampleEnv() map[string]any {
	env := map[string]any{}
	for _, field := range f.Fields {
		switch field.Type {
		case FieldNumber:
			env[field.Key] = float64(0)
		case FieldDateRange:
			env[field.Key] = []any{}
		case FieldSelect:
			if field.Multiple {
				env[field.Key] = []any{}
			} else {
				env[field.Key] = ""
			}
		case FieldUser:
			if field.Multiple {
				env[field.Key] = []any{}
			} else {
				env[field.Key] = float64(0)
			}
		default:
			env[field.Key] = ""
		}
	}
	return env
}

// fieldLabel 返回字段名称，找不到时返回标识本身
func (f *FormSchema) fieldLabel(key string) string {
	for _, field := range f.Fields {
		if field.Key == key {
			return field.Label
		}
	}
	return key
}
