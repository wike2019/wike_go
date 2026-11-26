package auth

import (
	"context"
	"testing"
	"time"
)

func issueAndTouch(t *testing.T, s *Session, userID uint, ip string) string {
	t.Helper()
	token, err := s.Issue(context.Background(), userID, 0)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Touch(context.Background(), token, ip, "test-agent"); err != nil {
		t.Fatal(err)
	}
	return token
}

func onlineIDs(t *testing.T, s *Session) []string {
	t.Helper()
	sessions, err := s.OnlineSessions(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	ids := make([]string, len(sessions))
	for i, sess := range sessions {
		ids[i] = sess.SessionID
	}
	return ids
}

func TestOnlineSessionsTrackCurrentSessions(t *testing.T) {
	s := testSession(t)
	ctx := context.Background()

	if ids := onlineIDs(t, s); len(ids) != 0 {
		t.Fatalf("online = %v, want empty", ids)
	}
	first := issueAndTouch(t, s, 1, "203.0.113.1")
	time.Sleep(2 * time.Millisecond)
	second := issueAndTouch(t, s, 2, "203.0.113.2")

	sessions, err := s.OnlineSessions(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(sessions) != 2 || sessions[0].SessionID != s.SessionID(second) || sessions[1].SessionID != s.SessionID(first) {
		t.Fatalf("sessions = %+v, want second then first", sessions)
	}
	got := sessions[1]
	if got.UserID != 1 || got.IP != "203.0.113.1" || got.UserAgent != "test-agent" ||
		got.LoginAt.IsZero() || got.LastAccessAt.Before(got.LoginAt) {
		t.Fatalf("session = %+v", got)
	}

	// 后续访问只刷新最后访问时间，不覆盖首次登录的 IP
	time.Sleep(2 * time.Millisecond)
	if err := s.Touch(ctx, first, "198.51.100.9", "other"); err != nil {
		t.Fatal(err)
	}
	sessions, _ = s.OnlineSessions(ctx)
	if sessions[0].SessionID != s.SessionID(first) || sessions[0].IP != "203.0.113.1" {
		t.Fatalf("after touch sessions = %+v", sessions)
	}

	// 重新登录顶替旧会话、退出登录后，旧会话不再在线，且之后的访问不会重新登记
	relogin := issueAndTouch(t, s, 1, "203.0.113.3")
	if err := s.Touch(ctx, first, "203.0.113.1", ""); err != nil {
		t.Fatal(err)
	}
	if err := s.Revoke(ctx, 2); err != nil {
		t.Fatal(err)
	}
	if ids := onlineIDs(t, s); len(ids) != 1 || ids[0] != s.SessionID(relogin) {
		t.Fatalf("online = %v, want only relogin session", ids)
	}
	if n := s.rdb.ZCard(ctx, onlineIndexKey).Val(); n != 1 {
		t.Fatalf("index size = %d, stale sessions not cleaned", n)
	}
}

func TestKickOnlineSession(t *testing.T) {
	s := testSession(t)
	ctx := context.Background()
	token := issueAndTouch(t, s, 1, "203.0.113.1")
	sid := s.SessionID(token)

	if ok, err := s.Kick(ctx, "not-exist"); err != nil || ok {
		t.Fatalf("kick unknown = %v, %v", ok, err)
	}
	if ok, err := s.Kick(ctx, sid); err != nil || !ok {
		t.Fatalf("kick = %v, %v", ok, err)
	}
	if _, _, err := s.Verify(ctx, token); err != ErrInvalidToken {
		t.Fatalf("verify after kick err = %v, want ErrInvalidToken", err)
	}
	if ids := onlineIDs(t, s); len(ids) != 0 {
		t.Fatalf("online = %v, want empty", ids)
	}
	if ok, _ := s.Kick(ctx, sid); ok {
		t.Fatal("kicking twice must report offline")
	}

	// 被顶替的旧会话不能再用来踢掉新会话
	old := issueAndTouch(t, s, 1, "203.0.113.1")
	current := issueAndTouch(t, s, 1, "203.0.113.2")
	if ok, _ := s.Kick(ctx, s.SessionID(old)); ok {
		t.Fatal("stale session reported as kicked")
	}
	if _, _, err := s.Verify(ctx, current); err != nil {
		t.Fatalf("current session must survive, err = %v", err)
	}
}

func TestTouchIgnoresInvalidToken(t *testing.T) {
	s := testSession(t)
	if err := s.Touch(context.Background(), "not-a-jwt", "203.0.113.1", ""); err != nil {
		t.Fatal(err)
	}
	if s.SessionID("not-a-jwt") != "" {
		t.Fatal("invalid token must not yield a session id")
	}
	if ids := onlineIDs(t, s); len(ids) != 0 {
		t.Fatalf("online = %v, want empty", ids)
	}
}
