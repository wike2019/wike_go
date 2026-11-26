package auth

import (
	"context"
	"testing"
	"time"

	"github.com/alicebob/miniredis/v2"
	"github.com/redis/go-redis/v9"
	"github.com/spf13/viper"
)

func testSession(t *testing.T) *Session {
	t.Helper()
	cfg := viper.New()
	cfg.Set("jwt_secret", "test-secret")
	return NewSession(redis.NewClient(&redis.Options{Addr: miniredis.RunT(t).Addr()}), cfg)
}

func TestLoginFailureBansIPAfterThreeAttempts(t *testing.T) {
	s := testSession(t)
	ctx := context.Background()
	const ip = "203.0.113.10"

	for i := 0; i < loginFailLimit; i++ {
		banned, err := s.RecordLoginFailure(ctx, ip)
		if err != nil {
			t.Fatal(err)
		}
		if i < loginFailLimit-1 && banned != 0 {
			t.Fatalf("attempt %d banned = %d, want 0", i+1, banned)
		}
		if i == loginFailLimit-1 && banned != int(loginBanTTL/time.Second) {
			t.Fatalf("third failure banned = %d, want %d", banned, int(loginBanTTL/time.Second))
		}
	}

	retryAfter, err := s.LoginBanned(ctx, ip)
	if err != nil {
		t.Fatal(err)
	}
	if retryAfter <= 0 || retryAfter > int(loginBanTTL/time.Second) {
		t.Fatalf("retryAfter = %d", retryAfter)
	}

	banned, err := s.RecordLoginFailure(ctx, ip)
	if err != nil {
		t.Fatal(err)
	}
	if banned <= 0 {
		t.Fatal("already banned IP must still report remaining ttl")
	}
}

func TestLoginFailureTotalBansDespiteSuccessfulLogins(t *testing.T) {
	s := testSession(t)
	ctx := context.Background()
	const ip = "203.0.113.12"

	for i := 1; i <= loginFailTotalLimit; i++ {
		banned, err := s.RecordLoginFailure(ctx, ip)
		if err != nil {
			t.Fatal(err)
		}
		if i < loginFailTotalLimit {
			if banned != 0 {
				t.Fatalf("failure %d banned = %d, want 0", i, banned)
			}
			if i%2 == 0 {
				if err := s.ClearLoginFailures(ctx, ip); err != nil {
					t.Fatal(err)
				}
			}
			continue
		}
		if banned != int(loginBanTTL/time.Second) {
			t.Fatalf("failure %d banned = %d, want %d", i, banned, int(loginBanTTL/time.Second))
		}
	}
	if retryAfter, err := s.LoginBanned(ctx, ip); err != nil || retryAfter <= 0 {
		t.Fatalf("retryAfter = %d, err = %v", retryAfter, err)
	}
}

func TestClearLoginFailuresPreventsBan(t *testing.T) {
	s := testSession(t)
	ctx := context.Background()
	const ip = "203.0.113.11"

	if _, err := s.RecordLoginFailure(ctx, ip); err != nil {
		t.Fatal(err)
	}
	if _, err := s.RecordLoginFailure(ctx, ip); err != nil {
		t.Fatal(err)
	}
	if err := s.ClearLoginFailures(ctx, ip); err != nil {
		t.Fatal(err)
	}
	banned, err := s.RecordLoginFailure(ctx, ip)
	if err != nil {
		t.Fatal(err)
	}
	if banned != 0 {
		t.Fatalf("cleared failures should not ban, got %d", banned)
	}
	retryAfter, err := s.LoginBanned(ctx, ip)
	if err != nil {
		t.Fatal(err)
	}
	if retryAfter != 0 {
		t.Fatalf("unexpected ban ttl %d", retryAfter)
	}
}
