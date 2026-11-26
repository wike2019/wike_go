package meeting

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"math/big"
	"sort"
	"sync"
	"time"

	"github.com/gorilla/websocket"
)

const (
	// MaxPeers 为单个会议房间的人数上限，WebRTC 采用全连接（mesh），人数越多每人上行带宽越大
	MaxPeers        = 10
	maxRoomsPerUser = 5
	maxRooms        = 200
	ticketTTL       = 30 * time.Second
	// emptyRoomTTL 内无人的房间会被回收，期间可以重新进入
	emptyRoomTTL  = 10 * time.Minute
	janitorPeriod = 30 * time.Second
)

var (
	ErrRoomNotFound = errors.New("会议不存在或已结束")
	ErrRoomFull     = errors.New("会议人数已满，最多支持10人")
	ErrTooManyRooms = errors.New("进行中的会议过多，请先结束不再使用的会议")
	ErrTicket       = errors.New("入会凭证无效或已过期，请重新加入")
)

type User struct {
	ID   uint
	Name string
}

type RoomInfo struct {
	ID        string    `json:"id"`
	Name      string    `json:"name"`
	HostID    uint      `json:"hostId"`
	HostName  string    `json:"hostName"`
	CreatedAt time.Time `json:"createdAt"`
	Count     int       `json:"count"`
	Capacity  int       `json:"capacity"`
}

// MediaState 为参会者的音视频状态，StreamID/ScreenStreamID 用于接收端区分摄像头流和屏幕共享流
type MediaState struct {
	Audio          bool   `json:"audio"`
	Video          bool   `json:"video"`
	Screen         bool   `json:"screen"`
	StreamID       string `json:"streamId"`
	ScreenStreamID string `json:"screenStreamId"`
}

type PeerInfo struct {
	ID       string     `json:"id"`
	UserID   uint       `json:"userId"`
	Name     string     `json:"name"`
	IsHost   bool       `json:"isHost"`
	JoinedAt time.Time  `json:"joinedAt"`
	State    MediaState `json:"state"`
}

// Ticket 为一次性入会凭证，浏览器的 WebSocket 无法携带 Authorization 头，先用登录态换取凭证再建立连接
type Ticket struct {
	RoomID  string
	User    User
	expires time.Time
}

type room struct {
	info       RoomInfo
	peers      map[string]*Peer
	emptySince time.Time
}

// Hub 在内存中维护会议房间并转发 WebRTC 信令，服务多实例部署时需保证同一房间的连接落在同一实例
type Hub struct {
	mu        sync.Mutex
	rooms     map[string]*room
	tickets   map[string]Ticket
	now       func() time.Time
	stop      chan struct{}
	closeOnce sync.Once
}

func NewHub() *Hub {
	h := &Hub{
		rooms:   make(map[string]*room),
		tickets: make(map[string]Ticket),
		now:     time.Now,
		stop:    make(chan struct{}),
	}
	go h.janitor()
	return h
}

// Close 断开全部参会者并停止后台回收
func (h *Hub) Close() {
	h.closeOnce.Do(func() {
		close(h.stop)
		h.mu.Lock()
		defer h.mu.Unlock()
		msg := encode(outMessage{Type: "ended", Data: map[string]string{"msg": "服务已关闭"}})
		for id, r := range h.rooms {
			for _, p := range r.peers {
				p.kick(msg)
			}
			delete(h.rooms, id)
		}
	})
}

func (h *Hub) CreateRoom(host User, name string) (RoomInfo, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if len(h.rooms) >= maxRooms {
		return RoomInfo{}, ErrTooManyRooms
	}
	owned := 0
	for _, r := range h.rooms {
		if r.info.HostID == host.ID {
			owned++
		}
	}
	if owned >= maxRoomsPerUser {
		return RoomInfo{}, ErrTooManyRooms
	}
	id := newRoomID()
	for h.rooms[id] != nil {
		id = newRoomID()
	}
	now := h.now()
	r := &room{
		info:       RoomInfo{ID: id, Name: name, HostID: host.ID, HostName: host.Name, CreatedAt: now, Capacity: MaxPeers},
		peers:      make(map[string]*Peer),
		emptySince: now,
	}
	h.rooms[id] = r
	return r.snapshot(), nil
}

// Rooms 返回进行中的会议，最新创建的在前
func (h *Hub) Rooms() []RoomInfo {
	h.mu.Lock()
	defer h.mu.Unlock()
	list := make([]RoomInfo, 0, len(h.rooms))
	for _, r := range h.rooms {
		list = append(list, r.snapshot())
	}
	sort.Slice(list, func(i, j int) bool { return list[i].CreatedAt.After(list[j].CreatedAt) })
	return list
}

// Stats 返回进行中的会议数和参会总人数
func (h *Hub) Stats() (rooms, peers int) {
	h.mu.Lock()
	defer h.mu.Unlock()
	for _, r := range h.rooms {
		peers += len(r.peers)
	}
	return len(h.rooms), peers
}

func (h *Hub) Room(id string) (RoomInfo, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	r := h.rooms[id]
	if r == nil {
		return RoomInfo{}, ErrRoomNotFound
	}
	return r.snapshot(), nil
}

// EndRoom 由主持人结束会议，所有参会者会被断开
func (h *Hub) EndRoom(id string, userID uint) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	r := h.rooms[id]
	if r == nil {
		return ErrRoomNotFound
	}
	if r.info.HostID != userID {
		return errors.New("只有主持人可以结束会议")
	}
	h.endLocked(r)
	return nil
}

func (h *Hub) IssueTicket(roomID string, user User) (string, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	r := h.rooms[roomID]
	if r == nil {
		return "", ErrRoomNotFound
	}
	if len(r.peers) >= MaxPeers && r.peerOf(user.ID) == nil {
		return "", ErrRoomFull
	}
	buf := make([]byte, 24)
	_, _ = rand.Read(buf)
	token := hex.EncodeToString(buf)
	h.tickets[token] = Ticket{RoomID: roomID, User: user, expires: h.now().Add(ticketTTL)}
	return token, nil
}

// Redeem 校验并作废入会凭证
func (h *Hub) Redeem(token string) (Ticket, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	t, ok := h.tickets[token]
	if !ok {
		return Ticket{}, ErrTicket
	}
	delete(h.tickets, token)
	if h.now().After(t.expires) {
		return Ticket{}, ErrTicket
	}
	return t, nil
}

// Join 让持有凭证的连接进入房间并阻塞到连接断开。同一账号重复进入时，旧连接会被踢出
func (h *Hub) Join(t Ticket, conn *websocket.Conn) {
	p := newPeer(h, conn, t)
	go p.writePump()

	h.mu.Lock()
	r := h.rooms[t.RoomID]
	if r == nil {
		h.mu.Unlock()
		p.kick(rejectMessage(ErrRoomNotFound))
		return
	}
	old := r.peerOf(t.User.ID)
	if old == nil && len(r.peers) >= MaxPeers {
		h.mu.Unlock()
		p.kick(rejectMessage(ErrRoomFull))
		return
	}
	if old != nil {
		h.removeLocked(r, old)
		old.kick(encode(outMessage{Type: "kicked", Data: map[string]string{"msg": "您已在其他页面加入该会议"}}))
	}
	others := make([]PeerInfo, 0, len(r.peers))
	for _, other := range r.peers {
		others = append(others, other.info(r))
	}
	sort.Slice(others, func(i, j int) bool { return others[i].JoinedAt.Before(others[j].JoinedAt) })
	r.peers[p.id] = p
	p.enqueue(encode(outMessage{Type: "welcome", Data: map[string]any{
		"self":  p.info(r),
		"room":  r.snapshot(),
		"peers": others,
	}}))
	h.broadcastLocked(r, encode(outMessage{Type: "join", Data: p.info(r)}), p)
	h.mu.Unlock()

	p.readPump()
}

func (h *Hub) leave(p *Peer) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if r := h.rooms[p.roomID]; r != nil {
		h.removeLocked(r, p)
	}
}

// removeLocked 在 p 仍属于房间时将其移除并通知其他人
func (h *Hub) removeLocked(r *room, p *Peer) {
	if r.peers[p.id] != p {
		return
	}
	delete(r.peers, p.id)
	h.broadcastLocked(r, encode(outMessage{Type: "leave", From: p.id}), nil)
	if len(r.peers) == 0 {
		r.emptySince = h.now()
	}
}

func (h *Hub) endLocked(r *room) {
	msg := encode(outMessage{Type: "ended", Data: map[string]string{"msg": "主持人已结束会议"}})
	for _, p := range r.peers {
		p.kick(msg)
	}
	delete(h.rooms, r.info.ID)
}

func (h *Hub) broadcastLocked(r *room, msg []byte, except *Peer) {
	for _, p := range r.peers {
		if p != except {
			p.enqueue(msg)
		}
	}
}

// memberRoom 返回 p 当前所在的房间，p 已离开时返回 nil
func (h *Hub) memberRoom(p *Peer) *room {
	r := h.rooms[p.roomID]
	if r == nil || r.peers[p.id] != p {
		return nil
	}
	return r
}

func (h *Hub) relay(p *Peer, to string, data json.RawMessage) {
	h.mu.Lock()
	defer h.mu.Unlock()
	r := h.memberRoom(p)
	if r == nil {
		return
	}
	if target := r.peers[to]; target != nil && target != p {
		target.enqueue(encode(outMessage{Type: "signal", From: p.id, Data: data}))
	}
}

// updateState 同一时间只允许一人共享屏幕，冲突时拒绝本次共享并通知发起人
func (h *Hub) updateState(p *Peer, s MediaState) {
	h.mu.Lock()
	defer h.mu.Unlock()
	r := h.memberRoom(p)
	if r == nil {
		return
	}
	if s.Screen && !p.state.Screen {
		for _, other := range r.peers {
			if other != p && other.state.Screen {
				s.Screen = false
				p.enqueue(encode(outMessage{Type: "screen-denied", Data: map[string]string{"msg": other.user.Name + " 正在共享屏幕"}}))
				break
			}
		}
	}
	p.state = s
	h.broadcastLocked(r, encode(outMessage{Type: "state", From: p.id, Data: s}), nil)
}

func (h *Hub) chat(p *Peer, text string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	r := h.memberRoom(p)
	if r == nil {
		return
	}
	h.broadcastLocked(r, encode(outMessage{Type: "chat", From: p.id, Data: map[string]any{
		"name": p.user.Name,
		"text": text,
		"time": h.now(),
	}}), nil)
}

func (h *Hub) end(p *Peer) {
	h.mu.Lock()
	defer h.mu.Unlock()
	r := h.memberRoom(p)
	if r == nil {
		return
	}
	if r.info.HostID != p.user.ID {
		p.enqueue(errorMessage("只有主持人可以结束会议"))
		return
	}
	h.endLocked(r)
}

func (h *Hub) janitor() {
	ticker := time.NewTicker(janitorPeriod)
	defer ticker.Stop()
	for {
		select {
		case <-h.stop:
			return
		case <-ticker.C:
			h.sweep()
		}
	}
}

func (h *Hub) sweep() {
	h.mu.Lock()
	defer h.mu.Unlock()
	now := h.now()
	for id, r := range h.rooms {
		if len(r.peers) == 0 && now.Sub(r.emptySince) > emptyRoomTTL {
			delete(h.rooms, id)
		}
	}
	for token, t := range h.tickets {
		if now.After(t.expires) {
			delete(h.tickets, token)
		}
	}
}

func (r *room) snapshot() RoomInfo {
	info := r.info
	info.Count = len(r.peers)
	return info
}

func (r *room) peerOf(userID uint) *Peer {
	for _, p := range r.peers {
		if p.user.ID == userID {
			return p
		}
	}
	return nil
}

// newRoomID 生成9位数字会议号
func newRoomID() string {
	n, err := rand.Int(rand.Reader, big.NewInt(900_000_000))
	if err != nil {
		panic(err)
	}
	return n.Add(n, big.NewInt(100_000_000)).String()
}
