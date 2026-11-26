package controller

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"

	"github.com/wike2019/server/model"
)

func TestParseSQLTemplate(t *testing.T) {
	tests := []struct {
		name    string
		sql     string
		names   []string
		query   string
		wantErr string
	}{
		{name: "placeholders", sql: "SELECT * FROM t WHERE a >= {{start}} AND b = {{ status }} AND c < {{start}};",
			names: []string{"start", "status"}, query: "SELECT * FROM t WHERE a >= ? AND b = ? AND c < ?"},
		{name: "with and comments", sql: "-- 统计\nWITH x AS (SELECT 1 AS n) /* c */ SELECT n FROM x # end",
			query: "-- 统计\nWITH x AS (SELECT 1 AS n) /* c */ SELECT n FROM x # end"},
		{name: "parenthesized", sql: "(SELECT 1) UNION (SELECT {{a}})", names: []string{"a"}, query: "(SELECT 1) UNION (SELECT ?)"},
		{name: "quoted text kept", sql: `SELECT 'a;b?' , "x\"y", ` + "`c``d`" + ` FROM t WHERE e = 'it''s'`,
			query: `SELECT 'a;b?' , "x\"y", ` + "`c``d`" + ` FROM t WHERE e = 'it''s'`},
		{name: "unicode identifier", sql: "SELECT 名称 FROM 表 WHERE 编号 = {{id}}", names: []string{"id"}, query: "SELECT 名称 FROM 表 WHERE 编号 = ?"},
		{name: "trailing comment after semicolon", sql: "SELECT 1; -- done", query: "SELECT 1 -- done"},
		{name: "empty", sql: "  ", wantErr: "SELECT 或 WITH"},
		{name: "not select", sql: "SHOW TABLES", wantErr: "SELECT 或 WITH"},
		{name: "placeholder first", sql: "{{a}} SELECT 1", wantErr: "SELECT 或 WITH"},
		{name: "update", sql: "UPDATE t SET a = 1", wantErr: "SELECT 或 WITH"},
		{name: "with delete", sql: "WITH x AS (SELECT 1) DELETE FROM t", wantErr: "不允许使用 DELETE"},
		{name: "into outfile", sql: "SELECT * FROM t INTO OUTFILE '/tmp/x'", wantErr: "不允许使用 INTO"},
		{name: "multi statement", sql: "SELECT 1; DROP TABLE t", wantErr: "一条语句"},
		{name: "multi statement symbol", sql: "SELECT 1; (SELECT 2)", wantErr: "一条语句"},
		{name: "quoted placeholder", sql: "SELECT * FROM t WHERE a = '{{a}}'", wantErr: "不要加引号"},
		{name: "commented placeholder", sql: "SELECT 1 -- {{a}}", wantErr: "注释"},
		{name: "block commented placeholder", sql: "SELECT 1 /* {{a}} */", wantErr: "注释"},
		{name: "executable comment", sql: "SELECT 1 /*!50000 , 2 */", wantErr: "/*!"},
		{name: "unclosed quote", sql: "SELECT 'a", wantErr: "引号未闭合"},
		{name: "unclosed comment", sql: "SELECT 1 /* a", wantErr: "注释未闭合"},
		{name: "unclosed placeholder", sql: "SELECT {{a", wantErr: "未闭合"},
		{name: "invalid name", sql: "SELECT {{1a}}", wantErr: "无效"},
		{name: "raw question mark", sql: "SELECT * FROM t WHERE a = ?", wantErr: "不要直接写 ?"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			p, err := parseSQLTemplate(tt.sql)
			if tt.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
					t.Fatalf("err = %v, want contains %q", err, tt.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(p.names, tt.names) {
				t.Fatalf("names = %v, want %v", p.names, tt.names)
			}
			values := map[string]any{}
			for _, name := range p.names {
				values[name] = "v"
			}
			query, _, err := p.build(values)
			if err != nil || query != tt.query {
				t.Fatalf("query = %q, err = %v, want %q", query, err, tt.query)
			}
		})
	}
}

func TestBuildExpandsList(t *testing.T) {
	p, err := parseSQLTemplate("SELECT * FROM t WHERE id IN ({{ids}}) AND a = {{a}} AND b = {{a}} LIMIT {{n}}")
	if err != nil {
		t.Fatal(err)
	}
	query, args, err := p.build(map[string]any{"ids": []any{"1", "2", "3"}, "a": "x", "n": int64(10)})
	if err != nil {
		t.Fatal(err)
	}
	if query != "SELECT * FROM t WHERE id IN (?, ?, ?) AND a = ? AND b = ? LIMIT ?" {
		t.Fatalf("query = %q", query)
	}
	if !reflect.DeepEqual(args, []any{"1", "2", "3", "x", "x", int64(10)}) {
		t.Fatalf("args = %v", args)
	}
	if _, _, err := p.build(map[string]any{"ids": []any{"1"}}); err == nil || !strings.Contains(err.Error(), "缺少参数") {
		t.Fatalf("missing value err = %v", err)
	}
}

func TestCheckSqlParams(t *testing.T) {
	names := []string{"start", "status"}
	params, err := checkSqlParams(names, []model.SqlParam{
		{Name: " start ", Label: " ", Type: "date", DictType: "ignored"},
		{Name: "status", Label: "状态", Type: "select", DictType: "order_status", Sort: 2},
	})
	if err != nil {
		t.Fatal(err)
	}
	want := []model.SqlParam{
		{Name: "start", Label: "start", Type: "date"},
		{Name: "status", Label: "状态", Type: "select", DictType: "order_status", Sort: 2},
	}
	if !reflect.DeepEqual(params, want) {
		t.Fatalf("params = %+v", params)
	}

	for _, tt := range []struct {
		params  []model.SqlParam
		wantErr string
	}{
		{[]model.SqlParam{{Name: "start", Type: "date"}}, "缺少参数「status」"},
		{[]model.SqlParam{{Name: "start", Type: "date"}, {Name: "status", Type: "string"}, {Name: "x", Type: "string"}}, "「x」在 SQL 中不存在"},
		{[]model.SqlParam{{Name: "start", Type: "date"}, {Name: "start", Type: "date"}}, "重复"},
		{[]model.SqlParam{{Name: "start", Type: "bad"}, {Name: "status", Type: "string"}}, "类型无效"},
		{[]model.SqlParam{{Name: "start", Type: "date"}, {Name: "status", Label: "状态", Type: "select"}}, "「状态」需选择字典"},
		{[]model.SqlParam{{Name: "start", Type: "date", Label: strings.Repeat("长", 33)}, {Name: "status", Type: "string"}}, "32"},
	} {
		if _, err := checkSqlParams(names, tt.params); err == nil || !strings.Contains(err.Error(), tt.wantErr) {
			t.Fatalf("params %+v err = %v, want contains %q", tt.params, err, tt.wantErr)
		}
	}
}

func TestCheckSqlColumns(t *testing.T) {
	columns, err := checkSqlColumns([]model.SqlColumn{{Field: " no ", Title: " 单号 "}, {}, {Field: "Amount", Title: "金额"}})
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(columns, []model.SqlColumn{{Field: "no", Title: "单号"}, {Field: "Amount", Title: "金额"}}) {
		t.Fatalf("columns = %+v", columns)
	}
	title := columnTitle(columns)
	if title("no") != "单号" || title("amount") != "金额" || title("created") != "created" {
		t.Fatalf("titles = %q %q %q", title("no"), title("amount"), title("created"))
	}

	for _, tt := range []struct {
		columns []model.SqlColumn
		wantErr string
	}{
		{[]model.SqlColumn{{Title: "单号"}}, "请填写列名「单号」对应的字段名"},
		{[]model.SqlColumn{{Field: "no"}}, "请填写字段「no」的列名"},
		{[]model.SqlColumn{{Field: "no", Title: "a"}, {Field: "NO", Title: "b"}}, "重复"},
		{[]model.SqlColumn{{Field: "no", Title: strings.Repeat("长", 65)}}, "64"},
		{make([]model.SqlColumn, maxSqlColumns+1), "不能超过"},
	} {
		if _, err := checkSqlColumns(tt.columns); err == nil || !strings.Contains(err.Error(), tt.wantErr) {
			t.Fatalf("columns %d err = %v, want contains %q", len(tt.columns), err, tt.wantErr)
		}
	}
}

func TestNormalizeSqlValues(t *testing.T) {
	params := []model.SqlParam{
		{Name: "s", Label: "文本", Type: "string"},
		{Name: "i", Label: "整数", Type: "number"},
		{Name: "f", Label: "小数", Type: "number"},
		{Name: "d", Label: "日期", Type: "date"},
		{Name: "dt", Label: "时间", Type: "datetime"},
		{Name: "sel", Label: "状态", Type: "select", DictType: "status"},
		{Name: "ids", Label: "编号", Type: "list"},
	}
	var raw map[string]any
	dec := json.NewDecoder(strings.NewReader(`{"s":" a ","i":10,"f":"12.50","d":"2026-09-27","dt":"2026-09-27 08:00:00","sel":"1","ids":[1," 2 "]}`))
	dec.UseNumber()
	if err := dec.Decode(&raw); err != nil {
		t.Fatal(err)
	}
	values, err := normalizeSqlValues(params, raw)
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]any{"s": "a", "i": int64(10), "f": "12.50", "d": "2026-09-27", "dt": "2026-09-27 08:00:00",
		"sel": "1", "ids": []any{"1", "2"}}
	if !reflect.DeepEqual(values, want) {
		t.Fatalf("values = %#v", values)
	}

	tooMany := make([]any, maxListValues+1)
	for i := range tooMany {
		tooMany[i] = "x"
	}
	for _, tt := range []struct {
		param   model.SqlParam
		value   any
		wantErr string
	}{
		{model.SqlParam{Name: "a", Label: "文本", Type: "string"}, nil, "请填写「文本」"},
		{model.SqlParam{Name: "a", Type: "string"}, "  ", "请填写「a」"},
		{model.SqlParam{Name: "a", Label: "数字", Type: "number"}, "1e5", "必须是数字"},
		{model.SqlParam{Name: "a", Label: "数字", Type: "number"}, "NaN", "必须是数字"},
		{model.SqlParam{Name: "a", Label: "日期", Type: "date"}, "2026/09/27", "YYYY-MM-DD"},
		{model.SqlParam{Name: "a", Label: "时间", Type: "datetime"}, "2026-09-27", "HH:mm:ss"},
		{model.SqlParam{Name: "a", Label: "编号", Type: "list"}, []any{}, "请填写「编号」"},
		{model.SqlParam{Name: "a", Label: "编号", Type: "list"}, "1,2", "请填写「编号」"},
		{model.SqlParam{Name: "a", Label: "编号", Type: "list"}, []any{"1", ""}, "无效的值"},
		{model.SqlParam{Name: "a", Label: "编号", Type: "list"}, tooMany, "最多"},
		{model.SqlParam{Name: "a", Label: "文本", Type: "string"}, true, "请填写"},
	} {
		_, err := normalizeSqlValues([]model.SqlParam{tt.param}, map[string]any{"a": tt.value})
		if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
			t.Fatalf("%+v = %v: err = %v, want contains %q", tt.param, tt.value, err, tt.wantErr)
		}
	}
}
