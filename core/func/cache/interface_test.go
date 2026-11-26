package cache

import (
	"encoding/json"
	"testing"
	"time"
)

type fakeCache struct {
	data map[string][]byte
	sets int
}

func newFakeCache() *fakeCache {
	return &fakeCache{data: map[string][]byte{}}
}

func (f *fakeCache) Set(k string, x interface{}, _ time.Duration) {
	b, _ := json.Marshal(x)
	f.data[k] = b
	f.sets++
}

func (f *fakeCache) Get(k string, obj interface{}) bool {
	b, ok := f.data[k]
	if !ok {
		return false
	}
	return json.Unmarshal(b, obj) == nil
}

func (f *fakeCache) Delete(k string) bool {
	delete(f.data, k)
	return true
}

func TestFindWithCallBack(t *testing.T) {
	fc := newFakeCache()
	svc := ServiceCache(fc)

	calls := 0
	fn := func() []string {
		calls++
		return []string{"a", "b"}
	}

	got := FindWithCallBack("key", time.Minute, svc, fn)
	if len(got) != 2 || calls != 1 || fc.sets != 1 {
		t.Fatalf("first call: got=%v calls=%d sets=%d", got, calls, fc.sets)
	}

	got = FindWithCallBack("key", time.Minute, svc, fn)
	if len(got) != 2 || got[1] != "b" || calls != 1 {
		t.Fatalf("cached call: got=%v calls=%d", got, calls)
	}

	fc.Delete("key")
	FindWithCallBack("key", time.Minute, svc, fn)
	if calls != 2 {
		t.Fatalf("expected callback after delete, calls=%d", calls)
	}
}
