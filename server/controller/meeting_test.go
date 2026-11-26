package controller

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/websocket"
	"github.com/spf13/viper"
	"github.com/wike2019/wike_core/kernel"
	"go.uber.org/zap"
)

func TestMeetingTicketAndSignaling(t *testing.T) {
	r, db := newAuthRouter(t)
	g := kernel.God()
	kernel.BuildController(r, NewMeetingController(&kernel.CoreDb{DB: db}, g, viper.New(), zap.NewNop(), nil), g)
	t.Cleanup(func() {
		for _, stop := range g.StopRun {
			_ = stop()
		}
	})
	srv := httptest.NewServer(r)
	t.Cleanup(srv.Close)
	admin := login(t, r, "admin", testAdminPassword)

	if status, _ := authCall(t, r, http.MethodPost, "/api/v1/meeting/rooms", "", `{}`); status != http.StatusUnauthorized {
		t.Fatalf("anonymous create status = %d, want 401", status)
	}

	status, room := authCall(t, r, http.MethodPost, "/api/v1/meeting/rooms", admin, `{"name":"周会"}`)
	roomID, _ := room["id"].(string)
	if status != http.StatusOK || len(roomID) != 9 || room["name"] != "周会" || room["capacity"] != float64(10) {
		t.Fatalf("create status = %d, room = %v", status, room)
	}
	expectAuthCode(t, r, http.MethodPost, "/api/v1/meeting/rooms", admin, `{"name":"`+strings.Repeat("长", 33)+`"}`, 400, "32")
	expectAuthCode(t, r, http.MethodPost, "/api/v1/meeting/rooms/000000000/ticket", admin, "", 404, "")

	_, ticketResp := authCall(t, r, http.MethodPost, "/api/v1/meeting/rooms/"+roomID+"/ticket", admin, "")
	ticket, _ := ticketResp["ticket"].(string)
	ice, _ := ticketResp["iceServers"].([]any)
	if ticket == "" || len(ice) == 0 {
		t.Fatalf("ticket resp = %v", ticketResp)
	}

	wsURL := "ws" + strings.TrimPrefix(srv.URL, "http") + meetingWSPath + "?ticket="
	if _, resp, err := websocket.DefaultDialer.Dial(wsURL+"bad", nil); err == nil || resp == nil || resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("bad ticket should be rejected with 401, err = %v", err)
	}
	conn, _, err := websocket.DefaultDialer.Dial(wsURL+ticket, nil)
	if err != nil {
		t.Fatalf("dial: %v", err)
	}
	defer conn.Close()
	_ = conn.SetReadDeadline(time.Now().Add(2 * time.Second))
	var welcome struct {
		Type string `json:"type"`
		Data struct {
			Self struct {
				Name   string `json:"name"`
				IsHost bool   `json:"isHost"`
			} `json:"self"`
		} `json:"data"`
	}
	if err := conn.ReadJSON(&welcome); err != nil || welcome.Type != "welcome" || !welcome.Data.Self.IsHost || welcome.Data.Self.Name != "超级管理员" {
		t.Fatalf("welcome = %+v, err = %v", welcome, err)
	}
	if _, _, err := websocket.DefaultDialer.Dial(wsURL+ticket, nil); err == nil {
		t.Fatal("ticket must be single-use")
	}

	expectAuthCode(t, r, http.MethodDelete, "/api/v1/meeting/rooms/"+roomID, admin, "", 200, "")
	var ended struct {
		Type string `json:"type"`
	}
	if err := conn.ReadJSON(&ended); err != nil || ended.Type != "ended" {
		t.Fatalf("ended = %+v, err = %v", ended, err)
	}
	expectAuthCode(t, r, http.MethodGet, "/api/v1/meeting/rooms/"+roomID, admin, "", 404, "")
}
