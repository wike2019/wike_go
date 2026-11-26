package memory

import (
	"testing"
	"time"

	"github.com/wike2019/wike_core/func/cache"
)

type Test struct {
	Name string
}

var _ cache.Cacher = (*Cache)(nil)

func TestCacheSetGet(t *testing.T) {
	c := NewCache()
	c.Set("a", &Test{Name: "caasc"}, NoExpiration)
	c.Set("a1", "11131", DefaultExpiration)

	b := &Test{}
	if !c.Get("a", b) || b.Name != "caasc" {
		t.Fatalf("Get(a) = %+v", b)
	}
	var td string
	if !c.Get("a1", &td) || td != "11131" {
		t.Fatalf("Get(a1) = %q", td)
	}
}

func TestCacheMiss(t *testing.T) {
	c := NewCache()
	var s string
	if c.Get("missing", &s) {
		t.Fatal("expected miss")
	}
}

func TestCacheUnmarshalError(t *testing.T) {
	c := NewCache()
	c.Set("k", "text", NoExpiration)
	var n int
	if c.Get("k", &n) {
		t.Fatal("expected false on type mismatch")
	}
}

func TestCacheDelete(t *testing.T) {
	c := NewCache()
	c.Set("k", 1, NoExpiration)
	if !c.Delete("k") {
		t.Fatal("Delete should return true")
	}
	var n int
	if c.Get("k", &n) {
		t.Fatal("expected miss after delete")
	}
}

func TestCacheExpiration(t *testing.T) {
	c := NewCache()
	c.Set("k", 1, 10*time.Millisecond)
	time.Sleep(20 * time.Millisecond)
	var n int
	if c.Get("k", &n) {
		t.Fatal("expected expired entry")
	}
}

func TestCacheWithService(t *testing.T) {
	svc := cache.ServiceCache(NewCache())
	calls := 0
	fn := func() Test {
		calls++
		return Test{Name: "x"}
	}
	cache.FindWithCallBack("k", time.Minute, svc, fn)
	got := cache.FindWithCallBack("k", time.Minute, svc, fn)
	if got.Name != "x" || calls != 1 {
		t.Fatalf("got=%+v calls=%d", got, calls)
	}
}
