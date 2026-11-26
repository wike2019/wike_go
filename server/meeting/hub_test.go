package meeting

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/websocket"
)

type received struct {
	Type string          `json:"type"`
	From string          `json:"from"`
	Data json.RawMessage `json:"data"`
}

type client struct {
	t    *testing.T
	conn *websocket.Conn
}

func newTestServer(t *testing.T) (*Hub, *httptest.Server) {
	t.Helper()
	h := NewHub()
	upgrader := websocket.Upgrader{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ticket, err := h.Redeem(r.URL.Query().Get("ticket"))
		if err != nil {
			http.Error(w, err.Error(), http.StatusUnauthorized)
			return
		}
		conn, err := upgrader.Upgrade(w, r, nil)
		if err != nil {
			return
		}
		h.Join(ticket, conn)
	}))
	t.Cleanup(func() {
		h.Close()
		srv.Close()
	})
	return h, srv
}

func dial(t *testing.T, h *Hub, srv *httptest.Server, roomID string, user User) *client {
	t.Helper()
	ticket, err := h.IssueTicket(roomID, user)
	if err != nil {
		t.Fatalf("issue ticket: %v", err)
	}
	url := "ws" + strings.TrimPrefix(srv.URL, "http") + "?ticket=" + ticket
	conn, _, err := websocket.DefaultDialer.Dial(url, nil)
	if err != nil {
		t.Fatalf("dial: %v", err)
	}
	t.Cleanup(func() { conn.Close() })
	return &client{t: t, conn: conn}
}

func (c *client) send(msgType, to string, data any) {
	c.t.Helper()
	raw, _ := json.Marshal(data)
	if err := c.conn.WriteJSON(inMessage{Type: msgType, To: to, Data: raw}); err != nil {
		c.t.Fatalf("send %s: %v", msgType, err)
	}
}

// expect 读取消息直到出现指定类型，其间的其他消息被忽略
func (c *client) expect(msgType string) received {
	c.t.Helper()
	_ = c.conn.SetReadDeadline(time.Now().Add(2 * time.Second))
	for {
		var msg received
		if err := c.conn.ReadJSON(&msg); err != nil {
			c.t.Fatalf("waiting for %q: %v", msgType, err)
		}
		if msg.Type == msgType {
			return msg
		}
	}
}

func (c *client) welcome() (self PeerInfo, peers []PeerInfo) {
	c.t.Helper()
	var data struct {
		Self  PeerInfo   `json:"self"`
		Peers []PeerInfo `json:"peers"`
	}
	if err := json.Unmarshal(c.expect("welcome").Data, &data); err != nil {
		c.t.Fatal(err)
	}
	return data.Self, data.Peers
}

func TestJoinRelayAndLeave(t *testing.T) {
	h, srv := newTestServer(t)
	room, err := h.CreateRoom(User{ID: 1, Name: "alice"}, "周会")
	if err != nil {
		t.Fatal(err)
	}

	alice := dial(t, h, srv, room.ID, User{ID: 1, Name: "alice"})
	aliceSelf, peers := alice.welcome()
	if !aliceSelf.IsHost || len(peers) != 0 {
		t.Fatalf("host welcome = %+v, peers %v", aliceSelf, peers)
	}

	bob := dial(t, h, srv, room.ID, User{ID: 2, Name: "bob"})
	bobSelf, peers := bob.welcome()
	if len(peers) != 1 || peers[0].ID != aliceSelf.ID || bobSelf.IsHost {
		t.Fatalf("bob welcome peers = %+v", peers)
	}
	if joined := alice.expect("join"); !strings.Contains(string(joined.Data), bobSelf.ID) {
		t.Fatalf("join = %s", joined.Data)
	}

	bob.send("signal", aliceSelf.ID, map[string]string{"sdp": "offer"})
	sig := alice.expect("signal")
	if sig.From != bobSelf.ID || string(sig.Data) != `{"sdp":"offer"}` {
		t.Fatalf("signal = %+v", sig)
	}

	bob.send("state", "", MediaState{Audio: true, StreamID: "s1"})
	if st := alice.expect("state"); st.From != bobSelf.ID || !strings.Contains(string(st.Data), `"audio":true`) {
		t.Fatalf("state = %+v", st)
	}

	bob.send("chat", "", map[string]string{"text": "  hello  "})
	for _, c := range []*client{alice, bob} {
		var chat struct {
			Name string `json:"name"`
			Text string `json:"text"`
		}
		_ = json.Unmarshal(c.expect("chat").Data, &chat)
		if chat.Name != "bob" || chat.Text != "hello" {
			t.Fatalf("chat = %+v", chat)
		}
	}

	bob.conn.Close()
	if left := alice.expect("leave"); left.From != bobSelf.ID {
		t.Fatalf("leave = %+v", left)
	}
	waitCount(t, h, room.ID, 1)
}

func TestRoomCapacity(t *testing.T) {
	h, srv := newTestServer(t)
	room, _ := h.CreateRoom(User{ID: 1, Name: "host"}, "满员")
	for i := 1; i <= MaxPeers; i++ {
		dial(t, h, srv, room.ID, User{ID: uint(i), Name: "u"}).welcome()
	}
	if _, err := h.IssueTicket(room.ID, User{ID: 99}); !errors.Is(err, ErrRoomFull) {
		t.Fatalf("11th ticket err = %v", err)
	}
	// 已在会中的账号重新进入会替换旧连接，不受人数限制
	if _, err := h.IssueTicket(room.ID, User{ID: 3}); err != nil {
		t.Fatalf("rejoin ticket err = %v", err)
	}
}

func TestRejoinKicksPreviousConnection(t *testing.T) {
	h, srv := newTestServer(t)
	room, _ := h.CreateRoom(User{ID: 1, Name: "host"}, "重连")
	first := dial(t, h, srv, room.ID, User{ID: 1, Name: "host"})
	first.welcome()
	second := dial(t, h, srv, room.ID, User{ID: 1, Name: "host"})
	second.welcome()
	first.expect("kicked")
	waitCount(t, h, room.ID, 1)
}

func TestSingleScreenShare(t *testing.T) {
	h, srv := newTestServer(t)
	room, _ := h.CreateRoom(User{ID: 1, Name: "alice"}, "共享")
	alice := dial(t, h, srv, room.ID, User{ID: 1, Name: "alice"})
	alice.welcome()
	bob := dial(t, h, srv, room.ID, User{ID: 2, Name: "bob"})
	bobSelf, _ := bob.welcome()

	alice.send("state", "", MediaState{Screen: true})
	bob.expect("state")
	bob.send("state", "", MediaState{Screen: true})
	if denied := bob.expect("screen-denied"); !strings.Contains(string(denied.Data), "alice") {
		t.Fatalf("denied = %s", denied.Data)
	}
	st := alice.expect("state")
	for st.From != bobSelf.ID {
		st = alice.expect("state")
	}
	if !strings.Contains(string(st.Data), `"screen":false`) {
		t.Fatalf("bob state should be forced off: %s", st.Data)
	}
}

func TestHostEndsMeeting(t *testing.T) {
	h, srv := newTestServer(t)
	room, _ := h.CreateRoom(User{ID: 1, Name: "alice"}, "结束")
	alice := dial(t, h, srv, room.ID, User{ID: 1, Name: "alice"})
	alice.welcome()
	bob := dial(t, h, srv, room.ID, User{ID: 2, Name: "bob"})
	bob.welcome()

	bob.send("end", "", nil)
	bob.expect("error")

	alice.send("end", "", nil)
	bob.expect("ended")
	if _, err := h.Room(room.ID); !errors.Is(err, ErrRoomNotFound) {
		t.Fatalf("room should be removed, err = %v", err)
	}
}

func TestTicketSingleUseAndExpiry(t *testing.T) {
	h := NewHub()
	defer h.Close()
	now := time.Now()
	h.now = func() time.Time { return now }
	room, _ := h.CreateRoom(User{ID: 1}, "凭证")

	ticket, _ := h.IssueTicket(room.ID, User{ID: 1})
	if _, err := h.Redeem(ticket); err != nil {
		t.Fatal(err)
	}
	if _, err := h.Redeem(ticket); !errors.Is(err, ErrTicket) {
		t.Fatalf("reuse err = %v", err)
	}

	ticket, _ = h.IssueTicket(room.ID, User{ID: 1})
	now = now.Add(ticketTTL + time.Second)
	if _, err := h.Redeem(ticket); !errors.Is(err, ErrTicket) {
		t.Fatalf("expired err = %v", err)
	}
}

func TestSweepRemovesIdleRooms(t *testing.T) {
	h := NewHub()
	defer h.Close()
	now := time.Now()
	h.now = func() time.Time { return now }
	room, _ := h.CreateRoom(User{ID: 1}, "空闲")
	for i := 0; i < maxRoomsPerUser-1; i++ {
		if _, err := h.CreateRoom(User{ID: 1}, "x"); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := h.CreateRoom(User{ID: 1}, "x"); !errors.Is(err, ErrTooManyRooms) {
		t.Fatalf("per-user limit err = %v", err)
	}

	now = now.Add(emptyRoomTTL + time.Second)
	h.sweep()
	if _, err := h.Room(room.ID); !errors.Is(err, ErrRoomNotFound) {
		t.Fatalf("idle room should be swept, err = %v", err)
	}
}

func waitCount(t *testing.T, h *Hub, roomID string, want int) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for {
		info, err := h.Room(roomID)
		if err == nil && info.Count == want {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("room count = %d, want %d (err %v)", info.Count, want, err)
		}
		time.Sleep(10 * time.Millisecond)
	}
}
