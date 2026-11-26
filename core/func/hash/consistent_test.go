package hash

import "testing"

func TestHash(t *testing.T) {
	h := New()
	if _, err := h.Get("key"); err == nil {
		t.Fatal("expected error with no nodes")
	}

	h.Add("node-a")
	h.Add("node-b")
	h.Add("node-c")

	first, err := h.Get("user-1")
	if err != nil {
		t.Fatalf("Get error: %v", err)
	}
	for i := 0; i < 10; i++ {
		got, _ := h.Get("user-1")
		if got != first {
			t.Fatalf("hash not stable: %s vs %s", got, first)
		}
	}
	if len(h.Members()) != 3 {
		t.Fatalf("Members = %v", h.Members())
	}
}
