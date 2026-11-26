package redis

import (
	"testing"
	"time"

	"github.com/alicebob/miniredis/v2"
	goredis "github.com/redis/go-redis/v9"
	"github.com/wike2019/wike_core/func/cache"
)

type Test struct {
	Name string
}

var _ cache.Cacher = (*Cache)(nil)

func newTestCache(t *testing.T) (*miniredis.Miniredis, *Cache) {
	t.Helper()
	mr := miniredis.RunT(t)
	client := goredis.NewClient(&goredis.Options{Addr: mr.Addr()})
	t.Cleanup(func() { _ = client.Close() })
	return mr, NewCache(client)
}

func TestCacheSetGet(t *testing.T) {
	_, c := newTestCache(t)
	c.Set("a", &Test{Name: "caasc"}, NoExpiration)
	c.Set("a1", "1111", DefaultExpiration)

	b := &Test{}
	if !c.Get("a", b) || b.Name != "caasc" {
		t.Fatalf("Get(a) = %+v", b)
	}
	var td string
	if !c.Get("a1", &td) || td != "1111" {
		t.Fatalf("Get(a1) = %q", td)
	}
}

func TestCacheExpiration(t *testing.T) {
	mr, c := newTestCache(t)
	c.Set("k", 1, time.Second)
	if ttl := mr.TTL("k"); ttl != time.Second {
		t.Fatalf("TTL = %v", ttl)
	}
	mr.FastForward(2 * time.Second)
	var n int
	if c.Get("k", &n) {
		t.Fatal("expected expired key")
	}
}

func TestCacheMissAndUnmarshalError(t *testing.T) {
	_, c := newTestCache(t)
	var s string
	if c.Get("missing", &s) {
		t.Fatal("expected miss")
	}
	c.Set("k", "text", NoExpiration)
	var n int
	if c.Get("k", &n) {
		t.Fatal("expected false on type mismatch")
	}
}

func TestCacheDelete(t *testing.T) {
	mr, c := newTestCache(t)
	c.Set("k", 1, NoExpiration)
	if !c.Delete("k") {
		t.Fatal("Delete should succeed")
	}
	if mr.Exists("k") {
		t.Fatal("key still exists")
	}

	mr.Close()
	if c.Delete("k") {
		t.Fatal("Delete should fail when server is down")
	}
}
