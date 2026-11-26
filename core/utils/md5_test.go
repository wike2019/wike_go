package utils

import "testing"

func TestMD5V(t *testing.T) {
	if got := MD5V([]byte("hello")); got != "5d41402abc4b2a76b9719d911017c592" {
		t.Fatalf("MD5V(hello) = %s", got)
	}
	if got := MD5V([]byte("")); got != "d41d8cd98f00b204e9800998ecf8427e" {
		t.Fatalf("MD5V(empty) = %s", got)
	}
	if got := MD5V([]byte("hello"), 0x01); got != "01"+"5d41402abc4b2a76b9719d911017c592" {
		t.Fatalf("MD5V with prefix = %s", got)
	}
}

func TestCheckMd5(t *testing.T) {
	if !CheckMd5([]byte("hello"), "5d41402abc4b2a76b9719d911017c592") {
		t.Fatal("expected md5 to match")
	}
	if CheckMd5([]byte("hello"), "wrong") {
		t.Fatal("expected md5 mismatch")
	}
}
