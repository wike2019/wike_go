package knowledge

import (
	"archive/zip"
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"hash/fnv"
	"image"
	"image/color"
	"image/png"
	"io"
	"math"
	"math/rand"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"testing"

	"github.com/glebarez/sqlite"
	"github.com/spf13/viper"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"

	"github.com/wike2019/server/model"
)

const fakeDim = 64

// fakeBackend 在一个 HTTP 服务里模拟 Milvus、Elasticsearch 和兼容 OpenAI 的嵌入、视觉、重排序接口
type fakeBackend struct {
	mu          sync.Mutex
	collections map[string]map[uint]map[string]any
	esIndex     bool
	esDocs      map[string]textDoc
	embedInputs int
	visionCalls int
}

func embedFake(s string) []float32 {
	v := make([]float32, fakeDim)
	for _, r := range s {
		if r == ' ' || r == '\n' {
			continue
		}
		h := fnv.New32a()
		h.Write([]byte(string(r)))
		v[h.Sum32()%fakeDim]++
	}
	var n float64
	for _, x := range v {
		n += float64(x * x)
	}
	n = math.Sqrt(n)
	for i := range v {
		v[i] = float32(float64(v[i]) / n)
	}
	return v
}

func cosine(a, b []float32) float64 {
	var s float64
	for i := range a {
		s += float64(a[i] * b[i])
	}
	return s
}

func toVec(v any) []float32 {
	list := v.([]any)
	out := make([]float32, len(list))
	for i, x := range list {
		out[i] = float32(x.(float64))
	}
	return out
}

var condPattern = regexp.MustCompile(`(\w+) == (\d+)`)

func matchConds(row map[string]any, filter string) bool {
	for _, m := range condPattern.FindAllStringSubmatch(filter, -1) {
		want, _ := strconv.ParseFloat(m[2], 64)
		if row[m[1]].(float64) != want {
			return false
		}
	}
	return true
}

func overlap(query, text string) float64 {
	qs := map[rune]bool{}
	for _, r := range query {
		if r != ' ' {
			qs[r] = true
		}
	}
	hit := 0
	for r := range qs {
		if strings.ContainsRune(text, r) {
			hit++
		}
	}
	return float64(hit) / float64(max(len(qs), 1))
}

func (f *fakeBackend) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	body, _ := io.ReadAll(r.Body)
	var req map[string]any
	_ = json.Unmarshal(body, &req)
	ok := func(data any) { json.NewEncoder(w).Encode(map[string]any{"code": 0, "data": data}) }
	coll := func() map[uint]map[string]any {
		name, _ := req["collectionName"].(string)
		return f.collections[name]
	}
	switch path := r.URL.Path; {
	case path == "/v2/vectordb/collections/has":
		ok(map[string]any{"has": coll() != nil})
	case path == "/v2/vectordb/collections/create":
		f.collections[req["collectionName"].(string)] = map[uint]map[string]any{}
		ok(map[string]any{})
	case path == "/v2/vectordb/collections/load":
		ok(map[string]any{})
	case path == "/v2/vectordb/entities/upsert":
		c := coll()
		for _, row := range req["data"].([]any) {
			m := row.(map[string]any)
			c[uint(m["chunk_id"].(float64))] = m
		}
		ok(map[string]any{})
	case path == "/v2/vectordb/entities/query":
		c := coll()
		var rows []map[string]any
		ids := regexp.MustCompile(`\d+`).FindAllString(req["filter"].(string), -1)
		for _, id := range ids {
			n, _ := strconv.Atoi(id)
			if row, ok := c[uint(n)]; ok {
				rows = append(rows, map[string]any{"chunk_id": row["chunk_id"], "vector": row["vector"]})
			}
		}
		ok(rows)
	case path == "/v2/vectordb/entities/delete":
		c := coll()
		for id, row := range c {
			if matchConds(row, req["filter"].(string)) {
				delete(c, id)
			}
		}
		ok(map[string]any{})
	case path == "/v2/vectordb/entities/search":
		c := coll()
		q := toVec(req["data"].([]any)[0])
		var rows []map[string]any
		for _, row := range c {
			if matchConds(row, req["filter"].(string)) {
				rows = append(rows, map[string]any{"chunk_id": row["chunk_id"], "distance": cosine(q, toVec(row["vector"]))})
			}
		}
		sort.Slice(rows, func(i, j int) bool { return rows[i]["distance"].(float64) > rows[j]["distance"].(float64) })
		if limit := int(req["limit"].(float64)); len(rows) > limit {
			rows = rows[:limit]
		}
		ok(rows)
	case r.Method == http.MethodHead:
		if !f.esIndex {
			w.WriteHeader(http.StatusNotFound)
		}
	case strings.HasSuffix(path, "_v1") && r.Method == http.MethodPut:
		f.esIndex = true
		w.Write([]byte(`{"acknowledged":true}`))
	case strings.HasSuffix(path, "/_bulk"):
		sc := bufio.NewScanner(bytes.NewReader(body))
		sc.Buffer(make([]byte, 1<<20), 16<<20)
		for sc.Scan() {
			var action map[string]map[string]string
			json.Unmarshal(sc.Bytes(), &action)
			sc.Scan()
			var doc textDoc
			json.Unmarshal(sc.Bytes(), &doc)
			f.esDocs[action["index"]["_id"]] = doc
		}
		w.Write([]byte(`{"errors":false,"items":[]}`))
	case strings.HasSuffix(path, "/_delete_by_query"):
		filter := fmt.Sprint(req)
		for id, d := range f.esDocs {
			if strings.Contains(filter, fmt.Sprintf("doc_id:%d", d.DocID)) || strings.Contains(filter, fmt.Sprintf("kb_id:%d", d.KbID)) {
				if strings.Contains(filter, "version:") && !strings.Contains(filter, fmt.Sprintf("version:%d", d.Version)) {
					continue
				}
				delete(f.esDocs, id)
			}
		}
		w.Write([]byte(`{"deleted":1}`))
	case strings.HasSuffix(path, "/_search"):
		query := fmt.Sprint(req["query"].(map[string]any)["bool"].(map[string]any)["must"].([]any)[0].(map[string]any)["multi_match"].(map[string]any)["query"])
		type hit struct {
			Score  float64        `json:"_score"`
			Source map[string]any `json:"_source"`
		}
		var hits []hit
		for _, d := range f.esDocs {
			if s := overlap(query, d.Content); s >= 0.5 {
				hits = append(hits, hit{Score: s * 10, Source: map[string]any{"chunk_id": d.ChunkID}})
			}
		}
		sort.Slice(hits, func(i, j int) bool { return hits[i].Score > hits[j].Score })
		json.NewEncoder(w).Encode(map[string]any{"hits": map[string]any{"hits": hits}})
	case path == "/embeddings":
		var in struct {
			Input []string `json:"input"`
		}
		json.Unmarshal(body, &in)
		f.embedInputs += len(in.Input)
		data := make([]map[string]any, len(in.Input))
		for i, s := range in.Input {
			data[i] = map[string]any{"index": i, "embedding": embedFake(s)}
		}
		json.NewEncoder(w).Encode(map[string]any{"data": data})
	case path == "/chat/completions":
		f.visionCalls++
		json.NewEncoder(w).Encode(map[string]any{"choices": []any{map[string]any{"message": map[string]any{
			"role": "assistant", "content": "概括：系统架构示意图\n\n图中展示网关、订单服务和数据库三层结构。"}}}})
	case path == "/rerank":
		var in struct {
			Query     string   `json:"query"`
			Documents []string `json:"documents"`
		}
		json.Unmarshal(body, &in)
		var results []map[string]any
		for i, d := range in.Documents {
			results = append(results, map[string]any{"index": i, "relevance_score": overlap(in.Query, d)})
		}
		json.NewEncoder(w).Encode(map[string]any{"results": results})
	default:
		http.NotFound(w, r)
	}
}

func openTestDB(t *testing.T, name string) *gorm.DB {
	db, err := gorm.Open(sqlite.Open(filepath.Join(t.TempDir(), name)), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	if err != nil {
		t.Fatal(err)
	}
	return db
}

func newTestService(t *testing.T) (*Service, *fakeBackend) {
	fake := &fakeBackend{collections: map[string]map[uint]map[string]any{}, esDocs: map[string]textDoc{}}
	srv := httptest.NewServer(fake)
	t.Cleanup(srv.Close)
	biz, core := openTestDB(t, "biz.db"), openTestDB(t, "core.db")
	if err := model.MigrateKnowledge(biz); err != nil {
		t.Fatal(err)
	}
	if err := model.Migrate(core); err != nil {
		t.Fatal(err)
	}
	ai := model.AIConfig{
		Embedding: model.AIEmbeddingConfig{AIModelConfig: model.AIModelConfig{BaseURL: srv.URL, Model: "fake-embed"}},
		Vision:    model.AIModelConfig{BaseURL: srv.URL, Model: "fake-vl"},
		Rerank:    model.AIModelConfig{BaseURL: srv.URL, Model: "fake-rerank"},
	}
	raw, _ := json.Marshal(ai)
	core.Create(&model.Setting{Key: model.SettingAI, Value: string(raw)})
	core.Create(&model.User{ID: 2, Username: "u2", Enabled: true})
	v := viper.New()
	v.Set("milvus.address", srv.URL)
	v.Set("elasticsearch.address", srv.URL)
	v.Set("knowledge.storage_dir", t.TempDir())
	v.Set("knowledge.image_secret", "test-secret")
	s, err := newService(biz, core, v, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.cancel() })
	return s, fake
}

// drain 同步执行所有到期的后台任务
func drain(t *testing.T, s *Service) {
	t.Helper()
	for range 100 {
		task, ok := s.claim()
		if !ok {
			return
		}
		s.run(task)
		var after model.KbTask
		s.db.First(&after, task.ID)
		if after.Status != model.KbTaskDone {
			t.Fatalf("task %s failed: %s", task.Type, after.Error)
		}
	}
	t.Fatal("too many tasks")
}

func noisePNG(t *testing.T) []byte {
	img := image.NewRGBA(image.Rect(0, 0, 120, 90))
	rng := rand.New(rand.NewSource(1))
	for x := 0; x < 120; x++ {
		for y := 0; y < 90; y++ {
			img.Set(x, y, color.RGBA{uint8(rng.Intn(256)), uint8(rng.Intn(256)), 0, 255})
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func zipOf(t *testing.T, files map[string][]byte) []byte {
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	names := make([]string, 0, len(files))
	for n := range files {
		names = append(names, n)
	}
	sort.Strings(names)
	for _, n := range names {
		w, _ := zw.Create(n)
		w.Write(files[n])
	}
	zw.Close()
	return buf.Bytes()
}

const refundV1 = `---
title: 退款政策
tags: [财务]
summary: 七天无理由退款的规则
version: v1
---
# 退款政策

## 申请条件

签收后七天内可申请退款，商品需保持完好。

## 处理流程

![架构](img/arch.png)

财务审核通过后三个工作日内原路退回。

![外链](http://127.0.0.1:1/x.png)
`

func upload(t *testing.T, s *Service, a Actor, kbID, docID uint, name string, data []byte) (model.KbUpload, []model.KbDraftItem) {
	t.Helper()
	up, err := s.CreateUpload(a, UploadInput{KbID: kbID, DocID: docID, FileName: name, Body: bytes.NewReader(data)})
	if err != nil {
		t.Fatal(err)
	}
	drain(t, s)
	up, items, err := s.Upload(a, up.ID)
	if err != nil {
		t.Fatal(err)
	}
	if up.Status != model.KbUploadReady {
		t.Fatalf("upload status = %s: %s", up.Status, up.Error)
	}
	return up, items
}

func itemByPath(t *testing.T, items []model.KbDraftItem, path string) model.KbDraftItem {
	for _, it := range items {
		if it.Path == path {
			return it
		}
	}
	t.Fatalf("item %s not found in %+v", path, items)
	return model.KbDraftItem{}
}

func search(t *testing.T, s *Service, a Actor, kbID uint, q string) SearchResult {
	t.Helper()
	res, err := s.Search(context.Background(), a, SearchRequest{KbID: kbID, Query: q, Debug: true})
	if err != nil {
		t.Fatal(err)
	}
	return res
}

func TestKnowledgeLifecycle(t *testing.T) {
	s, fake := newTestService(t)
	admin := Actor{UserID: 1, Admin: true}
	kb, err := s.CreateBase(admin, BaseInput{Name: "客服知识库"})
	if err != nil {
		t.Fatal(err)
	}

	// 上传 zip：退款政策带本地图片和内网图片，另有一篇内容与之完全相同的副本
	pngData := noisePNG(t)
	data := zipOf(t, map[string][]byte{
		"docs/退款政策.md":      []byte(refundV1),
		"docs/退款政策副本.md":    []byte(refundV1),
		"docs/img/arch.png": pngData,
		"docs/发票.md":        []byte("# 发票\n\n开具电子发票需要在订单完成后三十天内申请。\n"),
	})
	up, items := upload(t, s, admin, kb.ID, 0, "batch.zip", data)
	refund := itemByPath(t, items, "docs/退款政策.md")
	if refund.Status != model.KbDraftOK || refund.Metadata.Title != "退款政策" || refund.Metadata.AppliesTo != "v1" {
		t.Fatalf("refund item = %+v", refund)
	}
	if dup := itemByPath(t, items, "docs/退款政策副本.md"); dup.Status != model.KbDraftDuplicateContent && dup.Status != model.KbDraftOK {
		t.Fatalf("dup status = %s", dup.Status)
	}
	var dupCount int
	for _, it := range items {
		if it.Status == model.KbDraftDuplicateContent {
			dupCount++
		}
	}
	if dupCount != 1 {
		t.Fatalf("zip 内相同内容的文件应有一个被标为重复: %+v", items)
	}
	if len(refund.Images) != 2 || refund.Images[0].ImageID == 0 || refund.Images[1].ImageID != 0 || !strings.Contains(refund.Images[1].Reason, "内网") {
		t.Fatalf("images = %+v", refund.Images)
	}
	if fake.visionCalls != 1 {
		t.Fatalf("vision calls = %d", fake.visionCalls)
	}
	_, full, _ := s.DraftItem(admin, up.ID, refund.ID)
	var types []string
	joined := ""
	for _, c := range full.Chunks {
		types = append(types, c.ChunkType)
		joined += c.Content
	}
	if types[0] != model.KbChunkSummary || !strings.Contains(joined, "[图片：系统架构示意图]") || !strings.Contains(strings.Join(types, ","), model.KbChunkImage) {
		t.Fatalf("chunks = %v / %s", types, joined)
	}

	invoice := itemByPath(t, items, "docs/发票.md")
	results, err := s.Confirm(admin, up.ID, []uint{refund.ID, invoice.ID})
	if err != nil || len(results) != 2 || !results[0].OK || !results[1].OK {
		t.Fatalf("confirm = %+v, %v", results, err)
	}
	drain(t, s)
	var doc model.KbDocument
	for _, r := range results {
		if r.ItemID == refund.ID {
			s.db.First(&doc, r.DocID)
		}
	}
	if doc.Status != model.KbDocActive || doc.ActiveVersion != 1 || doc.ImageCount != 1 || doc.AppliesTo != "v1" {
		t.Fatalf("doc = %+v", doc)
	}
	res := search(t, s, admin, kb.ID, "七天退款申请条件")
	if len(res.Hits) == 0 || res.Hits[0].DocID != doc.ID || !res.Reranked {
		t.Fatalf("search = %+v", res)
	}

	// 上传新版本：修改一段内容，未变化的切片复用向量
	v2 := strings.Replace(refundV1, "七天内", "十五天内", 1)
	up2, items2 := upload(t, s, admin, kb.ID, doc.ID, "退款政策.md", []byte(v2))
	if items2[0].Status != model.KbDraftOK || items2[0].DocKey != doc.DocKey {
		t.Fatalf("new version item = %+v", items2[0])
	}
	before := fake.embedInputs
	if _, err := s.Confirm(admin, up2.ID, []uint{items2[0].ID}); err != nil {
		t.Fatal(err)
	}
	drain(t, s)
	s.db.First(&doc, doc.ID)
	if doc.ActiveVersion != 2 {
		t.Fatalf("active version = %d", doc.ActiveVersion)
	}
	if n := fake.embedInputs - before; n == 0 || n >= int(doc.ChunkCount) {
		t.Fatalf("只应为变化的切片生成向量，实际 %d / %d", n, doc.ChunkCount)
	}
	res = search(t, s, admin, kb.ID, "签收后多少天可以申请退款")
	for _, h := range append(res.Hits, res.Dropped...) {
		if h.DocID == doc.ID && h.Version != 0 && h.Version != 2 {
			t.Fatalf("检索返回了旧版本: %+v", h)
		}
	}
	if len(res.Hits) == 0 || !strings.Contains(res.Hits[0].Content+res.Hits[len(res.Hits)-1].Content, "十五天") {
		t.Fatalf("search v2 = %+v", res.Hits)
	}
	for _, row := range fake.collections[s.milvus.collection(fakeDim)] {
		if uint(row["doc_id"].(float64)) == doc.ID && row["version"].(float64) != 2 {
			t.Fatalf("旧版本的向量未清理: %+v", row["version"])
		}
	}

	// 同内容重复上传新版本：提示无需更新
	_, same2 := upload(t, s, admin, kb.ID, doc.ID, "退款政策.md", []byte(v2))
	if same2[0].Status != model.KbDraftUnchanged {
		t.Fatalf("unchanged = %s", same2[0].Status)
	}

	// 只改元数据也生成新版本，标题不变时正文切片的向量全部复用
	meta := model.KbMetadata{Title: "退款政策", Tags: []string{"财务", "售后"}, Summary: "十五天退款规则", AppliesTo: "v2"}
	before = fake.embedInputs
	if _, err := s.UpdateDocMetadata(admin, doc.ID, meta); err != nil {
		t.Fatal(err)
	}
	drain(t, s)
	s.db.First(&doc, doc.ID)
	if doc.ActiveVersion != 3 || doc.AppliesTo != "v2" {
		t.Fatalf("metadata version = %d", doc.ActiveVersion)
	}
	if n := fake.embedInputs - before; n != 1 {
		t.Fatalf("只有摘要切片需要重新生成向量，实际 %d", n)
	}
	// 非创建人看不到私有知识库
	other := Actor{UserID: 2}
	if _, err := s.Search(context.Background(), other, SearchRequest{KbID: kb.ID, Query: "退款"}); err != ErrNotFound {
		t.Fatalf("other user err = %v", err)
	}

	// 停用、删除后不再被检索到
	if err := s.SetDocEnabled(admin, doc.ID, false); err != nil {
		t.Fatal(err)
	}
	for _, h := range search(t, s, admin, kb.ID, "签收后十五天内可申请退款").Hits {
		if h.DocID == doc.ID {
			t.Fatal("停用的文档仍被检索到")
		}
	}
	if err := s.DeleteDoc(admin, doc.ID); err != nil {
		t.Fatal(err)
	}
	drain(t, s)
	for _, row := range fake.collections[s.milvus.collection(fakeDim)] {
		if uint(row["doc_id"].(float64)) == doc.ID {
			t.Fatal("删除文档后向量未清理")
		}
	}
	var chunkCount int64
	s.db.Model(&model.KbChunk{}).Where("doc_id = ?", doc.ID).Count(&chunkCount)
	if chunkCount != 0 {
		t.Fatalf("chunks left = %d", chunkCount)
	}
}

func TestDuplicateNameRejected(t *testing.T) {
	s, _ := newTestService(t)
	admin := Actor{UserID: 1, Admin: true}
	kb, _ := s.CreateBase(admin, BaseInput{Name: "kb"})
	up, items := upload(t, s, admin, kb.ID, 0, "Guide.md", []byte("# 指南\n\n第一版内容"))
	if _, err := s.Confirm(admin, up.ID, []uint{items[0].ID}); err != nil {
		t.Fatal(err)
	}
	drain(t, s)
	_, items = upload(t, s, admin, kb.ID, 0, "guide.MD", []byte("# 指南\n\n第二版内容"))
	if items[0].Status != model.KbDraftDuplicateName || items[0].ExistingDoc == 0 {
		t.Fatalf("status = %s", items[0].Status)
	}
	_, items = upload(t, s, admin, kb.ID, 0, "另一个名字.md", []byte("# 指南\n\n第一版内容"))
	if items[0].Status != model.KbDraftDuplicateContent {
		t.Fatalf("same content status = %s", items[0].Status)
	}
}

func TestStrictThresholds(t *testing.T) {
	s, _ := newTestService(t)
	admin := Actor{UserID: 1, Admin: true}
	kb, _ := s.CreateBase(admin, BaseInput{Name: "kb"})
	up, items := upload(t, s, admin, kb.ID, 0, "a.md", []byte("# 发票\n\n开具电子发票需要在订单完成后三十天内申请。"))
	s.Confirm(admin, up.ID, []uint{items[0].ID})
	drain(t, s)
	if res := search(t, s, admin, kb.ID, "xyz qwv"); len(res.Hits) != 0 {
		t.Fatalf("无关问题不应命中: %+v", res.Hits)
	}
	if res := search(t, s, admin, kb.ID, "电子发票怎么申请"); len(res.Hits) != 1 {
		t.Fatalf("相关问题应命中: %+v", res)
	}
}
