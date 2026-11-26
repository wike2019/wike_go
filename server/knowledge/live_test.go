package knowledge

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"os"
	"strings"
	"testing"

	"github.com/glebarez/sqlite"
	"github.com/spf13/viper"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"

	"github.com/wike2019/server/model"
)

// TestLiveBackends 连接 config.yaml 中真实的 Milvus、Elasticsearch 和 core.db 中配置的嵌入模型，
// 使用临时的集合和索引，结束后删除。需设置 KB_LIVE=1 运行：KB_LIVE=1 go test ./knowledge -run TestLiveBackends -v
func TestLiveBackends(t *testing.T) {
	if os.Getenv("KB_LIVE") == "" {
		t.Skip("设置 KB_LIVE=1 才连接真实服务")
	}
	v := viper.New()
	v.SetConfigFile("../config.yaml")
	if err := v.ReadInConfig(); err != nil {
		t.Fatal(err)
	}
	v.Set("knowledge.storage_dir", t.TempDir())
	v.Set("knowledge.collection_prefix", "wike_kb_smoke")
	v.Set("knowledge.es_index", "wike_kb_smoke")
	realCore, err := gorm.Open(sqlite.Open("file:../db/core.db?mode=ro"), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	if err != nil {
		t.Fatal(err)
	}
	ai, err := model.LoadAIConfig(realCore)
	if err != nil || !ai.Embedding.Configured() {
		t.Skipf("core.db 中没有配置嵌入模型: %v", err)
	}
	biz, core := openTestDB(t, "biz.db"), openTestDB(t, "core.db")
	model.MigrateKnowledge(biz)
	model.Migrate(core)
	ai.Vision, ai.Rerank = model.AIModelConfig{}, model.AIModelConfig{}
	if os.Getenv("KB_LIVE_RERANK") != "" {
		ai.Rerank = model.AIModelConfig{BaseURL: ai.Embedding.BaseURL, APIKey: ai.Embedding.APIKey, Model: os.Getenv("KB_LIVE_RERANK")}
	}
	raw, _ := jsonMarshalT(ai)
	core.Create(&model.Setting{Key: model.SettingAI, Value: raw})
	s, err := newService(biz, core, v, nil)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	defer func() {
		for dim := range s.milvus.ensured {
			_ = s.milvus.call(ctx, "/v2/vectordb/collections/drop", map[string]any{"collectionName": s.milvus.collection(dim)}, nil)
		}
		if s.es != nil {
			req, _ := http.NewRequest(http.MethodDelete, s.es.base+"/wike_kb_smoke_v1", nil)
			s.es.auth(req)
			if resp, err := s.es.client.Do(req); err == nil {
				resp.Body.Close()
			}
		}
	}()

	admin := Actor{UserID: 1, Admin: true}
	kb, _ := s.CreateBase(admin, BaseInput{Name: "smoke"})
	docs := map[string]string{
		"退款.md": "---\ntags: [财务, 售后]\ncategory: 制度\nversion: v2\ndate: 2026-03-01\ndept: finance\n---\n# 退款政策\n\n## 申请条件\n\n签收后十五天内可申请退款，商品需保持完好，赠品需一并退回。\n\n## 到账时间\n\n财务审核通过后三个工作日内原路退回。",
		"发票.md": "---\ntags: [财务]\ncategory: 指南\n---\n# 发票说明\n\n开具增值税电子发票需要在订单完成后三十天内，在“我的订单”页面申请。",
		"部署.md": "# 服务部署\n\n使用 docker compose up -d 启动全部服务，错误码 E1024 表示数据库连接失败。",
	}
	for name, body := range docs {
		up, items := upload(t, s, admin, kb.ID, 0, name, []byte(body))
		if items[0].Status != model.KbDraftOK {
			t.Fatalf("%s: %s %s", name, items[0].Status, items[0].Message)
		}
		if _, err := s.Confirm(admin, up.ID, []uint{items[0].ID}); err != nil {
			t.Fatal(err)
		}
	}
	drain(t, s)
	s.db.First(&kb, kb.ID)
	t.Logf("dimension=%d model=%s", kb.Dimension, kb.EmbeddingModel)

	check := func(q string, f Filters, wantDoc string) {
		t.Helper()
		res, err := s.Search(ctx, admin, SearchRequest{KbID: kb.ID, Query: q, Filters: f, Debug: true})
		if err != nil {
			t.Fatal(err)
		}
		var got []string
		for _, h := range res.Hits {
			vs, ts := -1.0, -1.0
			if h.VectorScore != nil {
				vs = *h.VectorScore
			}
			if h.TextScore != nil {
				ts = *h.TextScore
			}
			got = append(got, h.DocName)
			t.Logf("  %q -> %s [%s] vec=%.3f bm25=%.2f score=%.3f", q, h.DocName, h.TitlePath, vs, ts, h.Score)
		}
		for _, h := range res.Dropped {
			rs := -1.0
			if h.RerankScore != nil {
				rs = *h.RerankScore
			}
			t.Logf("  dropped %s [%s] rerank=%.3f: %s", h.DocName, h.TitlePath, rs, h.DropReason)
		}
		if len(res.Degraded) > 0 {
			t.Logf("  degraded: %v", res.Degraded)
		}
		if wantDoc == "-" {
			return
		}
		if wantDoc == "" {
			if len(got) != 0 {
				t.Fatalf("%q 不应命中，实际 %v", q, got)
			}
			return
		}
		if len(got) == 0 || got[0] != wantDoc {
			t.Fatalf("%q 首条应为 %s，实际 %v；dropped=%d", q, wantDoc, got, len(res.Dropped))
		}
	}
	check("收到货多久内能退款", Filters{}, "退款.md")
	check("E1024", Filters{}, "部署.md")
	check("发票怎么开", Filters{Tags: []string{"财务"}}, "发票.md")
	check("收到货多久内能退款", Filters{Category: "指南"}, "发票.md")
	check("收到货多久内能退款", Filters{AppliesTo: "v2", DateFrom: "2026-01-01", Custom: map[string]string{"dept": "finance"}}, "退款.md")
	if os.Getenv("KB_LIVE_RERANK") != "" {
		check("今天股票行情怎么样", Filters{}, "")
	} else {
		check("今天股票行情怎么样", Filters{}, "-")
	}

	// 新版本切换后旧切片不再返回
	var doc model.KbDocument
	s.db.Where("doc_key = ?", "退款.md").First(&doc)
	up, items := upload(t, s, admin, kb.ID, doc.ID, "退款.md", []byte(strings.Replace(docs["退款.md"], "十五天", "三十天", 1)))
	s.Confirm(admin, up.ID, []uint{items[0].ID})
	drain(t, s)
	res, _ := s.Search(ctx, admin, SearchRequest{KbID: kb.ID, Query: "签收后多少天内可申请退款"})
	for _, h := range res.Hits {
		if h.DocID == doc.ID && (h.Version != 2 || strings.Contains(h.Content, "十五天")) {
			t.Fatalf("返回了旧版本: %+v", h)
		}
	}
	var buf bytes.Buffer
	buf.WriteString(ContextPrompt(res.Hits))
	t.Logf("prompt:\n%s", buf.String())
}

func jsonMarshalT(v any) (string, error) {
	b, err := json.Marshal(v)
	return string(b), err
}
