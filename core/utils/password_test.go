package utils

import (
	"strings"
	"testing"
)

func TestPasswordHashAndVerify(t *testing.T) {
	hash, err := PasswordHash("secret")
	if err != nil {
		t.Fatalf("PasswordHash error: %v", err)
	}
	if hash == "" || hash == "secret" {
		t.Fatalf("unexpected hash: %q", hash)
	}
	if !PasswordVerify("secret", hash) {
		t.Fatal("expected password to verify")
	}
	if PasswordVerify("wrong", hash) {
		t.Fatal("expected wrong password to fail")
	}
	if PasswordVerify("secret", "not-a-hash") {
		t.Fatal("expected invalid hash to fail")
	}
}

func TestPasswordHashTooLong(t *testing.T) {
	if _, err := PasswordHash(strings.Repeat("a", 100)); err == nil {
		t.Fatal("expected error for password longer than 72 bytes")
	}
}
