package utils

import (
	"testing"
	"time"

	"github.com/alicebob/miniredis/v2"
	"github.com/bsm/redislock"
	"github.com/redis/go-redis/v9"
)

func newTestRedis(t *testing.T) (*miniredis.Miniredis, *redis.Client) {
	t.Helper()
	mr := miniredis.RunT(t)
	client := redis.NewClient(&redis.Options{Addr: mr.Addr()})
	t.Cleanup(func() { _ = client.Close() })
	return mr, client
}

func TestRedisQueue(t *testing.T) {
	_, client := newTestRedis(t)
	q := NewRedisQueue(client)

	type msg struct {
		ID   int    `json:"id"`
		Body string `json:"body"`
	}
	if err := q.Push("queue", msg{ID: 1, Body: "hello"}); err != nil {
		t.Fatalf("Push error: %v", err)
	}
	var got msg
	if err := q.Pop("queue", &got); err != nil {
		t.Fatalf("Pop error: %v", err)
	}
	if got.ID != 1 || got.Body != "hello" {
		t.Fatalf("Pop got %+v", got)
	}
}

func TestRedisQueuePopUnmarshalError(t *testing.T) {
	_, client := newTestRedis(t)
	q := NewRedisQueue(client)
	if err := q.Push("queue", "text"); err != nil {
		t.Fatalf("Push error: %v", err)
	}
	var got int
	if err := q.Pop("queue", &got); err == nil {
		t.Fatal("expected unmarshal error")
	}
}

func TestRedisQueueConnectionError(t *testing.T) {
	mr, client := newTestRedis(t)
	q := NewRedisQueue(client)
	mr.Close()
	if err := q.Push("queue", 1); err == nil {
		t.Fatal("expected push error on closed server")
	}
	var got int
	if err := q.Pop("queue", &got); err == nil {
		t.Fatal("expected pop error on closed server")
	}
}

func TestRedisLock(t *testing.T) {
	mr, client := newTestRedis(t)
	l := NewRedisLock(client)
	if l.String() != "redis" {
		t.Fatalf("String() = %q", l.String())
	}

	lock, err := l.Lock("job", 10, nil)
	if err != nil {
		t.Fatalf("Lock error: %v", err)
	}
	if lock == nil || l.LockData != lock {
		t.Fatal("lock data not stored")
	}
	if !mr.Exists("job") {
		t.Fatal("lock key not set in redis")
	}

	other := NewRedisLock(client)
	if _, err := other.Lock("job", 10, nil); err == nil {
		t.Fatal("expected second lock to fail")
	}

	mr.SetTTL("job", time.Second)
	time.Sleep(6 * time.Second)
	if ttl := mr.TTL("job"); ttl != 10*time.Second {
		t.Fatalf("expected lock to be refreshed to 10s, ttl = %v", ttl)
	}
	_ = lock.Release(t.Context())
}

func TestRedisLockWithOptions(t *testing.T) {
	_, client := newTestRedis(t)
	l := NewRedisLock(client)
	opts := &redislock.Options{RetryStrategy: redislock.NoRetry()}
	if _, err := l.Lock("job2", 1, opts); err != nil {
		t.Fatalf("Lock error: %v", err)
	}
	if _, err := l.Lock("job2", 1, opts); err == nil {
		t.Fatal("expected relock with same client to fail")
	}
}
