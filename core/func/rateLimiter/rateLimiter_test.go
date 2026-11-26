package rateLimiter

import (
	"testing"

	"golang.org/x/time/rate"
)

func TestGetLimiterReusesInstance(t *testing.T) {
	c := NewRateLimiterCache(2)
	a := c.GetLimiter("a", rate.Limit(1), 1)
	if a2 := c.GetLimiter("a", rate.Limit(100), 100); a2 != a {
		t.Fatal("expected cached limiter for same key")
	}
	if b := c.GetLimiter("b", rate.Limit(1), 1); b == a {
		t.Fatal("expected new limiter for different key")
	}
}

func TestGetLimiterEviction(t *testing.T) {
	c := NewRateLimiterCache(1)
	a := c.GetLimiter("a", rate.Limit(1), 1)
	c.GetLimiter("b", rate.Limit(1), 1)
	if a2 := c.GetLimiter("a", rate.Limit(1), 1); a2 == a {
		t.Fatal("expected evicted limiter to be recreated")
	}
}

func TestLimiterAllow(t *testing.T) {
	lim := RateLimit().GetLimiter("ip", rate.Limit(0.001), 2)
	if !lim.Allow() || !lim.Allow() {
		t.Fatal("burst requests should be allowed")
	}
	if lim.Allow() {
		t.Fatal("request over burst should be rejected")
	}
}
