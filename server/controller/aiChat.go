package controller

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/gin-gonic/gin"
	"github.com/spf13/viper"
	"github.com/wike2019/wike_core/func/ctl"
	"github.com/wike2019/wike_core/kernel"
	"gorm.io/gorm"

	"github.com/wike2019/server/knowledge"
	"github.com/wike2019/server/llm"
	"github.com/wike2019/server/model"
	"github.com/wike2019/server/search"
)

const (
	defaultAIChatTimeout = 5 * time.Minute
	maxChatInputRunes    = 16000
	maxChatTitleRunes    = 32
	autoTitleRunes       = 24
	maxStoredRunes       = 100000
	maxHistoryMessages   = 40
	maxHistoryRunes      = 48000
	maxChatMessages      = 500
	chatSystemPrompt     = "你是一个乐于助人的助手。请使用简体中文回答，并用 Markdown 组织内容。"
	writeSlack           = 2 * time.Minute
)

// chatWebSearch 可在测试中替换，避免访问外网
var chatWebSearch = search.Query

// AIChatController 提供当前用户自己的大模型对话，调用系统配置中的查询模型
type AIChatController struct {
	ctl.Controller
	db         *gorm.DB
	kb         *knowledge.Service // 为 nil 时不支持知识库问答
	timeout    time.Duration
	generating sync.Map
}

func NewAIChatController(coreDb *kernel.CoreDb, cfg *viper.Viper, kb *knowledge.Service) *AIChatController {
	if err := model.Migrate(coreDb.DB); err != nil {
		panic("failed to migrate ai chat tables: " + err.Error())
	}
	m := &AIChatController{db: coreDb.DB, kb: kb, timeout: defaultAIChatTimeout}
	if cfg != nil {
		if d := cfg.GetDuration("ai_chat.timeout"); d > 0 {
			m.timeout = d
		}
	}
	return m
}

func (m *AIChatController) Path() string {
	return "/api/v1/ai-chats"
}

func (m *AIChatController) GroupName() string {
	return "大模型聊天"
}

func (m *AIChatController) Build(r *kernel.Router, _ *kernel.GCore) {
	r.GET("", "获取对话列表", m.list)
	r.GET("/meta", "获取查询模型信息", m.meta)
	r.GET("/knowledge-bases", "获取可用于问答的知识库", m.knowledgeBases)
	r.GET("/knowledge-bases/:id/options", "获取知识库的元数据筛选项", m.knowledgeOptions)
	r.PUT("/:id", "重命名对话", m.rename)
	r.DELETE("/:id", "删除对话", m.remove)
	r.GET("/:id/messages", "获取对话消息", m.messages)
	r.POST("/completions", "发送消息并流式回复", m.complete)
	r.POST("/:id/regenerate", "重新生成最后一条回复", m.regenerate)
}

func (m *AIChatController) meta(c *gin.Context) {
	r := m.SetContext(c)
	if _, ok := chatUser(r); !ok {
		return
	}
	cfg, err := loadAIConfig(m.db)
	ctl.Error(err, 500)
	r.OK(gin.H{"configured": cfg.Chat.Configured(), "model": cfg.Chat.Model})
}

func (m *AIChatController) list(c *gin.Context) {
	r := m.SetContext(c)
	uid, ok := chatUser(r)
	if !ok {
		return
	}
	sessions := []model.ChatSession{}
	ctl.Error(m.db.Where("user_id = ?", uid).Order("updated_at DESC, id DESC").Limit(200).Find(&sessions).Error, 500)
	r.OK(sessions)
}

func (m *AIChatController) messages(c *gin.Context) {
	r := m.SetContext(c)
	uid, ok := chatUser(r)
	if !ok {
		return
	}
	session, ok := m.owned(r, uid)
	if !ok {
		return
	}
	items := []model.ChatMessage{}
	ctl.Error(m.db.Where("session_id = ?", session.ID).Order("id DESC").Limit(maxChatMessages).Find(&items).Error, 500)
	for i, j := 0, len(items)-1; i < j; i, j = i+1, j-1 {
		items[i], items[j] = items[j], items[i]
	}
	for i := range items {
		m.signCitations(uid, items[i].Citations)
	}
	r.OK(items)
}

func (m *AIChatController) rename(c *gin.Context) {
	r := m.SetContext(c)
	uid, ok := chatUser(r)
	if !ok {
		return
	}
	session, ok := m.owned(r, uid)
	if !ok {
		return
	}
	var body struct {
		Title string `json:"title"`
	}
	if err := json.Unmarshal(r.Data, &body); err != nil {
		r.Failed(ctl.ParamError, "请求体格式错误")
		return
	}
	title := strings.TrimSpace(body.Title)
	switch {
	case title == "":
		r.Failed(ctl.ParamError, "标题不能为空")
		return
	case utf8.RuneCountInString(title) > maxChatTitleRunes:
		r.Failed(ctl.ParamError, fmt.Sprintf("标题不能超过%d个字符", maxChatTitleRunes))
		return
	}
	ctl.Error(m.db.Model(&session).Update("title", title).Error, 500)
	r.OKWithMsg("保存成功")
}

func (m *AIChatController) remove(c *gin.Context) {
	r := m.SetContext(c)
	uid, ok := chatUser(r)
	if !ok {
		return
	}
	session, ok := m.owned(r, uid)
	if !ok {
		return
	}
	if !m.lock(r, session.ID) {
		return
	}
	defer m.generating.Delete(session.ID)
	err := m.db.Transaction(func(tx *gorm.DB) error {
		if err := tx.Where("session_id = ?", session.ID).Delete(&model.ChatMessage{}).Error; err != nil {
			return err
		}
		return tx.Delete(&model.ChatSession{}, session.ID).Error
	})
	ctl.Error(err, 500)
	r.OKWithMsg("删除成功")
}

func (m *AIChatController) complete(c *gin.Context) {
	r := m.SetContext(c)
	uid, ok := chatUser(r)
	if !ok {
		return
	}
	var body struct {
		SessionID uint   `json:"sessionId"`
		Content   string `json:"content"`
		Search    bool   `json:"search"`
		chatKbRequest
	}
	if err := json.Unmarshal(r.Data, &body); err != nil {
		r.Failed(ctl.ParamError, "请求体格式错误")
		return
	}
	content := strings.TrimSpace(body.Content)
	switch {
	case content == "":
		r.Failed(ctl.ParamError, "请输入内容")
		return
	case utf8.RuneCountInString(content) > maxChatInputRunes:
		r.Failed(ctl.ParamError, fmt.Sprintf("内容不能超过%d个字符", maxChatInputRunes))
		return
	}
	kbReq, ok := m.checkKb(r, body.chatKbRequest)
	if !ok {
		return
	}
	if kbReq.KbID != 0 {
		body.Search = false
	}
	cfg, ok := m.chatConfig(r)
	if !ok {
		return
	}

	var session model.ChatSession
	if body.SessionID == 0 {
		session = model.ChatSession{UserID: uid, Title: chatTitle(content)}
		ctl.Error(m.db.Create(&session).Error, 500)
	} else {
		var found bool
		session, found = m.sessionOf(r, uid, body.SessionID)
		if !found {
			return
		}
	}
	if !m.lock(r, session.ID) {
		if body.SessionID == 0 {
			_ = m.db.Delete(&model.ChatSession{}, session.ID).Error
		}
		return
	}
	defer m.generating.Delete(session.ID)

	msg := model.ChatMessage{SessionID: session.ID, Role: model.ChatRoleUser, Content: content, WebSearch: body.Search,
		KbID: kbReq.KbID, KbFilters: kbReq.filtersJSON()}
	ctl.Error(m.db.Create(&msg).Error, 500)
	ctl.Error(m.db.Model(&session).Update("updated_at", time.Now()).Error, 500)
	history, err := m.history(session.ID)
	ctl.Error(err, 500)
	m.reply(c, cfg, session, history, body.Search, kbReq, nil)
}

func (m *AIChatController) regenerate(c *gin.Context) {
	r := m.SetContext(c)
	uid, ok := chatUser(r)
	if !ok {
		return
	}
	session, ok := m.owned(r, uid)
	if !ok {
		return
	}
	cfg, ok := m.chatConfig(r)
	if !ok {
		return
	}
	if !m.lock(r, session.ID) {
		return
	}
	defer m.generating.Delete(session.ID)

	var replacement chatReplacement
	var last model.ChatMessage
	err := m.db.Where("session_id = ?", session.ID).Order("id DESC").First(&last).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		r.Failed(ctl.ParamError, "没有可重新生成的提问")
		return
	}
	ctl.Error(err, 500)
	if last.Role == model.ChatRoleAssistant {
		replacement.AnswerID = last.ID
		last = model.ChatMessage{}
		err = m.db.Where("session_id = ? AND id < ?", session.ID, replacement.AnswerID).Order("id DESC").First(&last).Error
		if errors.Is(err, gorm.ErrRecordNotFound) {
			r.Failed(ctl.ParamError, "没有可重新生成的提问")
			return
		}
		ctl.Error(err, 500)
	}
	if last.Role != model.ChatRoleUser {
		r.Failed(ctl.ParamError, "没有可重新生成的提问")
		return
	}
	var body struct {
		Search bool `json:"search"`
		chatKbRequest
	}
	if len(r.Data) > 0 {
		if err := json.Unmarshal(r.Data, &body); err != nil {
			r.Failed(ctl.ParamError, "请求体格式错误")
			return
		}
	}
	kbReq, ok := m.checkKb(r, body.chatKbRequest)
	if !ok {
		return
	}
	if kbReq.KbID != 0 {
		body.Search = false
	}
	replacement.QuestionID = last.ID
	replacement.Search, replacement.Kb = body.Search, kbReq
	history, err := m.history(session.ID)
	ctl.Error(err, 500)
	if replacement.AnswerID != 0 {
		history = history[:len(history)-1]
	}
	m.reply(c, cfg, session, history, body.Search, kbReq, &replacement)
}

// 重新生成期间保留原答案及提问设置，仅在完整回复保存成功后原子替换。
type chatReplacement struct {
	AnswerID, QuestionID uint
	Search               bool
	Kb                   chatKbRequest
}

func (m *AIChatController) saveReply(saved *model.ChatMessage, replacement *chatReplacement) error {
	return m.db.Transaction(func(tx *gorm.DB) error {
		if err := tx.Create(saved).Error; err != nil {
			return err
		}
		if replacement != nil {
			if replacement.AnswerID != 0 {
				if err := tx.Where("id = ? AND session_id = ?", replacement.AnswerID, saved.SessionID).Delete(&model.ChatMessage{}).Error; err != nil {
					return err
				}
			}
			if err := tx.Model(&model.ChatMessage{}).Where("id = ? AND session_id = ?", replacement.QuestionID, saved.SessionID).
				Updates(map[string]any{"web_search": replacement.Search, "kb_id": replacement.Kb.KbID, "kb_filters": replacement.Kb.filtersJSON()}).Error; err != nil {
				return err
			}
		}
		res := tx.Model(&model.ChatSession{}).Where("id = ?", saved.SessionID).Update("updated_at", time.Now())
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected == 0 {
			return errors.New("对话不存在")
		}
		return nil
	})
}

// chatKbRequest 为提问时选择的知识库和元数据过滤条件
type chatKbRequest struct {
	KbID      uint              `json:"kbId"`
	KbFilters knowledge.Filters `json:"kbFilters"`
	actor     knowledge.Actor
}

func (k chatKbRequest) filtersJSON() json.RawMessage {
	if k.KbID == 0 {
		return nil
	}
	data, _ := json.Marshal(k.KbFilters)
	return data
}

// checkKb 校验知识库存在且当前用户可用，失败时已写出失败响应
func (m *AIChatController) checkKb(r *ctl.Controller, req chatKbRequest) (chatKbRequest, bool) {
	if req.KbID == 0 {
		return req, true
	}
	if m.kb == nil || m.kb.Available() != nil {
		r.Failed(ctl.ParamError, "知识库功能未启用")
		return req, false
	}
	a, ok := kbActor(r)
	if !ok {
		return req, false
	}
	if _, err := m.kb.Base(a, req.KbID); err != nil {
		kbFail(r, err)
		return req, false
	}
	req.actor = a
	return req, true
}

func (m *AIChatController) knowledgeBases(c *gin.Context) {
	r := m.SetContext(c)
	type item struct {
		ID          uint   `json:"id"`
		Name        string `json:"name"`
		Description string `json:"description"`
		DocCount    int64  `json:"docCount"`
	}
	out := []item{}
	if m.kb == nil || m.kb.Available() != nil {
		r.OK(out)
		return
	}
	a, ok := kbActor(r)
	if !ok {
		return
	}
	list, err := m.kb.ListBases(a)
	ctl.Error(err, 500)
	for _, b := range list {
		out = append(out, item{ID: b.ID, Name: b.Name, Description: b.Description, DocCount: b.DocCount})
	}
	r.OK(out)
}

func (m *AIChatController) knowledgeOptions(c *gin.Context) {
	r := m.SetContext(c)
	if m.kb == nil {
		r.Failed(ctl.ParamError, "知识库功能未启用")
		return
	}
	a, ok := kbActor(r)
	if !ok {
		return
	}
	id, ok := parseID(r, "知识库")
	if !ok {
		return
	}
	opts, err := m.kb.MetadataOptions(a, id)
	if kbFail(r, err) {
		return
	}
	r.OK(opts)
}

// signCitations 为知识库引用中的图片生成签名地址
func (m *AIChatController) signCitations(uid uint, cites []model.ChatCitation) {
	if m.kb == nil {
		return
	}
	for i := range cites {
		cites[i].Images = nil
		for _, id := range cites[i].ImageIDs {
			cites[i].Images = append(cites[i].Images, model.ChatImage{ID: id, Path: knowledge.ImagePath(id), URL: m.kb.Signer().SignURL(id, uid)})
		}
	}
}

func kbCitations(kbID uint, hits []knowledge.Hit) []model.ChatCitation {
	out := make([]model.ChatCitation, 0, len(hits))
	for _, h := range hits {
		cite := model.ChatCitation{Kind: model.ChatCitationKb, Title: h.DocTitle, URL: h.SourceURL, Snippet: truncateRunes(h.Content, 300),
			KbID: kbID, DocID: h.DocID, Version: h.Version, ChunkID: h.ChunkID, TitlePath: h.TitlePath,
			AppliesTo: h.AppliesTo, EffectiveDate: h.EffectiveDate, Score: h.Score}
		if cite.Title == "" {
			cite.Title = h.DocName
		}
		if h.ImageID != 0 {
			cite.ImageIDs = []uint{h.ImageID}
		}
		out = append(out, cite)
	}
	return out
}

// withKnowledgeContext 把知识库资料附在最后一条用户消息上，只影响发给模型的内容
func withKnowledgeContext(msgs []llm.Message, prompt string) []llm.Message {
	out := append([]llm.Message(nil), msgs...)
	for i := len(out) - 1; i >= 0; i-- {
		if out[i].Role == "user" {
			out[i].Content += "\n\n" + prompt
			return out
		}
	}
	return append(out, llm.Message{Role: "system", Content: prompt})
}

// reply 开始 SSE，并把模型输出保存为助手消息。客户端断开时仍保存已生成的内容。
// useSearch 为真时先检索网页，把结果交给模型，并随助手消息保存来源。
func (m *AIChatController) reply(c *gin.Context, cfg model.AIModelConfig, session model.ChatSession, history []model.ChatMessage, useSearch bool, kbReq chatKbRequest, replacement *chatReplacement) {
	h := c.Writer.Header()
	h.Set("Content-Type", "text/event-stream")
	h.Set("Cache-Control", "no-cache")
	h.Set("Connection", "keep-alive")
	h.Set("X-Accel-Buffering", "no")
	c.Writer.WriteHeader(http.StatusOK)
	if err := writeSSE(c, "session", gin.H{"id": session.ID, "title": session.Title}); err != nil {
		return
	}
	messages := buildChatMessages(history)
	var citations []model.ChatCitation
	if useSearch {
		if c.Request.Context().Err() != nil {
			return
		}
		results, searchErr := chatWebSearch(c.Request.Context(), searchQuery(history))
		if c.Request.Context().Err() != nil {
			return
		}
		citations = citationsFrom(results)
		payload := gin.H{"results": citations}
		if searchErr != nil {
			payload["message"] = "联网搜索失败，将仅根据已有知识回答"
			citations = nil
		}
		if err := writeSSE(c, "search", payload); err != nil {
			return
		}
		messages = withSearchContext(messages, citations, searchErr)
	}
	if kbReq.KbID != 0 {
		var done bool
		messages, citations, done = m.knowledgeContext(c, session, history, messages, kbReq, replacement)
		if done {
			return
		}
	}

	ctx, cancel := context.WithTimeout(c.Request.Context(), m.timeout)
	defer cancel()
	deltas := make(chan llm.Delta, 16)
	errCh := make(chan error, 1)
	go func() {
		errCh <- llm.Stream(ctx, cfg, messages, func(d llm.Delta) error {
			select {
			case deltas <- d:
				return nil
			case <-ctx.Done():
				return ctx.Err()
			}
		})
		close(deltas)
	}()

	var content, reasoning limitedText
	content.max, reasoning.max = maxStoredRunes, maxStoredRunes
	ticker := time.NewTicker(15 * time.Second)
	defer ticker.Stop()
	var streamErr error
	stopped := false
loop:
	for {
		select {
		case d, open := <-deltas:
			if !open {
				if err := <-errCh; streamErr == nil {
					streamErr = err
				}
				break loop
			}
			if stopped {
				continue
			}
			content.add(d.Content)
			reasoning.add(d.Reasoning)
			if content.cut || reasoning.cut {
				stopped = true
				streamErr = errors.New("回复过长，已停止生成")
				cancel()
				continue
			}
			if c.Request.Context().Err() != nil {
				stopped = true
				cancel()
				continue
			}
			if err := writeSSE(c, "delta", deltaPayload(d)); err != nil {
				streamErr = err
				stopped = true
				cancel()
			}
		case <-ticker.C:
			extendWriteDeadline(c.Writer)
			if _, err := c.Writer.Write([]byte(": ping\n\n")); err != nil {
				streamErr = err
				stopped = true
				cancel()
				continue
			}
			c.Writer.Flush()
		}
	}

	var saved model.ChatMessage
	if (content.b.Len() > 0 || reasoning.b.Len() > 0) &&
		(replacement == nil || (streamErr == nil && ctx.Err() == nil)) {
		saved = model.ChatMessage{
			SessionID: session.ID,
			Role:      model.ChatRoleAssistant,
			Content:   content.b.String(),
			Reasoning: reasoning.b.String(),
			Citations: citations,
		}
		if err := m.saveReply(&saved, replacement); err != nil {
			streamErr = err
		}
	}
	if c.Request.Context().Err() != nil {
		return
	}
	switch msg := publicStreamErr(streamErr); {
	case msg != "":
		_ = writeSSE(c, "error", gin.H{"message": msg})
	case saved.ID != 0:
		_ = writeSSE(c, "done", gin.H{"messageId": saved.ID})
	default:
		_ = writeSSE(c, "error", gin.H{"message": "模型未返回任何回复"})
	}
}

// knowledgeContext 检索知识库并把资料加入发给模型的消息，同时推送 knowledge 事件。
// done 为真表示已结束本次回复：检索失败，或严格模式下没有命中资料（直接回复未找到，不调用模型）
func (m *AIChatController) knowledgeContext(c *gin.Context, session model.ChatSession, history []model.ChatMessage,
	messages []llm.Message, kbReq chatKbRequest, replacement *chatReplacement) ([]llm.Message, []model.ChatCitation, bool) {
	res, err := m.kb.Search(c.Request.Context(), kbReq.actor, knowledge.SearchRequest{
		KbID: kbReq.KbID, Query: searchQuery(history), Filters: kbReq.KbFilters, Source: "chat"})
	if c.Request.Context().Err() != nil {
		return nil, nil, true
	}
	if err != nil {
		_ = writeSSE(c, "error", gin.H{"message": "知识库检索失败：" + err.Error()})
		return nil, nil, true
	}
	citations := kbCitations(kbReq.KbID, res.Hits)
	signed := append([]model.ChatCitation(nil), citations...)
	m.signCitations(session.UserID, signed)
	payload := gin.H{"results": signed, "degraded": res.Degraded}
	kb, err := m.kb.Base(kbReq.actor, kbReq.KbID)
	if err != nil {
		_ = writeSSE(c, "error", gin.H{"message": err.Error()})
		return nil, nil, true
	}
	if len(res.Hits) == 0 {
		payload["message"] = "知识库中没有找到相关内容"
	}
	if err := writeSSE(c, "knowledge", payload); err != nil {
		return nil, nil, true
	}
	if len(res.Hits) > 0 {
		return withKnowledgeContext(messages, knowledge.ContextPrompt(res.Hits)), citations, false
	}
	if !kb.Settings.StrictMode {
		return withKnowledgeContext(messages, knowledge.LenientPrompt), nil, false
	}
	saved := model.ChatMessage{SessionID: session.ID, Role: model.ChatRoleAssistant, Content: knowledge.NoAnswerReply}
	if err := m.saveReply(&saved, replacement); err != nil {
		_ = writeSSE(c, "error", gin.H{"message": err.Error()})
		return nil, nil, true
	}
	if writeSSE(c, "delta", gin.H{"content": knowledge.NoAnswerReply}) == nil {
		_ = writeSSE(c, "done", gin.H{"messageId": saved.ID})
	}
	return nil, nil, true
}

func (m *AIChatController) chatConfig(r *ctl.Controller) (model.AIModelConfig, bool) {
	cfg, err := loadAIConfig(m.db)
	ctl.Error(err, 500)
	if !cfg.Chat.Configured() {
		r.Failed(ctl.ParamError, "请先在系统配置中启用查询模型")
		return model.AIModelConfig{}, false
	}
	return cfg.Chat, true
}

func (m *AIChatController) lock(r *ctl.Controller, id uint) bool {
	if _, loaded := m.generating.LoadOrStore(id, struct{}{}); loaded {
		r.Failed(ctl.ParamError, "该对话正在生成回复")
		return false
	}
	return true
}

func (m *AIChatController) owned(r *ctl.Controller, uid uint) (model.ChatSession, bool) {
	id, ok := parseID(r, "对话")
	if !ok {
		return model.ChatSession{}, false
	}
	return m.sessionOf(r, uid, id)
}

func (m *AIChatController) sessionOf(r *ctl.Controller, uid, id uint) (model.ChatSession, bool) {
	var session model.ChatSession
	err := m.db.Where("id = ? AND user_id = ?", id, uid).First(&session).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		r.Failed(ctl.NotFound, "对话不存在")
		return model.ChatSession{}, false
	}
	ctl.Error(err, 500)
	return session, true
}

func (m *AIChatController) history(sessionID uint) ([]model.ChatMessage, error) {
	items := []model.ChatMessage{}
	err := m.db.Where("session_id = ?", sessionID).Order("id ASC").Find(&items).Error
	return items, err
}

func chatUser(r *ctl.Controller) (uint, bool) {
	uid := r.GetUint(userIDKey)
	if uid == 0 {
		r.Failed(ctl.UnAuthorized, "请先登录")
		return 0, false
	}
	return uid, true
}

func chatTitle(content string) string {
	content = strings.Join(strings.Fields(content), " ")
	r := []rune(content)
	if len(r) == 0 {
		return "新对话"
	}
	if len(r) > autoTitleRunes {
		return string(r[:autoTitleRunes]) + "…"
	}
	return string(r)
}

func searchQuery(history []model.ChatMessage) string {
	for i := len(history) - 1; i >= 0; i-- {
		if history[i].Role == model.ChatRoleUser {
			return history[i].Content
		}
	}
	return ""
}

func citationsFrom(results []search.Result) []model.ChatCitation {
	out := make([]model.ChatCitation, 0, len(results))
	for _, item := range results {
		out = append(out, model.ChatCitation{Title: item.Title, URL: item.URL, Snippet: item.Snippet})
	}
	return out
}

// withSearchContext 把本次检索结果附在最后一条用户消息上，只影响发给模型的内容
func withSearchContext(msgs []llm.Message, cites []model.ChatCitation, searchErr error) []llm.Message {
	out := append([]llm.Message(nil), msgs...)
	var b strings.Builder
	switch {
	case searchErr != nil:
		b.WriteString("联网搜索失败。请根据已有知识回答，并说明这次没有查到网页。")
	case len(cites) == 0:
		b.WriteString("联网搜索没有返回结果。请根据已有知识回答，并说明未能查到网页来源，不要编造链接。")
	default:
		b.WriteString("以下是联网搜索结果。请优先依据这些结果回答，引用处用 [序号] 标注。结果不足或与问题无关时要说明，不要编造链接或来源。")
		for i, cite := range cites {
			fmt.Fprintf(&b, "\n\n[%d] %s\n%s\n%s", i+1, cite.Title, cite.URL, cite.Snippet)
		}
	}
	for i := len(out) - 1; i >= 0; i-- {
		if out[i].Role == "user" {
			out[i].Content += "\n\n" + b.String()
			return out
		}
	}
	return append(out, llm.Message{Role: "system", Content: b.String()})
}

func buildChatMessages(history []model.ChatMessage) []llm.Message {
	if len(history) > maxHistoryMessages {
		history = history[len(history)-maxHistoryMessages:]
	}
	total := 0
	start := 0
	for i := len(history) - 1; i >= 0; i-- {
		n := utf8.RuneCountInString(history[i].Content)
		if i < len(history)-1 && total+n > maxHistoryRunes {
			start = i + 1
			break
		}
		total += n
	}
	out := make([]llm.Message, 0, len(history)-start+1)
	out = append(out, llm.Message{Role: "system", Content: chatSystemPrompt})
	for _, item := range history[start:] {
		if item.Role != model.ChatRoleUser && item.Role != model.ChatRoleAssistant {
			continue
		}
		content := item.Content
		if item.Role == model.ChatRoleAssistant && content == "" {
			content = item.Reasoning
		}
		out = append(out, llm.Message{Role: item.Role, Content: content})
	}
	return out
}

func publicStreamErr(err error) string {
	switch {
	case err == nil || errors.Is(err, context.Canceled):
		return ""
	case errors.Is(err, context.DeadlineExceeded):
		return "请求模型服务超时"
	default:
		return err.Error()
	}
}

func deltaPayload(d llm.Delta) gin.H {
	payload := gin.H{}
	if d.Content != "" {
		payload["content"] = d.Content
	}
	if d.Reasoning != "" {
		payload["reasoning"] = d.Reasoning
	}
	return payload
}

func writeSSE(c *gin.Context, event string, payload any) error {
	extendWriteDeadline(c.Writer)
	data, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	if _, err = fmt.Fprintf(c.Writer, "event: %s\ndata: %s\n\n", event, data); err != nil {
		return err
	}
	c.Writer.Flush()
	return nil
}

func extendWriteDeadline(w http.ResponseWriter) {
	_ = http.NewResponseController(w).SetWriteDeadline(time.Now().Add(writeSlack))
}

// limitedText 最多保留 max 个字符，超出时截断并标记 cut
type limitedText struct {
	b   strings.Builder
	n   int
	max int
	cut bool
}

func (t *limitedText) add(s string) {
	if s == "" || t.cut {
		return
	}
	remain := t.max - t.n
	r := []rune(s)
	if len(r) > remain {
		s = string(r[:remain])
		t.cut = true
	}
	t.b.WriteString(s)
	t.n += utf8.RuneCountInString(s)
}
