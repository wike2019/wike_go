package bloomfilter

import "testing"

func TestBloom(t *testing.T) {
	b := NewBloom()
	if b.Exists("a") {
		t.Fatal("empty filter should not contain key")
	}
	b.Add("a")
	b.Add("b")
	if !b.Exists("a") || !b.Exists("b") {
		t.Fatal("added keys should exist")
	}
	if err := b.Clear(); err != nil {
		t.Fatalf("Clear error: %v", err)
	}
	if b.Exists("a") {
		t.Fatal("cleared filter should not contain key")
	}
}
