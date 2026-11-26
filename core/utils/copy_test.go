package utils

import "testing"

type copySrc struct {
	Name  string
	Age   int
	Score float64
	Extra string
}

type copyDst struct {
	Name    string
	Age     int64
	Score   float64
	Missing string
	private string
}

type copyDstPrivate struct {
	Name string
	name string
}

type copySrcPrivate struct {
	Name string
	name string
}

func TestCopyProperties(t *testing.T) {
	src := copySrc{Name: "wike", Age: 18, Score: 99.5, Extra: "x"}

	t.Run("struct source", func(t *testing.T) {
		var dst copyDst
		if err := CopyProperties(&dst, src); err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if dst.Name != "wike" || dst.Score != 99.5 {
			t.Fatalf("fields not copied: %+v", dst)
		}
		if dst.Age != 0 {
			t.Fatalf("field with different type should be skipped, got %d", dst.Age)
		}
		if dst.Missing != "" {
			t.Fatalf("missing field should stay empty, got %q", dst.Missing)
		}
	})

	t.Run("pointer source", func(t *testing.T) {
		var dst copyDst
		if err := CopyProperties(&dst, &src); err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if dst.Name != "wike" {
			t.Fatalf("fields not copied: %+v", dst)
		}
	})

	t.Run("unexported field is not set", func(t *testing.T) {
		var dst copyDstPrivate
		if err := CopyProperties(&dst, copySrcPrivate{Name: "a", name: "b"}); err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if dst.Name != "a" || dst.name != "" {
			t.Fatalf("unexpected result: %+v", dst)
		}
	})

	t.Run("dst not pointer", func(t *testing.T) {
		if err := CopyProperties(copyDst{}, src); err == nil {
			t.Fatal("expected error for non-pointer dst")
		}
	})

	t.Run("dst pointer to non struct", func(t *testing.T) {
		n := 1
		if err := CopyProperties(&n, src); err == nil {
			t.Fatal("expected error for non-struct dst")
		}
	})

	t.Run("src not struct", func(t *testing.T) {
		var dst copyDst
		if err := CopyProperties(&dst, 1); err == nil {
			t.Fatal("expected error for non-struct src")
		}
	})

	t.Run("nil dst recovers from panic", func(t *testing.T) {
		if err := CopyProperties(nil, src); err == nil {
			t.Fatal("expected error recovered from panic")
		}
	})
}
