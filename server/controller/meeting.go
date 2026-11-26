package controller

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"unicode/utf8"

	"github.com/gin-gonic/gin"
	"github.com/gorilla/websocket"
	"github.com/spf13/viper"
	"github.com/wike2019/wike_core/func/ctl"
	"github.com/wike2019/wike_core/kernel"
	"go.uber.org/zap"
	"gorm.io/gorm"

	"github.com/wike2019/server/meeting"
	"github.com/wike2019/server/model"
	"github.com/wike2019/server/monitor"
)

const (
	meetingWSPath      = "/api/v1/meeting/ws"
	maxMeetingNameLen  = 32
	defaultStunServer1 = "stun:stun.l.google.com:19302"
	defaultStunServer2 = "stun:stun.miwifi.com:3478"
)

// ICEServer 与浏览器 RTCIceServer 结构一致，TURN 服务需同时配置 username 和 credential
type ICEServer struct {
	URLs       []string `json:"urls" mapstructure:"urls"`
	Username   string   `json:"username,omitempty" mapstructure:"username"`
	Credential string   `json:"credential,omitempty" mapstructure:"credential"`
}

type MeetingController struct {
	ctl.Controller
	db         *gorm.DB
	hub        *meeting.Hub
	iceServers []ICEServer
	upgrader   websocket.Upgrader
	logger     *zap.Logger
}

func NewMeetingController(coreDb *kernel.CoreDb, g *kernel.GCore, cfg *viper.Viper, logger *zap.Logger, mon *monitor.Monitor) *MeetingController {
	var ice []ICEServer
	if err := cfg.UnmarshalKey("meeting.ice_servers", &ice); err != nil {
		panic("invalid meeting.ice_servers: " + err.Error())
	}
	if len(ice) == 0 {
		ice = []ICEServer{{URLs: []string{defaultStunServer1, defaultStunServer2}}}
	}
	hub := meeting.NewHub()
	g.StopRun = append(g.StopRun, func() error {
		hub.Close()
		return nil
	})
	if mon != nil {
		mon.SetGauge("meeting_rooms", func(context.Context) (float64, error) {
			rooms, _ := hub.Stats()
			return float64(rooms), nil
		})
		mon.SetGauge("meeting_peers", func(context.Context) (float64, error) {
			_, peers := hub.Stats()
			return float64(peers), nil
		})
	}
	return &MeetingController{
		db:         coreDb.DB,
		hub:        hub,
		iceServers: ice,
		logger:     logger,
		upgrader: websocket.Upgrader{
			ReadBufferSize:  4096,
			WriteBufferSize: 4096,
			// 连接凭一次性入会凭证鉴权而非 Cookie，跨站页面拿不到凭证，因此无需限制 Origin；
			// 开发环境经 Vite 代理时 Origin 与 Host 本就不一致
			CheckOrigin: func(*http.Request) bool { return true },
		},
	}
}

func (m *MeetingController) Path() string {
	return "/api/v1/meeting"
}

func (m *MeetingController) GroupName() string {
	return "视频会议"
}

func (m *MeetingController) Build(r *kernel.Router, _ *kernel.GCore) {
	r.GET("/rooms", "查询进行中的会议", m.list)
	r.POST("/rooms", "创建会议", m.create)
	r.GET("/rooms/:id", "获取会议信息", m.detail)
	r.DELETE("/rooms/:id", "结束会议（仅主持人）", m.end)
	r.POST("/rooms/:id/ticket", "获取入会凭证", m.ticket)
	r.GET("/ws", "会议信令连接（凭入会凭证连接，无需单独授权）", m.ws)
}

func (m *MeetingController) list(c *gin.Context) {
	r := m.SetContext(c)
	r.OK(m.hub.Rooms())
}

func (m *MeetingController) create(c *gin.Context) {
	r := m.SetContext(c)
	var body struct {
		Name string `json:"name"`
	}
	if len(r.Data) > 0 {
		if err := json.Unmarshal(r.Data, &body); err != nil {
			r.Failed(ctl.ParamError, "请求体格式错误")
			return
		}
	}
	user := m.currentUser(c)
	name := strings.TrimSpace(body.Name)
	if name == "" {
		name = user.Name + "的会议"
	}
	if utf8.RuneCountInString(name) > maxMeetingNameLen {
		r.Failed(ctl.ParamError, "会议名称不能超过32个字符")
		return
	}
	info, err := m.hub.CreateRoom(user, name)
	if err != nil {
		r.Failed(ctl.ParamError, err.Error())
		return
	}
	r.OK(info)
}

func (m *MeetingController) detail(c *gin.Context) {
	r := m.SetContext(c)
	info, err := m.hub.Room(c.Param("id"))
	if err != nil {
		r.Failed(ctl.NotFound, err.Error())
		return
	}
	r.OK(info)
}

func (m *MeetingController) end(c *gin.Context) {
	r := m.SetContext(c)
	err := m.hub.EndRoom(c.Param("id"), c.GetUint(userIDKey))
	if errors.Is(err, meeting.ErrRoomNotFound) {
		r.Failed(ctl.NotFound, err.Error())
		return
	}
	if err != nil {
		r.Failed(ctl.ParamError, err.Error())
		return
	}
	r.OKWithMsg("会议已结束")
}

func (m *MeetingController) ticket(c *gin.Context) {
	r := m.SetContext(c)
	token, err := m.hub.IssueTicket(c.Param("id"), m.currentUser(c))
	if errors.Is(err, meeting.ErrRoomNotFound) {
		r.Failed(ctl.NotFound, err.Error())
		return
	}
	if err != nil {
		r.Failed(ctl.ParamError, err.Error())
		return
	}
	r.OK(gin.H{"ticket": token, "iceServers": m.iceServers})
}

// ws 由鉴权中间件放行，凭证在升级前校验，失败时仍以普通 HTTP 响应返回
func (m *MeetingController) ws(c *gin.Context) {
	t, err := m.hub.Redeem(c.Query("ticket"))
	if err != nil {
		unauthorized(c, err.Error())
		return
	}
	conn, err := m.upgrader.Upgrade(c.Writer, c.Request, nil)
	if err != nil {
		m.logger.Warn("会议信令连接升级失败", zap.Error(err))
		return
	}
	m.hub.Join(t, conn)
}

func (m *MeetingController) currentUser(c *gin.Context) meeting.User {
	var user model.User
	ctl.Error(m.db.Select("id", "username", "nickname").First(&user, c.GetUint(userIDKey)).Error, 500)
	name := user.Nickname
	if name == "" {
		name = user.Username
	}
	return meeting.User{ID: user.ID, Name: name}
}
