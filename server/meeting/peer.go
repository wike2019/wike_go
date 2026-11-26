package meeting

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/gorilla/websocket"
	"golang.org/x/time/rate"
)

const (
	writeWait  = 10 * time.Second
	pongWait   = 60 * time.Second
	pingPeriod = 25 * time.Second
	// maxMessageSize 需容纳多路音视频的 SDP
	maxMessageSize = 64 << 10
	sendBuffer     = 256
	maxChatLen     = 500
	maxStreamIDLen = 64
)

type inMessage struct {
	Type string          `json:"type"`
	To   string          `json:"to,omitempty"`
	Data json.RawMessage `json:"data,omitempty"`
}

type outMessage struct {
	Type string `json:"type"`
	From string `json:"from,omitempty"`
	Data any    `json:"data,omitempty"`
}

// Peer 为一条参会连接，发送经缓冲队列由 writePump 串行写出，队列写满视为客户端过慢并断开
type Peer struct {
	id       string
	hub      *Hub
	conn     *websocket.Conn
	roomID   string
	user     User
	joinedAt time.Time
	state    MediaState // 由 hub.mu 保护

	send      chan []byte
	closing   chan struct{}
	closeOnce sync.Once

	// signalLimit 限制全部消息，突发量需覆盖新成员入会时与其余9人同时协商产生的 offer/answer/ICE candidate
	signalLimit *rate.Limiter
	chatLimit   *rate.Limiter
}

func newPeer(h *Hub, conn *websocket.Conn, t Ticket) *Peer {
	buf := make([]byte, 8)
	_, _ = rand.Read(buf)
	return &Peer{
		id:          hex.EncodeToString(buf),
		hub:         h,
		conn:        conn,
		roomID:      t.RoomID,
		user:        t.User,
		joinedAt:    h.now(),
		send:        make(chan []byte, sendBuffer),
		closing:     make(chan struct{}),
		signalLimit: rate.NewLimiter(100, 400),
		chatLimit:   rate.NewLimiter(2, 5),
	}
}

func (p *Peer) info(r *room) PeerInfo {
	return PeerInfo{
		ID:       p.id,
		UserID:   p.user.ID,
		Name:     p.user.Name,
		IsHost:   p.user.ID == r.info.HostID,
		JoinedAt: p.joinedAt,
		State:    p.state,
	}
}

func (p *Peer) enqueue(msg []byte) {
	select {
	case <-p.closing:
	case p.send <- msg:
	default:
		p.close()
	}
}

// kick 发送最后一条消息后断开连接
func (p *Peer) kick(msg []byte) {
	p.enqueue(msg)
	p.close()
}

func (p *Peer) close() {
	p.closeOnce.Do(func() { close(p.closing) })
}

func (p *Peer) readPump() {
	defer func() {
		p.hub.leave(p)
		p.close()
	}()
	p.conn.SetReadLimit(maxMessageSize)
	_ = p.conn.SetReadDeadline(time.Now().Add(pongWait))
	p.conn.SetPongHandler(func(string) error {
		return p.conn.SetReadDeadline(time.Now().Add(pongWait))
	})
	for {
		_, raw, err := p.conn.ReadMessage()
		if err != nil {
			return
		}
		if !p.signalLimit.Allow() {
			p.kick(errorMessage("消息发送过于频繁"))
			return
		}
		var msg inMessage
		if json.Unmarshal(raw, &msg) != nil {
			continue
		}
		p.handle(msg)
	}
}

func (p *Peer) handle(msg inMessage) {
	switch msg.Type {
	case "signal":
		if msg.To != "" && len(msg.Data) > 0 {
			p.hub.relay(p, msg.To, msg.Data)
		}
	case "state":
		var s MediaState
		if json.Unmarshal(msg.Data, &s) != nil || len(s.StreamID) > maxStreamIDLen || len(s.ScreenStreamID) > maxStreamIDLen {
			return
		}
		p.hub.updateState(p, s)
	case "chat":
		var body struct {
			Text string `json:"text"`
		}
		if json.Unmarshal(msg.Data, &body) != nil {
			return
		}
		text := strings.TrimSpace(strings.ToValidUTF8(body.Text, ""))
		if text == "" || utf8.RuneCountInString(text) > maxChatLen {
			return
		}
		if !p.chatLimit.Allow() {
			p.enqueue(errorMessage("发送太频繁，请稍后再试"))
			return
		}
		p.hub.chat(p, text)
	case "end":
		p.hub.end(p)
	}
}

func (p *Peer) writePump() {
	ticker := time.NewTicker(pingPeriod)
	defer func() {
		ticker.Stop()
		_ = p.conn.Close()
	}()
	for {
		select {
		case msg := <-p.send:
			if !p.write(websocket.TextMessage, msg) {
				p.close()
				return
			}
		case <-ticker.C:
			if !p.write(websocket.PingMessage, nil) {
				p.close()
				return
			}
		case <-p.closing:
			for {
				select {
				case msg := <-p.send:
					if !p.write(websocket.TextMessage, msg) {
						return
					}
				default:
					p.write(websocket.CloseMessage, websocket.FormatCloseMessage(websocket.CloseNormalClosure, ""))
					return
				}
			}
		}
	}
}

func (p *Peer) write(messageType int, data []byte) bool {
	_ = p.conn.SetWriteDeadline(time.Now().Add(writeWait))
	return p.conn.WriteMessage(messageType, data) == nil
}

func encode(msg outMessage) []byte {
	b, err := json.Marshal(msg)
	if err != nil {
		panic(err)
	}
	return b
}

func errorMessage(msg string) []byte {
	return encode(outMessage{Type: "error", Data: map[string]string{"msg": msg}})
}

// rejectMessage 表示本次入会被拒绝，客户端收到后不应自动重连
func rejectMessage(err error) []byte {
	return encode(outMessage{Type: "rejected", Data: map[string]string{"msg": err.Error()}})
}
