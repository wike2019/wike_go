package controller

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/wike2019/wike_core/func/ctl"
	"github.com/wike2019/wike_core/kernel"
	coreModel "github.com/wike2019/wike_core/model"
	"go.uber.org/zap"
	"gorm.io/gorm"

	"github.com/wike2019/server/model"
)

const (
	maxLogBodyLen  = 16 << 10
	logTimeLayout  = "2006-01-02 15:04:05"
	maskedLogValue = "******"
	// downloadLogBody 替代文件下载的响应内容，避免把二进制文件写进日志
	downloadLogBody = "[文件下载，内容不记录]"
	// streamLogBody 替代流式回复，避免把整段生成内容写进日志
	streamLogBody  = "[流式响应，内容不记录]"
	settingLogBody = "[系统配置，内容不记录]"
	// mailLogBody 替代邮件的主题、正文、收件人和附件
	mailLogBody = "[邮件内容，不记录]"
)

// sensitiveLogKeys 为记录请求体时需要脱敏的字段，字段名（忽略大小写）包含其中任一关键字即脱敏
var sensitiveLogKeys = []string{"password", "token", "secret", "apikey", "authorization", "credential"}

type operationLogQuery struct {
	Operator  string `form:"operator"`
	Method    string `form:"method"`
	Path      string `form:"path"`
	Status    int    `form:"status"`
	StartTime string `form:"startTime"`
	EndTime   string `form:"endTime"`
}

type OperationLogController struct {
	ctl.Controller
	db     *gorm.DB
	logger *zap.Logger
}

func NewOperationLogController(coreDb *kernel.CoreDb, g *kernel.GCore, logger *zap.Logger) *OperationLogController {
	if err := model.Migrate(coreDb.DB); err != nil {
		panic("failed to migrate operation log tables: " + err.Error())
	}
	m := &OperationLogController{db: coreDb.DB, logger: logger}
	g.GlobalUse(m.record)
	return m
}

func (m *OperationLogController) Path() string {
	return "/api/v1/operation-logs"
}

func (m *OperationLogController) GroupName() string {
	return "操作日志"
}

func (m *OperationLogController) Build(r *kernel.Router, _ *kernel.GCore) {
	r.GET("", "分页查询操作日志", m.list)
	r.GET("/:id", "获取操作日志详情", m.detail)
}

// list 不返回请求体和响应体，需要时通过详情接口获取
func (m *OperationLogController) list(c *gin.Context) {
	r := m.SetContext(c)
	r.PageInit()
	var q operationLogQuery
	if err := c.ShouldBindQuery(&q); err != nil {
		r.Failed(ctl.ParamError, "查询参数格式错误")
		return
	}

	query := m.db.Model(&model.OperationLog{})
	if q.Operator = strings.TrimSpace(q.Operator); q.Operator != "" {
		query = query.Where("username LIKE ? OR nickname LIKE ?", "%"+q.Operator+"%", "%"+q.Operator+"%")
	}
	if q.Method != "" {
		query = query.Where("method = ?", q.Method)
	}
	if q.Path = strings.TrimSpace(q.Path); q.Path != "" {
		query = query.Where("path LIKE ?", "%"+q.Path+"%")
	}
	if q.Status != 0 {
		query = query.Where("status = ?", q.Status)
	}
	query, ok := whereCreatedBetween(r, query, q.StartTime, q.EndTime)
	if !ok {
		return
	}
	query = query.Session(&gorm.Session{})

	var total int64
	ctl.Error(query.Count(&total).Error, 500)
	r.FormatTotal(total)

	logs := []model.OperationLog{}
	ctl.Error(query.Omit("request", "response").Order("id DESC").Offset(r.Offset).Limit(r.Count).Find(&logs).Error, 500)
	r.OKWithList(logs)
}

// whereCreatedBetween 按 created_at 过滤，start、end 为空时不限制；格式错误时已写出失败响应并返回 false
func whereCreatedBetween(r *ctl.Controller, query *gorm.DB, start, end string) (*gorm.DB, bool) {
	for _, t := range []struct {
		value, cond string
	}{{start, "created_at >= ?"}, {end, "created_at <= ?"}} {
		if t.value == "" {
			continue
		}
		at, err := time.ParseInLocation(logTimeLayout, t.value, time.Local)
		if err != nil {
			r.Failed(ctl.ParamError, "时间格式应为 "+logTimeLayout)
			return nil, false
		}
		query = query.Where(t.cond, at)
	}
	return query, true
}

func (m *OperationLogController) detail(c *gin.Context) {
	r := m.SetContext(c)
	id, ok := parseID(r, "操作日志")
	if !ok {
		return
	}
	var log model.OperationLog
	err := m.db.First(&log, id).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		r.Failed(ctl.NotFound, "操作日志不存在")
		return
	}
	ctl.Error(err, 500)
	// 历史日志同样走当前脱敏规则，防止升级前保存的凭据通过详情接口泄露。
	if isSettingLog(log.Path) {
		log.Request, log.Response = settingLogBody, settingLogBody
	} else {
		log.Request = formatLogBody([]byte(log.Request))
		log.Response = formatLogBody([]byte(log.Response))
	}
	r.OK(log)
}

// record 为全局中间件，记录登录用户的增删改请求；GET 等只读请求、登录接口和未通过鉴权的请求不记录。
// 处理过程中发生 panic 时同样记录，之后继续向外抛出交给 CustomRecover 处理
func (m *OperationLogController) record(c *gin.Context) {
	switch c.Request.Method {
	case http.MethodGet, http.MethodHead, http.MethodOptions:
		c.Next()
		return
	}
	if c.FullPath() == mailPreviewPath {
		c.Next()
		return
	}
	start := time.Now()
	reqBody := readLogRequestBody(c)
	w := &logBodyRecorder{ResponseWriter: c.Writer}
	c.Writer = w
	defer func() {
		err := recover()
		if c.GetUint(userIDKey) != 0 {
			m.save(c, w, reqBody, time.Since(start), err)
		}
		if err != nil {
			panic(err)
		}
	}()
	c.Next()
}

func (m *OperationLogController) save(c *gin.Context, w *logBodyRecorder, reqBody string, latency time.Duration, panicErr any) {
	log := &model.OperationLog{
		UserID:    c.GetUint(userIDKey),
		IP:        c.ClientIP(),
		Method:    c.Request.Method,
		Path:      c.Request.URL.Path,
		Status:    w.Status(),
		ErrorMsg:  c.GetString("error_msg"),
		Latency:   latency.Milliseconds(),
		TraceID:   c.GetString("trace_id"),
		UserAgent: c.Request.UserAgent(),
		Request:   reqBody,
		Response:  formatLogBody(w.body.Bytes()),
	}
	if code := c.GetInt("error_code"); code != 0 {
		log.Status = code
	}
	switch {
	case isSettingLog(log.Path):
		log.Request, log.Response = settingLogBody, settingLogBody
	case w.Header().Get("Content-Disposition") != "":
		log.Response = downloadLogBody
	case strings.Contains(w.Header().Get("Content-Type"), "text/event-stream"):
		log.Response = streamLogBody
	}
	if panicErr != nil {
		log.Status, log.ErrorMsg = http.StatusInternalServerError, fmt.Sprint(panicErr)
		if se, ok := panicErr.(ctl.StatusError); ok {
			log.Status, log.ErrorMsg = se.Code, se.Msg
		}
	}

	var user model.User
	if err := m.db.Select("username", "nickname").First(&user, log.UserID).Error; err == nil {
		log.Username, log.Nickname = user.Username, user.Nickname
	}
	var api coreModel.Api
	if err := m.db.Select("api_group", "description").Where("method = ? AND path = ?", log.Method, c.FullPath()).
		First(&api).Error; err == nil {
		log.ApiGroup, log.ApiDesc = api.Group, api.Description
	}
	if err := m.db.Create(log).Error; err != nil {
		m.logger.Error("写入操作日志失败", zap.String("path", log.Path), zap.Error(err))
	}
}

// readLogRequestBody 读取并还原请求体，返回脱敏后的内容；文件上传不记录内容
func readLogRequestBody(c *gin.Context) string {
	if isSettingLog(c.Request.URL.Path) {
		return settingLogBody
	}
	if strings.HasPrefix(c.Request.URL.Path, mailPath+"/") {
		return mailLogBody
	}
	if strings.HasPrefix(c.ContentType(), "multipart/") {
		return "[文件上传，内容不记录]"
	}
	if c.Request.Body == nil {
		return ""
	}
	raw, err := io.ReadAll(c.Request.Body)
	if err != nil {
		var tooLarge *http.MaxBytesError
		if errors.As(err, &tooLarge) {
			ctl.Error(errors.New("请求体内容太长"), http.StatusRequestEntityTooLarge)
		}
		ctl.Error(errors.New("请求体读取失败"), http.StatusBadRequest)
	}
	c.Request.Body = io.NopCloser(bytes.NewReader(raw))
	return formatLogBody(raw)
}

// formatLogBody 对 JSON 内容做敏感字段脱敏，并把超过 maxLogBodyLen 的内容截断
func formatLogBody(raw []byte) string {
	if len(raw) == 0 {
		return ""
	}
	var v any
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	if dec.Decode(&v) == nil {
		if masked, err := json.Marshal(maskSensitive(v)); err == nil {
			raw = masked
		}
	}
	if len(raw) > maxLogBodyLen {
		return strings.ToValidUTF8(string(raw[:maxLogBodyLen]), "") + "...(已截断)"
	}
	return strings.ToValidUTF8(string(raw), "")
}

func maskSensitive(v any) any {
	switch val := v.(type) {
	case map[string]any:
		for k, item := range val {
			if isSensitiveLogKey(k) {
				val[k] = maskedLogValue
			} else {
				val[k] = maskSensitive(item)
			}
		}
	case []any:
		for i, item := range val {
			val[i] = maskSensitive(item)
		}
	}
	return v
}

func isSensitiveLogKey(key string) bool {
	key = strings.NewReplacer("_", "", "-", "", " ", "").Replace(strings.ToLower(key))
	for _, s := range sensitiveLogKeys {
		if strings.Contains(key, s) {
			return true
		}
	}
	return false
}

func isSettingLog(path string) bool {
	return path == "/api/v1/settings" || strings.HasPrefix(path, "/api/v1/settings/")
}

// logBodyRecorder 在写出响应的同时保留前 maxLogBodyLen+1 字节，多保留的 1 字节用于判断是否需要截断
type logBodyRecorder struct {
	gin.ResponseWriter
	body bytes.Buffer
}

func (w *logBodyRecorder) Write(b []byte) (int, error) {
	w.keep(b)
	return w.ResponseWriter.Write(b)
}

func (w *logBodyRecorder) WriteString(s string) (int, error) {
	w.keep([]byte(s))
	return w.ResponseWriter.WriteString(s)
}

// Unwrap 让 http.ResponseController 能改到连接的写超时，流式回复才不会被服务器的 WriteTimeout 掐断
func (w *logBodyRecorder) Unwrap() http.ResponseWriter {
	return w.ResponseWriter
}

func (w *logBodyRecorder) keep(b []byte) {
	if room := maxLogBodyLen + 1 - w.body.Len(); room > 0 {
		w.body.Write(b[:min(len(b), room)])
	}
}
