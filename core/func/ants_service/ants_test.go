package ants_service

import (
	"errors"
	"testing"
)

func TestPoolAllSuccess(t *testing.T) {
	p, err := NewPool(1)
	if err != nil {
		t.Fatalf("NewPool error: %v", err)
	}
	defer p.Release()

	p.SetTotal(5)
	for i := 0; i < 5; i++ {
		if err := p.Submit(func() error { return nil }); err != nil {
			t.Fatalf("Submit error: %v", err)
		}
	}
	p.Wait()

	if p.Total != 5 || p.Ok != 5 || p.Fail != 0 || p.Error() != nil {
		t.Fatalf("unexpected state: total=%d ok=%d fail=%d err=%v", p.Total, p.Ok, p.Fail, p.Error())
	}
}

func TestPoolWithFailures(t *testing.T) {
	p, err := NewPool(1)
	if err != nil {
		t.Fatalf("NewPool error: %v", err)
	}
	defer p.Release()

	first := errors.New("first")
	second := errors.New("second")
	tasks := []func() error{
		func() error { return first },
		func() error { return nil },
		func() error { return second },
	}
	p.SetTotal(len(tasks))
	for _, task := range tasks {
		if err := p.Submit(task); err != nil {
			t.Fatalf("Submit error: %v", err)
		}
	}
	p.Wait()

	if p.Ok != 1 || p.Fail != 2 {
		t.Fatalf("ok=%d fail=%d", p.Ok, p.Fail)
	}
	if !errors.Is(p.Error(), first) {
		t.Fatalf("Error() = %v, want first error", p.Error())
	}
}

func TestPoolConcurrentCounters(t *testing.T) {
	p, err := NewPool(8)
	if err != nil {
		t.Fatalf("NewPool error: %v", err)
	}
	defer p.Release()

	const total = 1000
	p.SetTotal(total)
	for i := 0; i < total; i++ {
		i := i
		if err := p.Submit(func() error {
			if i%4 == 0 {
				return errors.New("fail")
			}
			return nil
		}); err != nil {
			t.Fatalf("Submit error: %v", err)
		}
	}
	p.Wait()

	if p.Ok != 750 || p.Fail != 250 || p.Error() == nil {
		t.Fatalf("ok=%d fail=%d err=%v", p.Ok, p.Fail, p.Error())
	}
}

func TestNewPoolInvalidSize(t *testing.T) {
	p, err := NewPool(-1)
	if err != nil {
		t.Fatalf("negative size means unlimited pool, got error: %v", err)
	}
	p.Release()
}

func TestSubmitAfterRelease(t *testing.T) {
	p, _ := NewPool(1)
	p.Release()
	if err := p.Submit(func() error { return nil }); err == nil {
		t.Fatal("expected error submitting to released pool")
	}
}
