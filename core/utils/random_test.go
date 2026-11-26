package utils

import (
	"strings"
	"testing"
)

func TestRandomString(t *testing.T) {
	for _, n := range []int64{0, 1, 16, 64} {
		s := RandomString(n)
		if int64(len(s)) != n {
			t.Fatalf("RandomString(%d) length = %d", n, len(s))
		}
		for _, r := range s {
			if !strings.ContainsRune(string(letters), r) {
				t.Fatalf("unexpected rune %q", r)
			}
		}
	}
}

func TestGetRandomNum(t *testing.T) {
	for i := 0; i < 200; i++ {
		n := GetRandomNum(3, 7)
		if n < 3 || n > 7 {
			t.Fatalf("GetRandomNum(3, 7) = %d out of range", n)
		}
	}
	if n := GetRandomNum(5, 5); n != 5 {
		t.Fatalf("GetRandomNum(5, 5) = %d", n)
	}
}
