package knowledge

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"sort"
	"strings"
	"sync"
	"time"

	"go.uber.org/zap"

	"github.com/wike2019/server/llm"
	"github.com/wike2019/server/model"
)

const (
	rrfK            = 60
	overFetch       = 1.5 // 回查 MySQL 会滤掉旧版本和停用文档，召回时多取一些
	rerankCandidate = 20  // 交给重排序模型的候选数
	rerankDocRunes  = 1500
	textOnlyKeep    = 3 // 重排序不可用时，只命中全文的结果保留前几条
)

// Filters 为按元数据过滤的条件，会下推到 Milvus 和 ES
type Filters struct {
	Tags      []string          `json:"tags"`
	Category  string            `json:"category"`
	AppliesTo string            `json:"appliesTo"`
	DateFrom  string            `json:"dateFrom"`
	DateTo    string            `json:"dateTo"`
	Custom    map[string]string `json:"custom"`
	DocIDs    []uint            `json:"docIds"`
}

func (f *Filters) normalize() error {
	tags := f.Tags[:0]
	for _, t := range f.Tags {
		if t = oneLine(t); t != "" {
			tags = append(tags, t)
		}
	}
	f.Tags = tags
	f.Category, f.AppliesTo = oneLine(f.Category), oneLine(f.AppliesTo)
	for _, d := range []string{f.DateFrom, f.DateTo} {
		if d != "" && dateNumber(d) == 0 {
			return errors.New("日期格式需为 YYYY-MM-DD")
		}
	}
	for k := range f.Custom {
		if !customKeyPattern.MatchString(k) {
			return fmt.Errorf("自定义字段名 %q 不合法", k)
		}
	}
	if len(f.Tags) > maxTags || len(f.Custom) > maxCustomFields || len(f.DocIDs) > 200 {
		return errors.New("过滤条件过多")
	}
	return nil
}

func (f Filters) milvusExpr(kbID uint) string {
	parts := []string{fmt.Sprintf("kb_id == %d", kbID)}
	if len(f.Tags) > 0 {
		quoted := make([]string, len(f.Tags))
		for i, t := range f.Tags {
			quoted[i] = milvusString(t)
		}
		parts = append(parts, "array_contains_any(tags, ["+strings.Join(quoted, ",")+"])")
	}
	if f.Category != "" {
		parts = append(parts, "category == "+milvusString(f.Category))
	}
	if f.AppliesTo != "" {
		parts = append(parts, "applies_to == "+milvusString(f.AppliesTo))
	}
	if n := dateNumber(f.DateFrom); n > 0 {
		parts = append(parts, fmt.Sprintf("effective_date >= %d", n))
	}
	if n := dateNumber(f.DateTo); n > 0 {
		parts = append(parts, fmt.Sprintf("(effective_date <= %d and effective_date > 0)", n))
	}
	for _, k := range sortedKeys(f.Custom) {
		parts = append(parts, fmt.Sprintf(`custom["%s"] == %s`, k, milvusString(f.Custom[k])))
	}
	if len(f.DocIDs) > 0 {
		parts = append(parts, "doc_id in "+idList(f.DocIDs))
	}
	return strings.Join(parts, " and ")
}

func (f Filters) esFilter(kbID uint) []map[string]any {
	out := []map[string]any{termQ("kb_id", kbID)}
	if len(f.Tags) > 0 {
		out = append(out, map[string]any{"terms": map[string]any{"tags": f.Tags}})
	}
	if f.Category != "" {
		out = append(out, termQ("category", f.Category))
	}
	if f.AppliesTo != "" {
		out = append(out, termQ("applies_to", f.AppliesTo))
	}
	if f.DateFrom != "" || f.DateTo != "" {
		r := map[string]any{}
		if f.DateFrom != "" {
			r["gte"] = f.DateFrom
		}
		if f.DateTo != "" {
			r["lte"] = f.DateTo
		}
		out = append(out, map[string]any{"range": map[string]any{"effective_date": r}})
	}
	for _, k := range sortedKeys(f.Custom) {
		out = append(out, termQ("custom."+k, f.Custom[k]))
	}
	if len(f.DocIDs) > 0 {
		out = append(out, map[string]any{"terms": map[string]any{"doc_id": f.DocIDs}})
	}
	return out
}

func sortedKeys(m map[string]string) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

// SearchRequest 为一次检索
type SearchRequest struct {
	KbID    uint
	Query   string
	Filters Filters
	Source  string // chat 或 test，写入检索日志
	Debug   bool   // 为真时返回被过滤掉的候选，便于调参
}

// Hit 为一条检索结果。分数为 nil 表示该路没有召回
type Hit struct {
	ChunkID       uint     `json:"chunkId"`
	DocID         uint     `json:"docId"`
	Version       int      `json:"version"`
	ChunkType     string   `json:"chunkType"`
	TitlePath     string   `json:"titlePath"`
	Content       string   `json:"content"`
	ImageID       uint     `json:"imageId,omitempty"`
	ImageURL      string   `json:"imageUrl,omitempty"` // 仅命中测试时签名返回
	LineStart     int      `json:"lineStart"`
	LineEnd       int      `json:"lineEnd"`
	DocName       string   `json:"docName"`
	DocTitle      string   `json:"docTitle"`
	Tags          []string `json:"tags"`
	Category      string   `json:"category,omitempty"`
	AppliesTo     string   `json:"appliesTo,omitempty"`
	EffectiveDate string   `json:"effectiveDate,omitempty"`
	SourceURL     string   `json:"sourceUrl,omitempty"`
	UpdatedAt     string   `json:"updatedAt"`

	VectorScore *float64 `json:"vectorScore,omitempty"`
	VectorRank  int      `json:"vectorRank,omitempty"`
	TextScore   *float64 `json:"textScore,omitempty"`
	TextRank    int      `json:"textRank,omitempty"`
	RRFScore    float64  `json:"rrfScore"`
	RerankScore *float64 `json:"rerankScore,omitempty"`
	Score       float64  `json:"score"`                // 最终用于排序的分数：重排序分数，或向量相似度
	DropReason  string   `json:"dropReason,omitempty"` // Debug 时被过滤的原因
}

// SearchResult 为检索结果；Degraded 为本次降级的说明，如全文检索不可用
type SearchResult struct {
	Hits     []Hit    `json:"hits"`
	Dropped  []Hit    `json:"dropped,omitempty"`
	Degraded []string `json:"degraded"`
	Reranked bool     `json:"reranked"`
	CostMs   int64    `json:"costMs"`
}

// Search 双路召回（向量 + BM25），回查 MySQL 只保留生效版本，RRF 融合后重排序，再按分数阈值过滤
func (s *Service) Search(ctx context.Context, a Actor, req SearchRequest) (res SearchResult, err error) {
	start := time.Now()
	res = SearchResult{Hits: []Hit{}, Degraded: []string{}}
	if err := s.Available(); err != nil {
		return res, err
	}
	kb, err := s.Base(a, req.KbID)
	if err != nil {
		return res, err
	}
	req.Query = strings.TrimSpace(req.Query)
	if req.Query == "" {
		return res, errors.New("请输入检索内容")
	}
	if runeLen(req.Query) > 2000 {
		req.Query = string([]rune(req.Query)[:2000])
	}
	if err := req.Filters.normalize(); err != nil {
		return res, err
	}
	aiCfg, err := s.aiConfig()
	if err != nil {
		return res, err
	}
	defer func() {
		res.CostMs = time.Since(start).Milliseconds()
		s.logQuery(kb.ID, a.UserID, req, res)
	}()
	if kb.Dimension == 0 {
		return res, nil
	}
	if err := checkEmbedding(kb, aiCfg.Embedding); err != nil {
		return res, err
	}
	set := kb.Settings

	var wg sync.WaitGroup
	var vecHits []vectorHit
	var txtHits []textHit
	var vecErr, txtErr error
	wg.Add(1)
	go func() {
		defer wg.Done()
		vectors, err := llm.Embed(ctx, aiCfg.Embedding, []string{req.Query})
		if err != nil {
			vecErr = err
			return
		}
		if len(vectors[0]) != kb.Dimension {
			vecErr = fmt.Errorf("查询向量维度为 %d，与知识库的 %d 不一致", len(vectors[0]), kb.Dimension)
			return
		}
		vecHits, vecErr = s.milvus.search(ctx, kb.Dimension, vectors[0], req.Filters.milvusExpr(kb.ID), int(math.Ceil(float64(set.VectorTopK)*overFetch)))
	}()
	if s.es != nil && set.TextTopK > 0 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			txtHits, txtErr = s.es.search(ctx, req.Query, req.Filters.esFilter(kb.ID), int(math.Ceil(float64(set.TextTopK)*overFetch)), set.TextMinMatch)
		}()
	}
	wg.Wait()
	if ctx.Err() != nil {
		return res, ctx.Err()
	}
	switch {
	case vecErr != nil && (txtErr != nil || s.es == nil || set.TextTopK == 0):
		if txtErr != nil {
			return res, fmt.Errorf("检索失败：%v；%v", vecErr, txtErr)
		}
		return res, fmt.Errorf("向量检索失败：%w", vecErr)
	case vecErr != nil:
		s.log.Warn("知识库向量检索失败，只使用全文检索", zap.Error(vecErr))
		res.Degraded = append(res.Degraded, "向量检索不可用，只使用了全文检索")
	case txtErr != nil:
		s.log.Warn("知识库全文检索失败，只使用向量检索", zap.Error(txtErr))
		res.Degraded = append(res.Degraded, "全文检索不可用，只使用了向量检索")
	}

	var dropped []Hit
	// 第一道：向量相似度过低的直接丢弃
	cands := map[uint]*Hit{}
	get := func(id uint) *Hit {
		h, ok := cands[id]
		if !ok {
			h = &Hit{ChunkID: id}
			cands[id] = h
		}
		return h
	}
	for _, v := range vecHits {
		score := v.Score
		if score < set.VectorMinScore {
			if req.Debug {
				dropped = append(dropped, Hit{ChunkID: v.ChunkID, VectorScore: &score, DropReason: fmt.Sprintf("向量相似度 %.3f 低于 %.2f", score, set.VectorMinScore)})
			}
			continue
		}
		get(v.ChunkID).VectorScore = &score
	}
	for _, t := range txtHits {
		score := t.Score
		get(t.ChunkID).TextScore = &score
	}
	valid, err := s.loadHits(kb.ID, cands)
	if err != nil {
		return res, err
	}

	// 回查后按原顺序截到 TopK，再算 RRF
	var vecList, txtList []*Hit
	for _, v := range vecHits {
		if h, ok := valid[v.ChunkID]; ok && h.VectorScore != nil && len(vecList) < set.VectorTopK {
			vecList = append(vecList, h)
		}
	}
	for _, t := range txtHits {
		if h, ok := valid[t.ChunkID]; ok && len(txtList) < set.TextTopK {
			txtList = append(txtList, h)
		}
	}
	merged := map[uint]*Hit{}
	for i, h := range vecList {
		h.VectorRank = i + 1
		h.RRFScore += set.VectorWeight / float64(rrfK+i+1)
		merged[h.ChunkID] = h
	}
	for i, h := range txtList {
		h.TextRank = i + 1
		h.RRFScore += set.TextWeight / float64(rrfK+i+1)
		merged[h.ChunkID] = h
	}
	list := make([]*Hit, 0, len(merged))
	for _, h := range merged {
		list = append(list, h)
	}
	sort.SliceStable(list, func(i, j int) bool {
		if list[i].RRFScore != list[j].RRFScore {
			return list[i].RRFScore > list[j].RRFScore
		}
		return list[i].ChunkID < list[j].ChunkID
	})
	if len(list) > rerankCandidate {
		list = list[:rerankCandidate]
	}

	var kept []*Hit
	useRerank := set.RerankEnabled && aiCfg.Rerank.Configured() && len(list) > 0
	if useRerank {
		docs := make([]string, len(list))
		for i, h := range list {
			docs[i] = truncate(embedText(h.DocTitle, h.TitlePath, h.Content), rerankDocRunes)
		}
		results, err := llm.Rerank(ctx, aiCfg.Rerank, req.Query, docs, len(docs))
		if err != nil {
			s.log.Warn("知识库重排序失败，退回向量分数过滤", zap.Error(err))
			res.Degraded = append(res.Degraded, "重排序不可用，已按向量相似度过滤")
			useRerank = false
		} else {
			res.Reranked = true
			for _, r := range results {
				h := list[r.Index]
				score := r.Score
				h.RerankScore, h.Score = &score, score
			}
			sort.SliceStable(list, func(i, j int) bool { return list[i].Score > list[j].Score })
			// 第二、三道：重排序分数过低，或远低于最高分的丢弃
			top := 0.0
			if len(list) > 0 && list[0].RerankScore != nil {
				top = *list[0].RerankScore
			}
			for _, h := range list {
				switch {
				case h.RerankScore == nil:
					h.DropReason = "重排序未返回分数"
				case *h.RerankScore < set.RerankMinScore:
					h.DropReason = fmt.Sprintf("重排序分数 %.3f 低于 %.2f", *h.RerankScore, set.RerankMinScore)
				case set.RelativeRatio > 0 && *h.RerankScore < top*set.RelativeRatio:
					h.DropReason = fmt.Sprintf("重排序分数 %.3f 低于最高分的 %.0f%%", *h.RerankScore, set.RelativeRatio*100)
				default:
					kept = append(kept, h)
					continue
				}
				dropped = append(dropped, *h)
			}
		}
	}
	if !useRerank {
		// 没有重排序时用向量相似度兜底；只命中全文的结果保留全文排名靠前的几条
		for _, h := range list {
			switch {
			case h.VectorScore != nil && *h.VectorScore >= set.FallbackMinScore:
				h.Score = *h.VectorScore
			case h.VectorScore == nil && h.TextRank > 0 && h.TextRank <= textOnlyKeep:
				h.Score = 0
			default:
				if h.VectorScore != nil {
					h.DropReason = fmt.Sprintf("未重排序，向量相似度 %.3f 低于 %.2f", *h.VectorScore, set.FallbackMinScore)
				} else {
					h.DropReason = "未重排序，只命中全文且排名靠后"
				}
				dropped = append(dropped, *h)
				continue
			}
			kept = append(kept, h)
		}
	}

	// 最后按条数和总字数截断，至少保留一条
	total := 0
	for i, h := range kept {
		n := runeLen(h.Content)
		if i >= set.TopN || (i > 0 && total+n > set.MaxContextChars) {
			for _, rest := range kept[i:] {
				rest.DropReason = "超过交给模型的条数或字数上限"
				dropped = append(dropped, *rest)
			}
			break
		}
		total += n
		res.Hits = append(res.Hits, *h)
	}
	if req.Debug {
		res.Dropped = dropped
	}
	return res, nil
}

type hitRow struct {
	model.KbChunk
	DocName       string
	DocTitle      string
	Tags          string
	Category      string
	AppliesTo     string
	EffectiveDate string
	DocUpdatedAt  time.Time
}

// loadHits 回查 MySQL：只保留属于该知识库、为文档生效版本、文档和切片都启用的切片
func (s *Service) loadHits(kbID uint, cands map[uint]*Hit) (map[uint]*Hit, error) {
	out := map[uint]*Hit{}
	if len(cands) == 0 {
		return out, nil
	}
	ids := make([]uint, 0, len(cands))
	for id := range cands {
		ids = append(ids, id)
	}
	var rows []hitRow
	err := s.db.Table("kb_chunks c").
		Select("c.*, d.name AS doc_name, d.title AS doc_title, d.tags AS tags, d.category AS category, "+
			"d.applies_to AS applies_to, d.effective_date AS effective_date, d.updated_at AS doc_updated_at").
		Joins("JOIN kb_documents d ON d.id = c.doc_id AND d.active_version = c.version").
		Where("c.id IN ? AND c.kb_id = ? AND d.kb_id = ? AND d.enabled = ? AND c.enabled = ?", ids, kbID, kbID, true, true).
		Scan(&rows).Error
	if err != nil {
		return nil, err
	}
	sources := s.sourceURLs(rows)
	for _, r := range rows {
		h := cands[r.ID]
		h.DocID, h.Version, h.ChunkType, h.TitlePath, h.Content = r.DocID, r.Version, r.ChunkType, r.TitlePath, r.Content
		h.ImageID, h.LineStart, h.LineEnd = r.ImageID, r.LineStart, r.LineEnd
		h.DocName, h.DocTitle, h.Category, h.AppliesTo, h.EffectiveDate = r.DocName, r.DocTitle, r.Category, r.AppliesTo, r.EffectiveDate
		h.UpdatedAt = r.DocUpdatedAt.Format(time.DateOnly)
		h.SourceURL = sources[r.DocID]
		h.Tags = []string{}
		_ = json.Unmarshal([]byte(r.Tags), &h.Tags)
		out[r.ID] = h
	}
	return out, nil
}

// sourceURLs 读取命中文档生效版本的来源链接
func (s *Service) sourceURLs(rows []hitRow) map[uint]string {
	out := map[uint]string{}
	seen := map[[2]uint]bool{}
	var pairs [][2]uint
	for _, r := range rows {
		k := [2]uint{r.DocID, uint(r.Version)}
		if !seen[k] {
			seen[k] = true
			pairs = append(pairs, k)
		}
	}
	for _, p := range pairs {
		var v model.KbDocVersion
		if s.db.Select("metadata").Where("doc_id = ? AND version = ?", p[0], p[1]).First(&v).Error == nil && v.Metadata.SourceURL != "" {
			out[p[0]] = v.Metadata.SourceURL
		}
	}
	return out
}

func (s *Service) logQuery(kbID, uid uint, req SearchRequest, res SearchResult) {
	entry := model.KbQueryLog{KbID: kbID, UserID: uid, Source: req.Source, Query: truncate(req.Query, 2000),
		HitCount: len(res.Hits), Degraded: truncate(strings.Join(res.Degraded, "；"), 190), CostMs: res.CostMs}
	if len(res.Hits) > 0 {
		entry.TopScore = res.Hits[0].Score
	}
	if err := s.db.Create(&entry).Error; err != nil {
		s.log.Warn("记录知识库检索日志失败", zap.Error(err))
	}
}
