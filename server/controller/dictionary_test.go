package controller

import (
	"encoding/json"
	"net/http"
	"testing"

	"github.com/wike2019/server/model"
)

func TestDictionaryCRUD(t *testing.T) {
	r, db, _ := newServerRouter(t)
	if dicts := getJSON[[]model.Dictionary](t, r, "/api/v1/dictionaries"); dicts == nil || len(dicts) != 0 {
		t.Fatalf("empty list = %v, want []", dicts)
	}

	expectCode(t, call(t, r, http.MethodPost, "/api/v1/dictionaries", `{"name":"性别","type":"gender","enabled":true,"sort":2}`), 200, "")
	expectCode(t, call(t, r, http.MethodPost, "/api/v1/dictionaries", `{"name":"状态","type":"status","enabled":true,"sort":1}`), 200, "")
	expectCode(t, call(t, r, http.MethodPost, "/api/v1/dictionaries", `{"name":"重复","type":" gender "}`), 400, "已存在")
	expectCode(t, call(t, r, http.MethodPost, "/api/v1/dictionaries", `{"name":" ","type":"x"}`), 400, "字典名称不能为空")
	expectCode(t, call(t, r, http.MethodPost, "/api/v1/dictionaries", `{"name":"x","type":"1bad"}`), 400, "字典类型")
	expectCode(t, call(t, r, http.MethodPut, "/api/v1/dictionaries/1", `{"name":"x","type":"status"}`), 400, "已存在")
	expectCode(t, call(t, r, http.MethodPut, "/api/v1/dictionaries/99", `{"name":"x","type":"x"}`), 404, "字典不存在")
	expectCode(t, call(t, r, http.MethodPut, "/api/v1/dictionaries/1", `{"name":"性别2","type":"gender","enabled":true,"sort":2,"remark":"r"}`), 200, "")

	dicts := getJSON[[]model.Dictionary](t, r, "/api/v1/dictionaries")
	if len(dicts) != 2 || dicts[0].Type != "status" || dicts[1].Name != "性别2" || dicts[1].Remark != "r" {
		t.Fatalf("dicts = %+v", dicts)
	}
	if dicts = getJSON[[]model.Dictionary](t, r, "/api/v1/dictionaries?keyword=gend"); len(dicts) != 1 {
		t.Fatalf("keyword filter = %+v", dicts)
	}

	expectCode(t, call(t, r, http.MethodPost, "/api/v1/dictionary-details", `{"dictionaryId":1,"label":"男","value":"1","enabled":true}`), 200, "")
	expectCode(t, call(t, r, http.MethodDelete, "/api/v1/dictionaries/1", ""), 200, "")
	expectCode(t, call(t, r, http.MethodDelete, "/api/v1/dictionaries/1", ""), 404, "字典不存在")
	var left int64
	db.Model(&model.DictionaryDetail{}).Count(&left)
	if left != 0 {
		t.Fatalf("details left = %d, want 0", left)
	}
}

func TestDictionaryDetails(t *testing.T) {
	r, _, _ := newServerRouter(t)
	expectCode(t, call(t, r, http.MethodPost, "/api/v1/dictionaries", `{"name":"地区","type":"region","enabled":true}`), 200, "")
	expectCode(t, call(t, r, http.MethodPost, "/api/v1/dictionaries", `{"name":"其他","type":"other","enabled":true}`), 200, "")
	for _, body := range []string{
		`{"dictionaryId":1,"label":"浙江","value":"zj","extend1":"#f00","extend2":"华东","enabled":true,"sort":2}`,
		`{"dictionaryId":1,"label":"杭州","value":"hz","enabled":true,"sort":3}`,
		`{"dictionaryId":1,"label":"江苏","value":"js","enabled":false,"sort":1}`,
		`{"dictionaryId":2,"label":"x","value":"x","enabled":true}`,
	} {
		expectCode(t, call(t, r, http.MethodPost, "/api/v1/dictionary-details", body), 200, "")
	}

	expectCode(t, call(t, r, http.MethodPost, "/api/v1/dictionary-details", `{"dictionaryId":1,"label":"重复","value":" hz "}`), 400, "已存在")
	expectCode(t, call(t, r, http.MethodPost, "/api/v1/dictionary-details", `{"dictionaryId":2,"label":"不同字典可重复","value":"hz"}`), 200, "")
	expectCode(t, call(t, r, http.MethodPost, "/api/v1/dictionary-details", `{"dictionaryId":1,"label":"","value":"a"}`), 400, "展示值不能为空")
	expectCode(t, call(t, r, http.MethodPost, "/api/v1/dictionary-details", `{"dictionaryId":99,"label":"a","value":"a"}`), 404, "字典不存在")
	expectCode(t, call(t, r, http.MethodPut, "/api/v1/dictionary-details/99", `{"label":"a","value":"a"}`), 404, "字典项不存在")

	list := getJSON[[]model.DictionaryDetail](t, r, "/api/v1/dictionaries/1/details")
	if len(list) != 3 || list[0].Value != "js" || list[1].Value != "zj" || list[2].Value != "hz" {
		t.Fatalf("details not sorted: %+v", list)
	}
	if zj := list[1]; zj.Extend1 != "#f00" || zj.Extend2 != "华东" {
		t.Fatalf("zj = %+v", zj)
	}

	options := getJSON[[]model.DictionaryDetail](t, r, "/api/v1/dictionaries/options/region")
	if len(options) != 2 || options[0].Value != "zj" || options[1].Value != "hz" {
		t.Fatalf("disabled items should be hidden: %+v", options)
	}
	expectCode(t, call(t, r, http.MethodGet, "/api/v1/dictionaries/options/missing", ""), 404, "字典不存在")
	expectCode(t, call(t, r, http.MethodPut, "/api/v1/dictionaries/1", `{"name":"地区","type":"region","enabled":false}`), 200, "")
	if options = getJSON[[]model.DictionaryDetail](t, r, "/api/v1/dictionaries/options/region"); options == nil || len(options) != 0 {
		t.Fatalf("disabled dictionary options = %v, want []", options)
	}

	// 编辑时 dictionaryId 被忽略，不会移动到其他字典
	expectCode(t, call(t, r, http.MethodPut, "/api/v1/dictionary-details/2",
		`{"dictionaryId":2,"label":"杭州市","value":"hz","extend2":"e2","enabled":true}`), 200, "")
	list = getJSON[[]model.DictionaryDetail](t, r, "/api/v1/dictionaries/1/details")
	if len(list) != 3 || list[0].Label != "杭州市" || list[0].Extend2 != "e2" {
		t.Fatalf("updated detail = %+v", list)
	}

	expectCode(t, call(t, r, http.MethodDelete, "/api/v1/dictionary-details/3", ""), 200, "")
	expectCode(t, call(t, r, http.MethodDelete, "/api/v1/dictionary-details/3", ""), 404, "字典项不存在")
}

func TestDictionaryImportExport(t *testing.T) {
	r, _, _ := newServerRouter(t)
	expectCode(t, call(t, r, http.MethodPost, "/api/v1/dictionaries", `{"name":"地区","type":"region","enabled":true,"remark":"r"}`), 200, "")
	expectCode(t, call(t, r, http.MethodPost, "/api/v1/dictionary-details", `{"dictionaryId":1,"label":"浙江","value":"zj","extend1":"a","enabled":true}`), 200, "")
	expectCode(t, call(t, r, http.MethodPost, "/api/v1/dictionary-details", `{"dictionaryId":1,"label":"江苏","value":"js","extend2":"b"}`), 200, "")

	exported := getJSON[model.DictionaryExport](t, r, "/api/v1/dictionaries/1/export")
	if exported.Type != "region" || len(exported.Details) != 2 || exported.Details[1].Extend2 != "b" {
		t.Fatalf("exported = %+v", exported)
	}

	expectCode(t, call(t, r, http.MethodPost, "/api/v1/dictionaries/import", mustJSON(t, exported)), 400, "已存在")
	exported.Type = "region2"
	expectCode(t, call(t, r, http.MethodPost, "/api/v1/dictionaries/import", mustJSON(t, exported)), 200, "")
	list := getJSON[[]model.DictionaryDetail](t, r, "/api/v1/dictionaries/2/details")
	if len(list) != 2 || list[0].Extend1 != "a" || list[1].Value != "js" {
		t.Fatalf("imported details = %+v", list)
	}

	exported.Type = "region3"
	exported.Details[1].Value = "zj"
	expectCode(t, call(t, r, http.MethodPost, "/api/v1/dictionaries/import", mustJSON(t, exported)), 400, "重复")
	expectCode(t, call(t, r, http.MethodPost, "/api/v1/dictionaries/import", `[]`), 400, "格式错误")
	if dicts := getJSON[[]model.Dictionary](t, r, "/api/v1/dictionaries"); len(dicts) != 2 {
		t.Fatalf("failed import should not create dictionary: %+v", dicts)
	}
}

func mustJSON(t *testing.T, v any) string {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}
