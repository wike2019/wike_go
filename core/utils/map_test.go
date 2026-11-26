package utils

import (
	"sort"
	"strconv"
	"sync"
	"testing"
)

func TestMapSync(t *testing.T) {
	m := NewMap[int]()
	m.Set("a", 1)
	m.Set("b", 2)

	if got := m.Get("a"); got != 1 {
		t.Fatalf("Get(a) = %d, want 1", got)
	}
	if got := m.Get("missing"); got != 0 {
		t.Fatalf("Get(missing) = %d, want zero value", got)
	}

	keys := m.Keys()
	sort.Strings(keys)
	if len(keys) != 2 || keys[0] != "a" || keys[1] != "b" {
		t.Fatalf("Keys() = %v", keys)
	}

	values := m.Values()
	sort.Ints(values)
	if len(values) != 2 || values[0] != 1 || values[1] != 2 {
		t.Fatalf("Values() = %v", values)
	}

	m.Delete("a")
	if len(m.Keys()) != 1 {
		t.Fatalf("Delete did not remove key, keys = %v", m.Keys())
	}
}

func TestMapSyncConcurrent(t *testing.T) {
	m := NewMap[int]()
	var wg sync.WaitGroup
	for i := 0; i < 100; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			key := strconv.Itoa(i)
			m.Set(key, i)
			_ = m.Get(key)
			_ = m.Keys()
			_ = m.Values()
		}(i)
	}
	wg.Wait()
	if len(m.Keys()) != 100 {
		t.Fatalf("expected 100 keys, got %d", len(m.Keys()))
	}
}
