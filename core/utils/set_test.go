package utils

import (
	"sort"
	"testing"
)

func TestSet(t *testing.T) {
	s := NewSet()
	for _, v := range []int{3, 1, 2, 3, 1} {
		if err := s.Add(v); err != nil {
			t.Fatalf("Add error: %v", err)
		}
	}
	var list []int
	if err := s.List(&list); err != nil {
		t.Fatalf("List error: %v", err)
	}
	sort.Ints(list)
	if len(list) != 3 || list[0] != 1 || list[1] != 2 || list[2] != 3 {
		t.Fatalf("List() = %v", list)
	}
}

func TestSetStructs(t *testing.T) {
	type item struct {
		ID int `json:"id"`
	}
	s := NewSet()
	_ = s.Add(item{ID: 1})
	_ = s.Add(item{ID: 1})
	_ = s.Add(item{ID: 2})
	var list []item
	if err := s.List(&list); err != nil {
		t.Fatalf("List error: %v", err)
	}
	if len(list) != 2 {
		t.Fatalf("expected 2 unique items, got %v", list)
	}
}

func TestSetAddError(t *testing.T) {
	s := NewSet()
	if err := s.Add(make(chan int)); err == nil {
		t.Fatal("expected marshal error")
	}
}

func TestSetListErrors(t *testing.T) {
	s := NewSet()
	_ = s.Add("a")
	var wrong []int
	if err := s.List(&wrong); err == nil {
		t.Fatal("expected unmarshal error into wrong type")
	}

	broken := NewSet()
	broken.mapData.Set("{invalid", Empty{})
	var any []interface{}
	if err := broken.List(&any); err == nil {
		t.Fatal("expected error for invalid stored json")
	}
}
