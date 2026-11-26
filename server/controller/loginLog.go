package controller

import (
	"strings"

	"github.com/gin-gonic/gin"
	"github.com/wike2019/wike_core/func/ctl"
	"github.com/wike2019/wike_core/kernel"
	"go.uber.org/zap"
	"gorm.io/gorm"

	"github.com/wike2019/server/model"
)

type loginLogQuery struct {
	Username  string `form:"username"`
	Success   *bool  `form:"success"`
	StartTime string `form:"startTime"`
	EndTime   string `form:"endTime"`
}

type LoginLogController struct {
	ctl.Controller
	db *gorm.DB
}

func NewLoginLogController(coreDb *kernel.CoreDb) *LoginLogController {
	if err := model.Migrate(coreDb.DB); err != nil {
		panic("failed to migrate login log tables: " + err.Error())
	}
	return &LoginLogController{db: coreDb.DB}
}

func (m *LoginLogController) Path() string {
	return "/api/v1/login-logs"
}

func (m *LoginLogController) GroupName() string {
	return "登录日志"
}

func (m *LoginLogController) Build(r *kernel.Router, _ *kernel.GCore) {
	r.GET("", "分页查询登录日志", m.list)
}

func (m *LoginLogController) list(c *gin.Context) {
	r := m.SetContext(c)
	r.PageInit()
	var q loginLogQuery
	if err := c.ShouldBindQuery(&q); err != nil {
		r.Failed(ctl.ParamError, "查询参数格式错误")
		return
	}

	query := m.db.Model(&model.LoginLog{})
	if q.Username = strings.TrimSpace(q.Username); q.Username != "" {
		query = query.Where("username LIKE ?", "%"+q.Username+"%")
	}
	if q.Success != nil {
		query = query.Where("success = ?", *q.Success)
	}
	query, ok := whereCreatedBetween(r, query, q.StartTime, q.EndTime)
	if !ok {
		return
	}
	query = query.Session(&gorm.Session{})

	var total int64
	ctl.Error(query.Count(&total).Error, 500)
	r.FormatTotal(total)

	logs := []model.LoginLog{}
	ctl.Error(query.Order("id DESC").Offset(r.Offset).Limit(r.Count).Find(&logs).Error, 500)
	r.OKWithList(logs)
}

// saveLoginLog 写入失败只记日志，不影响登录结果
func saveLoginLog(db *gorm.DB, logger *zap.Logger, c *gin.Context, userID uint, username string, success bool, message string) {
	log := &model.LoginLog{
		UserID:    userID,
		Username:  username,
		IP:        c.ClientIP(),
		Success:   success,
		Message:   message,
		UserAgent: c.Request.UserAgent(),
	}
	if err := db.Create(log).Error; err != nil {
		logger.Error("写入登录日志失败", zap.String("username", username), zap.Error(err))
	}
}
