package knowledge

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/url"
	"regexp"
	"slices"
	"sort"
	"strings"
	"time"
	"unicode/utf8"

	"go.yaml.in/yaml/v3"

	"github.com/wike2019/server/model"
)

const (
	maxTitleRunes    = 200
	maxAuthorRunes   = 64
	maxTags          = 20
	maxTagRunes      = 32
	maxCategoryRunes = 64
	maxSummaryRunes  = 500
	maxSourceURLLen  = 512
	maxAppliesRunes  = 64
	maxCustomFields  = 20
	maxCustomKeyLen  = 32
	maxCustomValue   = 200
)

var customKeyPattern = regexp.MustCompile(`^[A-Za-z0-9_]+$`)

// metaAliases 把 front matter 中的常见写法映射到固定字段
var metaAliases = map[string]string{
	"title":          "title",
	"author":         "author",
	"tags":           "tags",
	"tag":            "tags",
	"keywords":       "tags",
	"category":       "category",
	"categories":     "category",
	"summary":        "summary",
	"description":    "summary",
	"source_url":     "source_url",
	"sourceurl":      "source_url",
	"source":         "source_url",
	"url":            "source_url",
	"applies_to":     "applies_to",
	"appliesto":      "applies_to",
	"version":        "applies_to",
	"effective_date": "effective_date",
	"effectivedate":  "effective_date",
	"date":           "effective_date",
}

// splitFrontMatter 拆出开头 --- 包裹的 YAML，body 为其后的正文；没有 front matter 时 raw 为 nil
func splitFrontMatter(text string) (raw []byte, body string, bodyLine int) {
	if !strings.HasPrefix(text, "---\n") {
		return nil, text, 0
	}
	rest := text[4:]
	lines := 1
	for pos := 0; pos <= len(rest); {
		end := strings.IndexByte(rest[pos:], '\n')
		var line string
		if end < 0 {
			line = rest[pos:]
		} else {
			line = rest[pos : pos+end]
		}
		lines++
		if line == "---" || line == "..." {
			if end < 0 {
				return []byte(rest[:pos]), "", lines
			}
			return []byte(rest[:pos]), rest[pos+end+1:], lines
		}
		if end < 0 {
			break
		}
		pos += end + 1
	}
	return nil, text, 0
}

// parseFrontMatter 解析 YAML 为元数据，无法识别的字段写入 warnings
func parseFrontMatter(raw []byte) (model.KbMetadata, []string, error) {
	meta := model.KbMetadata{}
	if len(bytes.TrimSpace(raw)) == 0 {
		return meta, nil, nil
	}
	var values map[string]any
	if err := yaml.Unmarshal(raw, &values); err != nil {
		return meta, nil, fmt.Errorf("front matter 不是合法的 YAML：%v", err)
	}
	var warnings []string
	keys := make([]string, 0, len(values))
	for k := range values {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, key := range keys {
		value := values[key]
		field, fixed := metaAliases[strings.ToLower(strings.ReplaceAll(strings.TrimSpace(key), "-", "_"))]
		if !fixed {
			if !customKeyPattern.MatchString(key) || len(key) > maxCustomKeyLen {
				warnings = append(warnings, fmt.Sprintf("front matter 字段 %q 名称不合法（只能是字母、数字、下划线，最长%d个字符），已忽略", key, maxCustomKeyLen))
				continue
			}
			if meta.Custom == nil {
				meta.Custom = map[string]string{}
			}
			meta.Custom[key] = scalarString(value)
			continue
		}
		switch field {
		case "tags":
			meta.Tags = append(meta.Tags, stringList(value)...)
		case "category":
			if list := stringList(value); len(list) > 0 {
				meta.Category = list[0]
			}
		case "title":
			meta.Title = scalarString(value)
		case "author":
			meta.Author = scalarString(value)
		case "summary":
			meta.Summary = scalarString(value)
		case "source_url":
			meta.SourceURL = scalarString(value)
		case "applies_to":
			meta.AppliesTo = scalarString(value)
		case "effective_date":
			meta.EffectiveDate = dateString(value)
		}
	}
	return meta, warnings, nil
}

func scalarString(v any) string {
	switch x := v.(type) {
	case nil:
		return ""
	case string:
		return x
	case time.Time:
		return x.Format(time.DateOnly)
	case []any:
		return strings.Join(stringList(x), ", ")
	case map[string]any:
		data, _ := json.Marshal(x)
		return string(data)
	default:
		return fmt.Sprint(x)
	}
}

// stringList 接受 YAML 列表，或以逗号、顿号分隔的字符串
func stringList(v any) []string {
	var out []string
	switch x := v.(type) {
	case []any:
		for _, item := range x {
			if s := strings.TrimSpace(scalarString(item)); s != "" {
				out = append(out, s)
			}
		}
	case string:
		for _, s := range strings.FieldsFunc(x, func(r rune) bool { return r == ',' || r == '，' || r == '、' }) {
			if s = strings.TrimSpace(s); s != "" {
				out = append(out, s)
			}
		}
	case nil:
	default:
		out = append(out, scalarString(x))
	}
	return out
}

func dateString(v any) string {
	if t, ok := v.(time.Time); ok {
		return t.Format(time.DateOnly)
	}
	return scalarString(v)
}

// oneLine 合并空白并去掉换行，避免元数据在提示词中伪造新的段落
func oneLine(s string) string {
	return strings.Join(strings.Fields(s), " ")
}

// NormalizeMetadata 规范化元数据，返回各字段的校验错误；错误为空表示合法
func NormalizeMetadata(meta *model.KbMetadata) map[string]string {
	errs := map[string]string{}
	meta.Title = oneLine(meta.Title)
	meta.Author = oneLine(meta.Author)
	meta.Category = oneLine(meta.Category)
	meta.Summary = oneLine(meta.Summary)
	meta.SourceURL = strings.TrimSpace(meta.SourceURL)
	meta.AppliesTo = oneLine(meta.AppliesTo)
	meta.EffectiveDate = strings.TrimSpace(meta.EffectiveDate)

	checkLen := func(field, value string, max int, label string) {
		if utf8.RuneCountInString(value) > max {
			errs[field] = fmt.Sprintf("%s不能超过%d个字符", label, max)
		}
	}
	checkLen("title", meta.Title, maxTitleRunes, "标题")
	checkLen("author", meta.Author, maxAuthorRunes, "作者")
	checkLen("category", meta.Category, maxCategoryRunes, "分类")
	checkLen("summary", meta.Summary, maxSummaryRunes, "摘要")
	checkLen("appliesTo", meta.AppliesTo, maxAppliesRunes, "适用版本")

	tags := make([]string, 0, len(meta.Tags))
	for _, tag := range meta.Tags {
		tag = oneLine(tag)
		if tag == "" || slices.ContainsFunc(tags, func(t string) bool { return strings.EqualFold(t, tag) }) {
			continue
		}
		if utf8.RuneCountInString(tag) > maxTagRunes {
			errs["tags"] = fmt.Sprintf("每个标签不能超过%d个字符", maxTagRunes)
		}
		tags = append(tags, tag)
	}
	if len(tags) > maxTags {
		errs["tags"] = fmt.Sprintf("标签不能超过%d个", maxTags)
	}
	meta.Tags = tags

	if meta.SourceURL != "" {
		u, err := url.Parse(meta.SourceURL)
		if len(meta.SourceURL) > maxSourceURLLen || err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
			errs["sourceUrl"] = "来源链接需为 http:// 或 https:// 开头的地址"
		}
	}
	if meta.EffectiveDate != "" {
		if _, err := time.Parse(time.DateOnly, meta.EffectiveDate); err != nil {
			errs["effectiveDate"] = "生效日期格式需为 YYYY-MM-DD"
		}
	}

	if len(meta.Custom) == 0 {
		meta.Custom = nil
	} else {
		custom := make(map[string]string, len(meta.Custom))
		for k, v := range meta.Custom {
			k = strings.TrimSpace(k)
			v = oneLine(v)
			switch {
			case !customKeyPattern.MatchString(k) || len(k) > maxCustomKeyLen:
				errs["custom"] = fmt.Sprintf("自定义字段名只能是字母、数字、下划线，最长%d个字符", maxCustomKeyLen)
			case utf8.RuneCountInString(v) > maxCustomValue:
				errs["custom"] = fmt.Sprintf("自定义字段 %s 的值不能超过%d个字符", k, maxCustomValue)
			}
			custom[k] = v
		}
		if len(custom) > maxCustomFields {
			errs["custom"] = fmt.Sprintf("自定义字段不能超过%d个", maxCustomFields)
		}
		meta.Custom = custom
	}
	return errs
}

// inheritMetadata 用旧版本的值补齐新版本中没有写的字段；标题每次重新推断，不沿用
func inheritMetadata(meta *model.KbMetadata, old model.KbMetadata) {
	if meta.Author == "" {
		meta.Author = old.Author
	}
	if len(meta.Tags) == 0 {
		meta.Tags = old.Tags
	}
	if meta.Category == "" {
		meta.Category = old.Category
	}
	if meta.Summary == "" {
		meta.Summary = old.Summary
	}
	if meta.SourceURL == "" {
		meta.SourceURL = old.SourceURL
	}
	if meta.AppliesTo == "" {
		meta.AppliesTo = old.AppliesTo
	}
	if meta.EffectiveDate == "" {
		meta.EffectiveDate = old.EffectiveDate
	}
	for k, v := range old.Custom {
		if _, ok := meta.Custom[k]; !ok {
			if meta.Custom == nil {
				meta.Custom = map[string]string{}
			}
			meta.Custom[k] = v
		}
	}
}

// metaHash 只由规范化后的元数据决定，json 编码 map 时键已排序
func metaHash(meta model.KbMetadata) string {
	if meta.Tags == nil {
		meta.Tags = []string{}
	}
	data, _ := json.Marshal(meta)
	return sha256Hex(data)
}

// dateNumber 把 YYYY-MM-DD 转为 YYYYMMDD，便于在 Milvus 中比较；空值为 0
func dateNumber(date string) int64 {
	t, err := time.Parse(time.DateOnly, date)
	if err != nil {
		return 0
	}
	return int64(t.Year()*10000 + int(t.Month())*100 + t.Day())
}
