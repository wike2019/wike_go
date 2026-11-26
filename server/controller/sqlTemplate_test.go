package controller

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"github.com/spf13/viper"
	"github.com/wike2019/wike_core/kernel"
	"github.com/xuri/excelize/v2"
	"gorm.io/gorm"

	"github.com/wike2019/server/model"
)

// newSqlTemplateRouter 用另一个临时 SQLite 充当业务库，预置 orders 表
func newSqlTemplateRouter(t *testing.T, maxRows int) (*gin.Engine, *gorm.DB) {
	t.Helper()
	gin.SetMode(gin.TestMode)
	open := func(name string) *gorm.DB {
		db, err := gorm.Open(sqlite.Open(filepath.Join(t.TempDir(), name)), &gorm.Config{})
		if err != nil {
			t.Fatal(err)
		}
		return db
	}
	core, biz := open("core.db"), open("biz.db")
	for _, stmt := range []string{
		"CREATE TABLE orders (id INTEGER PRIMARY KEY, no TEXT, status TEXT, amount REAL, big INTEGER, created DATE)",
		"INSERT INTO orders VALUES (1, 'A001', 'paid', 12.5, 1234567890123456789, '2026-09-01')",
		"INSERT INTO orders VALUES (2, 'A002', 'paid', 30, 2, '2026-09-10')",
		"INSERT INTO orders VALUES (3, 'A003', 'new', 8, 3, '2026-09-20')",
	} {
		if err := biz.Exec(stmt).Error; err != nil {
			t.Fatal(err)
		}
	}
	cfg := viper.New()
	cfg.Set("sql_export.max_rows", maxRows)
	r := gin.New()
	r.Use(operatorFromHeader())
	coreDb := &kernel.CoreDb{DB: core}
	for _, ctrl := range []kernel.Controller{
		NewSqlTemplateController(coreDb, &kernel.BizDb{DB: biz}, cfg),
		NewDictionaryController(coreDb), NewDictionaryDetailController(coreDb),
	} {
		kernel.BuildController(r, ctrl, nil)
	}
	return r, core
}

const orderTemplate = `{"name":"订单导出","remark":"r",
	"sql":"SELECT id, no, amount, big FROM orders WHERE status = {{status}} AND id IN ({{ids}}) ORDER BY id LIMIT {{n}};",
	"params":[{"name":"status","label":"状态","type":"select","dictType":"order_status","sort":1},
		{"name":"ids","label":"编号","type":"list","sort":2},{"name":"n","label":"条数","type":"number","sort":3}]}`

func seedOrderDict(t *testing.T, r *gin.Engine) {
	t.Helper()
	expectCode(t, call(t, r, http.MethodPost, "/api/v1/dictionaries", `{"name":"订单状态","type":"order_status","enabled":true}`), 200, "")
	expectCode(t, call(t, r, http.MethodPost, "/api/v1/dictionary-details", `{"dictionaryId":1,"label":"已支付","value":"paid","enabled":true}`), 200, "")
	expectCode(t, call(t, r, http.MethodPost, "/api/v1/dictionary-details", `{"dictionaryId":1,"label":"已取消","value":"cancel","enabled":false}`), 200, "")
}

func TestSqlTemplateCRUD(t *testing.T) {
	r, _ := newSqlTemplateRouter(t, 0)
	expectCode(t, call(t, r, http.MethodPost, "/api/v1/sql-templates", orderTemplate), 400, "字典「order_status」不存在")
	seedOrderDict(t, r)
	expectCode(t, callAs(t, r, 7, http.MethodPost, "/api/v1/sql-templates", orderTemplate), 200, "")
	expectCode(t, call(t, r, http.MethodPost, "/api/v1/sql-templates", orderTemplate), 400, "已存在")
	expectCode(t, call(t, r, http.MethodPost, "/api/v1/sql-templates", `{"name":" ","sql":"SELECT 1"}`), 400, "模板名称不能为空")
	expectCode(t, call(t, r, http.MethodPost, "/api/v1/sql-templates", `{"name":"x","sql":" "}`), 400, "SQL 不能为空")
	expectCode(t, call(t, r, http.MethodPost, "/api/v1/sql-templates", `{"name":"x","sql":"DELETE FROM orders"}`), 400, "SELECT 或 WITH")
	expectCode(t, call(t, r, http.MethodPost, "/api/v1/sql-templates", `{"name":"x","sql":"SELECT {{a}}"}`), 400, "缺少参数「a」")
	expectCode(t, call(t, r, http.MethodPost, "/api/v1/sql-templates", `{"name":"x","sql":"SELECT 1","params":[{"name":"a","type":"string"}]}`), 400, "不存在")
	expectCode(t, call(t, r, http.MethodPost, "/api/v1/sql-templates", `[]`), 400, "请求体格式错误")

	expectCode(t, call(t, r, http.MethodPost, "/api/v1/sql-templates", `{"name":"x","sql":"SELECT 1","columns":[{"field":"a"}]}`), 400, "请填写字段「a」的列名")

	list := getJSON[[]model.SqlTemplate](t, r, "/api/v1/sql-templates")
	if len(list) != 1 || list[0].CreatedBy != 7 || len(list[0].Params) != 3 || list[0].Params[1].Type != "list" || list[0].Params[2].DictType != "" ||
		list[0].Columns == nil || len(list[0].Columns) != 0 {
		t.Fatalf("list = %+v", list)
	}
	expectCode(t, call(t, r, http.MethodPut, "/api/v1/sql-templates/1",
		`{"name":"订单导出2","sql":"SELECT no FROM orders WHERE created >= {{start}}","params":[{"name":"start","label":"开始","type":"date"}]}`), 200, "")
	expectCode(t, call(t, r, http.MethodPut, "/api/v1/sql-templates/99", `{"name":"x","sql":"SELECT 1"}`), 404, "模板不存在")
	list = getJSON[[]model.SqlTemplate](t, r, "/api/v1/sql-templates?keyword=订单导出2")
	if len(list) != 1 || list[0].CreatedBy != 7 || len(list[0].Params) != 1 || list[0].Params[0].Label != "开始" {
		t.Fatalf("updated = %+v", list)
	}
	if list = getJSON[[]model.SqlTemplate](t, r, "/api/v1/sql-templates?keyword=none"); list == nil || len(list) != 0 {
		t.Fatalf("keyword filter = %+v", list)
	}
	expectCode(t, call(t, r, http.MethodDelete, "/api/v1/sql-templates/1", ""), 200, "")
	expectCode(t, call(t, r, http.MethodDelete, "/api/v1/sql-templates/1", ""), 404, "模板不存在")
}

func TestSqlTemplatePreview(t *testing.T) {
	r, _ := newSqlTemplateRouter(t, 0)
	seedOrderDict(t, r)
	expectCode(t, call(t, r, http.MethodPost, "/api/v1/sql-templates", orderTemplate), 200, "")

	resp := call(t, r, http.MethodPost, "/api/v1/sql-templates/1/preview", `{"params":{"status":"paid","ids":[1,"2",3],"n":10}}`)
	cols, rows := resp["columns"].([]any), resp["rows"].([]any)
	if len(cols) != 4 || cols[1] != "no" || len(rows) != 2 {
		t.Fatalf("preview = %v", resp)
	}
	if first := rows[0].([]any); first[1] != "A001" || first[2] != 12.5 || first[3] != "1234567890123456789" {
		t.Fatalf("first row = %v", first)
	}

	for _, tt := range []struct{ body, msg string }{
		{`{"params":{"status":"paid","ids":[1]}}`, "请填写「条数」"},
		{`{"params":{"status":"cancel","ids":[1],"n":1}}`, "不在字典中"},
		{`{"params":{"status":"paid","ids":[],"n":1}}`, "请填写「编号」"},
		{`{"params":{"status":"paid","ids":[1],"n":"x"}}`, "必须是数字"},
		{`{"params":1}`, "请求体格式错误"},
	} {
		expectCode(t, call(t, r, http.MethodPost, "/api/v1/sql-templates/1/preview", tt.body), 400, tt.msg)
	}
	expectCode(t, call(t, r, http.MethodPost, "/api/v1/sql-templates/9/preview", ""), 404, "模板不存在")

	expectCode(t, call(t, r, http.MethodPost, "/api/v1/sql-templates",
		`{"name":"坏表","sql":"SELECT * FROM missing"}`), 200, "")
	expectCode(t, call(t, r, http.MethodPost, "/api/v1/sql-templates/2/preview", ""), 400, "SQL 执行失败")
}

func TestSqlTemplateColumns(t *testing.T) {
	r, _ := newSqlTemplateRouter(t, 0)
	fields := func(body string) string {
		t.Helper()
		w := httptest.NewRecorder()
		r.ServeHTTP(w, httptest.NewRequest(http.MethodPost, "/api/v1/sql-templates/columns", strings.NewReader(body)))
		var got []string
		if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil {
			t.Fatalf("columns %s = %s", body, w.Body.String())
		}
		return strings.Join(got, ",")
	}
	if got := fields(`{"sql":"SELECT no AS 单号, amount FROM orders WHERE created >= {{start}} AND id IN ({{ids}}) LIMIT {{n}} -- 注释",
		"params":[{"name":"ids","type":"list"},{"name":"n","type":"number"}]}`); got != "单号,amount" {
		t.Fatalf("fields = %q", got)
	}
	if got := fields(`{"sql":"WITH x AS (SELECT id, status FROM orders) SELECT * FROM x;"}`); got != "id,status" {
		t.Fatalf("with fields = %q", got)
	}
	expectCode(t, call(t, r, http.MethodPost, "/api/v1/sql-templates/columns", `{"sql":"DELETE FROM orders"}`), 400, "SELECT 或 WITH")
	expectCode(t, call(t, r, http.MethodPost, "/api/v1/sql-templates/columns", `{"sql":"SELECT * FROM missing"}`), 400, "SQL 执行失败")
	expectCode(t, call(t, r, http.MethodPost, "/api/v1/sql-templates/columns", `[]`), 400, "请求体格式错误")
}

func TestSqlTemplateExport(t *testing.T) {
	r, _ := newSqlTemplateRouter(t, 2)
	expectCode(t, call(t, r, http.MethodPost, "/api/v1/sql-templates",
		`{"name":"订单/明细","sql":"SELECT no AS 单号, amount, created FROM orders WHERE created >= {{start}} ORDER BY id",
		"params":[{"name":"start","label":"开始日期","type":"date"}],
		"columns":[{"field":"AMOUNT","title":"金额"},{"field":"missing","title":"不存在的字段"}]}`), 200, "")

	preview := call(t, r, http.MethodPost, "/api/v1/sql-templates/1/preview", `{"params":{"start":"2026-09-05"}}`)
	if cols := preview["columns"].([]any); len(cols) != 3 || cols[0] != "单号" || cols[1] != "金额" || cols[2] != "created" {
		t.Fatalf("preview columns = %v", cols)
	}

	w := httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest(http.MethodPost, "/api/v1/sql-templates/1/export", strings.NewReader(`{"params":{"start":"2026-09-05"}}`)))
	if w.Code != http.StatusOK || w.Header().Get("Content-Type") != xlsxContentType {
		t.Fatalf("status = %d, headers = %v, body = %q", w.Code, w.Header(), w.Body.String())
	}
	wantName := "订单_明细_" + time.Now().Format("20060102") + ".xlsx"
	if disp := w.Header().Get("Content-Disposition"); !strings.Contains(disp, "filename*=UTF-8''") ||
		!strings.Contains(disp, strings.ReplaceAll(strings.ReplaceAll(wantName, "订单", "%E8%AE%A2%E5%8D%95"), "明细", "%E6%98%8E%E7%BB%86")) {
		t.Fatalf("Content-Disposition = %q", disp)
	}
	f, err := excelize.OpenReader(bytes.NewReader(w.Body.Bytes()))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	got, err := f.GetRows("Sheet1")
	if err != nil {
		t.Fatal(err)
	}
	want := [][]string{{"单号", "金额", "created"}, {"A002", "30", "2026-09-10"}, {"A003", "8", "2026-09-20"}}
	if len(got) != len(want) || strings.Join(got[0], ",") != strings.Join(want[0], ",") ||
		strings.Join(got[1], ",") != strings.Join(want[1], ",") || got[2][0] != "A003" {
		t.Fatalf("rows = %v", got)
	}

	// max_rows 为 2，全部 3 行超出上限时报错而不是截断
	resp := call(t, r, http.MethodPost, "/api/v1/sql-templates/1/export", `{"params":{"start":"2026-01-01"}}`)
	expectCode(t, resp, 400, "超过 2 行")
	expectCode(t, call(t, r, http.MethodPost, "/api/v1/sql-templates/1/export", `{"params":{"start":"2026/01/01"}}`), 400, "YYYY-MM-DD")
}
