package auth

import (
	"context"
	"errors"
	"testing"

	"github.com/alicebob/miniredis/v2"
	"github.com/redis/go-redis/v9"
	"github.com/spf13/viper"
)

func TestChallengeAttemptLimit(t *testing.T) {
	ctx := context.Background()
	mr := miniredis.RunT(t)
	s := NewSession(redis.NewClient(&redis.Options{Addr: mr.Addr()}), viper.New())
	ch := LoginChallenge{UserID: 7, Version: 3, IP: "198.51.100.7"}

	ticket, code, err := s.StartChallenge(ctx, ch)
	if err != nil || len(code) != 6 || len(ticket) != 64 {
		t.Fatalf("StartChallenge = %q, %q, %v", ticket, code, err)
	}
	wrong := "000000"
	if code == wrong {
		wrong = "111111"
	}
	for i := 1; i <= verifyMaxAttempts; i++ {
		want := ErrVerifyCode
		if i == verifyMaxAttempts {
			want = ErrVerifyTooMany
		}
		got, err := s.VerifyChallenge(ctx, ticket, wrong, ch.IP)
		if !errors.Is(err, want) || got.UserID != ch.UserID {
			t.Fatalf("attempt %d = %+v, %v, want %v", i, got, err, want)
		}
	}
	if _, err := s.VerifyChallenge(ctx, ticket, code, ch.IP); !errors.Is(err, ErrVerifyExpired) {
		t.Fatalf("verify after limit = %v", err)
	}

	if _, _, err := s.StartChallenge(ctx, ch); !errors.Is(err, ErrVerifyTooFrequent) {
		t.Fatalf("restart within cooldown = %v", err)
	}
	mr.FastForward(verifyCooldown)
	ticket, code, err = s.StartChallenge(ctx, ch)
	if err != nil {
		t.Fatal(err)
	}
	got, err := s.VerifyChallenge(ctx, ticket, code, ch.IP)
	if err != nil || got != ch {
		t.Fatalf("verify = %+v, %v", got, err)
	}

	mr.FastForward(verifyCooldown)
	ticket, code, err = s.StartChallenge(ctx, ch)
	if err != nil {
		t.Fatal(err)
	}
	mr.FastForward(VerifyTTL)
	if _, err := s.VerifyChallenge(ctx, ticket, code, ch.IP); !errors.Is(err, ErrVerifyExpired) {
		t.Fatalf("verify after ttl = %v", err)
	}
}
