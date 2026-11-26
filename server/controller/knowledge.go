package controller

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/wike2019/wike_core/func/ctl"
	"github.com/wike2019/wike_core/kernel"

	"github.com/wike2019/server/knowledge"
	"github.com/wike2019/server/model"
)

const (
	kbPath = "/api/v1/kb"
	// kbImagePath 凭签名免登录访问，用于 <img> 标签无法携带 Authorization 头
	kbImagePath = kbPath + "/images/:id"
	// kbUploadDeadline 为上传大文件时放宽的读超时
	kbUploadDeadline = 10 * time.Minute
)

// KnowledgeController 提供知识库、文档、上传预览和命中测试；知识库仅创建人和超级管理员可管理
type KnowledgeController struct {
	ctl.Controller
	kb *knowledge.Service
}

func NewKnowledgeController(kb *knowledge.Service) *KnowledgeController {
	return &KnowledgeController{kb: kb}
}

func (m *KnowledgeController) Path() string {
	return kbPath
}

func (m *KnowledgeController) GroupName() string {
	return "知识库"
}

func (m *KnowledgeController) Build(r *kernel.Router, g *kernel.GCore) {
	if m.kb == nil {
		// 路由照常注册，便于授权；关闭 MySQL 时统一返回提示
		r.Use(func(c *gin.Context) {
			(&ctl.Controller{Context: c}).Failed(ctl.ParamError, kernel.ErrMysqlDisabled.Error())
		})
	} else {
		uploadLimit := m.kb.Config().MaxZipBytes + 1<<20
		g.BodyLimit(http.MethodPost, kbPath+"/bases/:id/documents/preview", uploadLimit)
		g.BodyLimit(http.MethodPost, kbPath+"/documents/:id/versions", uploadLimit)
	}

	r.GET("/bases", "获取知识库列表", m.listBases)
	r.POST("/bases", "新建知识库", m.createBase)
	r.PUT("/bases/:id", "修改知识库", m.updateBase)
	r.DELETE("/bases/:id", "删除知识库", m.deleteBase)
	r.GET("/bases/:id/documents", "获取文档列表", m.listDocs)
	r.GET("/bases/:id/metadata-options", "获取元数据筛选项", m.metadataOptions)
	r.GET("/bases/:id/tasks", "获取后台任务", m.tasks)
	r.POST("/bases/:id/documents/preview", "上传文档并解析预览", m.upload)
	r.POST("/bases/:id/search-test", "命中测试", m.searchTest)

	r.GET("/drafts/:id", "获取上传解析结果", m.draft)
	r.GET("/drafts/:id/items/:itemId/chunks", "获取草稿切片", m.draftChunks)
	r.GET("/drafts/:id/items/:itemId/file", "获取草稿原文", m.draftFile)
	r.PUT("/drafts/:id/items/:itemId/metadata", "修改草稿元数据", m.draftMetadata)
	r.POST("/drafts/:id/rechunk", "按新参数重新切片", m.rechunk)
	r.POST("/drafts/:id/confirm", "确认入库", m.confirm)
	r.DELETE("/drafts/:id", "取消上传", m.discard)

	r.GET("/documents/:id", "获取文档详情", m.docDetail)
	r.DELETE("/documents/:id", "删除文档", m.deleteDoc)
	r.PUT("/documents/:id/enabled", "启用或停用文档", m.setDocEnabled)
	r.PUT("/documents/:id/metadata", "修改文档元数据", m.docMetadata)
	r.POST("/documents/:id/versions", "上传新版本并解析预览", m.uploadVersion)
	r.POST("/documents/:id/retry", "重试建索引", m.retryDoc)
	r.GET("/documents/:id/versions/:version/file", "获取版本原文", m.versionFile)
	r.GET("/documents/:id/versions/:version/chunks", "获取版本切片", m.versionChunks)

	r.GET("/images/:id", "查看知识库图片", m.image)
	r.PUT("/images/:id", "修改图片描述", m.updateImage)
	r.POST("/images/:id/describe", "重新识别图片", m.describeImage)
}

// kbActor 为当前用户；数据权限约定未设置 operatorKey 的是超级管理员
func kbActor(r *ctl.Controller) (knowledge.Actor, bool) {
	uid := r.GetUint(userIDKey)
	if uid == 0 {
		r.Failed(ctl.UnAuthorized, "请先登录")
		return knowledge.Actor{}, false
	}
	return knowledge.Actor{UserID: uid, Admin: r.GetUint(operatorKey) == 0}, true
}

// kbFail 把业务错误写成失败响应
func kbFail(r *ctl.Controller, err error) bool {
	if err == nil {
		return false
	}
	if errors.Is(err, knowledge.ErrNotFound) {
		r.Failed(ctl.NotFound, err.Error())
	} else {
		r.Failed(ctl.ParamError, err.Error())
	}
	return true
}

func kbBind(r *ctl.Controller, out any) bool {
	if err := json.Unmarshal(r.Data, out); err != nil {
		r.Failed(ctl.ParamError, "请求体格式错误")
		return false
	}
	return true
}

func paramUint(r *ctl.Controller, name, label string) (uint, bool) {
	id, err := strconv.ParseUint(r.Param(name), 10, 64)
	if err != nil || id == 0 {
		r.Failed(ctl.ParamError, label+"ID无效")
		return 0, false
	}
	return uint(id), true
}

func (m *KnowledgeController) begin(c *gin.Context) (*ctl.Controller, knowledge.Actor, bool) {
	r := m.SetContext(c)
	a, ok := kbActor(r)
	return r, a, ok
}

func (m *KnowledgeController) listBases(c *gin.Context) {
	r, a, ok := m.begin(c)
	if !ok {
		return
	}
	list, err := m.kb.ListBases(a)
	ctl.Error(err, 500)
	r.OK(list)
}

func (m *KnowledgeController) createBase(c *gin.Context) {
	r, a, ok := m.begin(c)
	if !ok {
		return
	}
	var in knowledge.BaseInput
	if !kbBind(r, &in) {
		return
	}
	kb, err := m.kb.CreateBase(a, in)
	if kbFail(r, err) {
		return
	}
	r.OK(kb)
}

func (m *KnowledgeController) updateBase(c *gin.Context) {
	r, a, ok := m.begin(c)
	if !ok {
		return
	}
	id, ok := parseID(r, "知识库")
	if !ok {
		return
	}
	var in knowledge.BaseInput
	if !kbBind(r, &in) {
		return
	}
	kb, err := m.kb.UpdateBase(a, id, in)
	if kbFail(r, err) {
		return
	}
	r.OK(kb)
}

func (m *KnowledgeController) deleteBase(c *gin.Context) {
	r, a, ok := m.begin(c)
	if !ok {
		return
	}
	id, ok := parseID(r, "知识库")
	if !ok || kbFail(r, m.kb.DeleteBase(a, id)) {
		return
	}
	r.OKWithMsg("删除成功")
}

func (m *KnowledgeController) listDocs(c *gin.Context) {
	r, a, ok := m.begin(c)
	if !ok {
		return
	}
	id, ok := parseID(r, "知识库")
	if !ok {
		return
	}
	r.PageInit()
	docs, total, err := m.kb.ListDocs(a, id, knowledge.DocQuery{
		Keyword: c.Query("keyword"), Tag: c.Query("tag"), Category: c.Query("category"), Status: c.Query("status"),
		Offset: r.Offset, Limit: r.Count,
	})
	if kbFail(r, err) {
		return
	}
	r.FormatTotal(total)
	r.OKWithList(docs)
}

func (m *KnowledgeController) metadataOptions(c *gin.Context) {
	r, a, ok := m.begin(c)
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

func (m *KnowledgeController) tasks(c *gin.Context) {
	r, a, ok := m.begin(c)
	if !ok {
		return
	}
	id, ok := parseID(r, "知识库")
	if !ok {
		return
	}
	tasks, err := m.kb.Tasks(a, id)
	if kbFail(r, err) {
		return
	}
	r.OK(tasks)
}

// receiveUpload 读取 multipart 中的 file 和切片参数；不经过 SetContext，避免把整个文件读进内存
func (m *KnowledgeController) receiveUpload(c *gin.Context, kbID, docID uint) {
	r := &ctl.Controller{Context: c}
	a, ok := kbActor(r)
	if !ok {
		return
	}
	rc := http.NewResponseController(c.Writer)
	_ = rc.SetReadDeadline(time.Now().Add(kbUploadDeadline))
	_ = rc.SetWriteDeadline(time.Now().Add(kbUploadDeadline))
	file, header, err := c.Request.FormFile("file")
	if err != nil {
		var tooLarge *http.MaxBytesError
		if errors.As(err, &tooLarge) {
			r.Failed(ctl.ParamError, "文件超过大小上限")
			return
		}
		r.Failed(ctl.ParamError, "请选择要上传的文件")
		return
	}
	defer file.Close()
	if c.Request.MultipartForm != nil {
		defer c.Request.MultipartForm.RemoveAll()
	}
	atoi := func(name string) int {
		n, _ := strconv.Atoi(c.PostForm(name))
		return n
	}
	up, err := m.kb.CreateUpload(a, knowledge.UploadInput{
		KbID: kbID, DocID: docID, FileName: header.Filename, Body: io.Reader(file), Note: c.PostForm("note"),
		Options: model.KbChunkOptions{MaxChars: atoi("maxChars"), Overlap: atoi("overlap"), SplitLevel: atoi("splitLevel")},
	})
	if kbFail(r, err) {
		return
	}
	r.OK(up)
}

func (m *KnowledgeController) upload(c *gin.Context) {
	r := &ctl.Controller{Context: c}
	id, ok := parseID(r, "知识库")
	if !ok {
		return
	}
	m.receiveUpload(c, id, 0)
}

func (m *KnowledgeController) uploadVersion(c *gin.Context) {
	r := &ctl.Controller{Context: c}
	a, ok := kbActor(r)
	if !ok {
		return
	}
	id, ok := parseID(r, "文档")
	if !ok {
		return
	}
	detail, err := m.kb.Doc(a, id)
	if kbFail(r, err) {
		return
	}
	m.receiveUpload(c, detail.Document.KbID, id)
}

func (m *KnowledgeController) searchTest(c *gin.Context) {
	r, a, ok := m.begin(c)
	if !ok {
		return
	}
	id, ok := parseID(r, "知识库")
	if !ok {
		return
	}
	var body struct {
		Query   string            `json:"query"`
		Filters knowledge.Filters `json:"filters"`
	}
	if !kbBind(r, &body) {
		return
	}
	res, err := m.kb.Search(c.Request.Context(), a, knowledge.SearchRequest{KbID: id, Query: body.Query, Filters: body.Filters,
		Source: "test", Debug: true})
	if kbFail(r, err) {
		return
	}
	for _, hits := range [][]knowledge.Hit{res.Hits, res.Dropped} {
		for i := range hits {
			hits[i].ImageURL = m.imageURL(a, hits[i].ImageID)
		}
	}
	r.OK(res)
}

// draftView 为上传的解析结果
type draftView struct {
	Upload model.KbUpload      `json:"upload"`
	Items  []model.KbDraftItem `json:"items"`
}

func (m *KnowledgeController) draft(c *gin.Context) {
	r, a, ok := m.begin(c)
	if !ok {
		return
	}
	id, ok := parseID(r, "上传")
	if !ok {
		return
	}
	up, items, err := m.kb.Upload(a, id)
	if kbFail(r, err) {
		return
	}
	r.OK(draftView{Upload: up, Items: items})
}

func (m *KnowledgeController) draftItemIDs(r *ctl.Controller) (uint, uint, bool) {
	id, ok := parseID(r, "上传")
	if !ok {
		return 0, 0, false
	}
	itemID, ok := paramUint(r, "itemId", "文件")
	return id, itemID, ok
}

func (m *KnowledgeController) draftChunks(c *gin.Context) {
	r, a, ok := m.begin(c)
	if !ok {
		return
	}
	id, itemID, ok := m.draftItemIDs(r)
	if !ok {
		return
	}
	_, item, err := m.kb.DraftItem(a, id, itemID)
	if kbFail(r, err) {
		return
	}
	type chunkView struct {
		model.KbDraftChunk
		ImageURL string `json:"imageUrl,omitempty"`
	}
	chunks := make([]chunkView, len(item.Chunks))
	for i, ch := range item.Chunks {
		chunks[i] = chunkView{KbDraftChunk: ch, ImageURL: m.imageURL(a, ch.ImageID)}
	}
	r.OK(chunks)
}

func (m *KnowledgeController) draftFile(c *gin.Context) {
	r, a, ok := m.begin(c)
	if !ok {
		return
	}
	id, itemID, ok := m.draftItemIDs(r)
	if !ok {
		return
	}
	view, _, err := m.kb.DraftFile(a, id, itemID)
	if kbFail(r, err) {
		return
	}
	r.OK(view)
}

func (m *KnowledgeController) draftMetadata(c *gin.Context) {
	r, a, ok := m.begin(c)
	if !ok {
		return
	}
	id, itemID, ok := m.draftItemIDs(r)
	if !ok {
		return
	}
	var meta model.KbMetadata
	if !kbBind(r, &meta) {
		return
	}
	item, err := m.kb.UpdateDraftMetadata(a, id, itemID, meta)
	if kbFail(r, err) {
		return
	}
	item.Chunks = nil
	r.OK(item)
}

func (m *KnowledgeController) rechunk(c *gin.Context) {
	r, a, ok := m.begin(c)
	if !ok {
		return
	}
	id, ok := parseID(r, "上传")
	if !ok {
		return
	}
	var opts model.KbChunkOptions
	if len(r.Data) > 0 && !kbBind(r, &opts) {
		return
	}
	if kbFail(r, m.kb.Rechunk(a, id, opts)) {
		return
	}
	r.OKWithMsg("已开始重新解析")
}

func (m *KnowledgeController) confirm(c *gin.Context) {
	r, a, ok := m.begin(c)
	if !ok {
		return
	}
	id, ok := parseID(r, "上传")
	if !ok {
		return
	}
	var body struct {
		ItemIDs []uint `json:"itemIds"`
	}
	if !kbBind(r, &body) {
		return
	}
	results, err := m.kb.Confirm(a, id, body.ItemIDs)
	if kbFail(r, err) {
		return
	}
	r.OK(results)
}

func (m *KnowledgeController) discard(c *gin.Context) {
	r, a, ok := m.begin(c)
	if !ok {
		return
	}
	id, ok := parseID(r, "上传")
	if !ok || kbFail(r, m.kb.DiscardUpload(a, id)) {
		return
	}
	r.OKWithMsg("已取消")
}

func (m *KnowledgeController) docDetail(c *gin.Context) {
	r, a, ok := m.begin(c)
	if !ok {
		return
	}
	id, ok := parseID(r, "文档")
	if !ok {
		return
	}
	detail, err := m.kb.Doc(a, id)
	if kbFail(r, err) {
		return
	}
	r.OK(detail)
}

func (m *KnowledgeController) deleteDoc(c *gin.Context) {
	r, a, ok := m.begin(c)
	if !ok {
		return
	}
	id, ok := parseID(r, "文档")
	if !ok || kbFail(r, m.kb.DeleteDoc(a, id)) {
		return
	}
	r.OKWithMsg("删除成功")
}

func (m *KnowledgeController) setDocEnabled(c *gin.Context) {
	r, a, ok := m.begin(c)
	if !ok {
		return
	}
	id, ok := parseID(r, "文档")
	if !ok {
		return
	}
	var body struct {
		Enabled bool `json:"enabled"`
	}
	if !kbBind(r, &body) || kbFail(r, m.kb.SetDocEnabled(a, id, body.Enabled)) {
		return
	}
	r.OKWithMsg("保存成功")
}

func (m *KnowledgeController) docMetadata(c *gin.Context) {
	r, a, ok := m.begin(c)
	if !ok {
		return
	}
	id, ok := parseID(r, "文档")
	if !ok {
		return
	}
	var meta model.KbMetadata
	if !kbBind(r, &meta) {
		return
	}
	fieldErrs, err := m.kb.UpdateDocMetadata(a, id, meta)
	if len(fieldErrs) > 0 {
		msgs := make([]string, 0, len(fieldErrs))
		for _, msg := range fieldErrs {
			msgs = append(msgs, msg)
		}
		r.Failed(ctl.ParamError, strings.Join(msgs, "；"))
		return
	}
	if kbFail(r, err) {
		return
	}
	r.OKWithMsg("已生成新版本，建索引完成后生效")
}

func (m *KnowledgeController) retryDoc(c *gin.Context) {
	r, a, ok := m.begin(c)
	if !ok {
		return
	}
	id, ok := parseID(r, "文档")
	if !ok || kbFail(r, m.kb.RetryDoc(a, id)) {
		return
	}
	r.OKWithMsg("已重新开始建索引")
}

func (m *KnowledgeController) docVersion(r *ctl.Controller) (uint, int, bool) {
	id, ok := parseID(r, "文档")
	if !ok {
		return 0, 0, false
	}
	v, err := strconv.Atoi(r.Param("version"))
	if err != nil || v <= 0 {
		r.Failed(ctl.ParamError, "版本号无效")
		return 0, 0, false
	}
	return id, v, true
}

func (m *KnowledgeController) versionFile(c *gin.Context) {
	r, a, ok := m.begin(c)
	if !ok {
		return
	}
	id, v, ok := m.docVersion(r)
	if !ok {
		return
	}
	view, err := m.kb.VersionFile(a, id, v)
	if kbFail(r, err) {
		return
	}
	r.OK(view)
}

func (m *KnowledgeController) versionChunks(c *gin.Context) {
	r, a, ok := m.begin(c)
	if !ok {
		return
	}
	id, v, ok := m.docVersion(r)
	if !ok {
		return
	}
	chunks, err := m.kb.VersionChunks(a, id, v)
	if kbFail(r, err) {
		return
	}
	type chunkView struct {
		model.KbChunk
		ImageURL string `json:"imageUrl,omitempty"`
	}
	out := make([]chunkView, len(chunks))
	for i, ch := range chunks {
		out[i] = chunkView{KbChunk: ch, ImageURL: m.imageURL(a, ch.ImageID)}
	}
	r.OK(out)
}

// imageURL 为切片引用的图片生成签名地址，没有图片时为空
func (m *KnowledgeController) imageURL(a knowledge.Actor, id uint) string {
	if id == 0 {
		return ""
	}
	return m.kb.Signer().SignURL(id, a.UserID)
}

// image 凭签名访问，签名绑定图片、用户和过期时间；仍会校验该用户当前能否查看图片所属的知识库
func (m *KnowledgeController) image(c *gin.Context) {
	id, err := strconv.ParseUint(c.Param("id"), 10, 64)
	uid, err2 := strconv.ParseUint(c.Query("uid"), 10, 64)
	exp, err3 := strconv.ParseInt(c.Query("exp"), 10, 64)
	if err != nil || err2 != nil || err3 != nil || !m.kb.Signer().Verify(uint(id), uint(uid), exp, c.Query("sig")) {
		c.String(http.StatusForbidden, "图片链接无效或已过期")
		return
	}
	a, err := m.kb.UserActor(uint(uid))
	if err != nil {
		c.String(http.StatusForbidden, "无权查看该图片")
		return
	}
	img, f, err := m.kb.Image(a, uint(id))
	if err != nil {
		c.String(http.StatusNotFound, "图片不存在")
		return
	}
	defer f.Close()
	h := c.Writer.Header()
	h.Set("Content-Type", img.Mime)
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("Content-Security-Policy", "default-src 'none'; sandbox")
	h.Set("Cache-Control", "private, max-age=3600")
	http.ServeContent(c.Writer, c.Request, "", img.UpdatedAt, f)
}

func (m *KnowledgeController) updateImage(c *gin.Context) {
	r, a, ok := m.begin(c)
	if !ok {
		return
	}
	id, ok := parseID(r, "图片")
	if !ok {
		return
	}
	var body struct {
		Summary     string `json:"summary"`
		Description string `json:"description"`
		UploadID    uint   `json:"uploadId"`
	}
	if !kbBind(r, &body) || kbFail(r, m.kb.UpdateImage(a, id, body.Summary, body.Description, body.UploadID)) {
		return
	}
	r.OKWithMsg("保存成功")
}

func (m *KnowledgeController) describeImage(c *gin.Context) {
	r, a, ok := m.begin(c)
	if !ok {
		return
	}
	id, ok := parseID(r, "图片")
	if !ok {
		return
	}
	var body struct {
		UploadID uint `json:"uploadId"`
	}
	if len(r.Data) > 0 && !kbBind(r, &body) {
		return
	}
	if kbFail(r, m.kb.RedescribeImage(a, id, body.UploadID)) {
		return
	}
	r.OKWithMsg("已开始重新识别")
}
