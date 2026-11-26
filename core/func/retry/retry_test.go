package retry

import (
	"errors"
	"testing"
	"time"
)

func TestNewRetryDefaults(t *testing.T) {
	r := NewRetry(func() error { return nil })
	if r.times != 3 || r.delay != time.Second {
		t.Fatalf("defaults = times %d delay %v", r.times, r.delay)
	}
}

func TestRetrySuccessAfterFailures(t *testing.T) {
	calls := 0
	err := NewRetry(func() error {
		calls++
		if calls < 3 {
			return errors.New("temporary")
		}
		return nil
	}).SetTimes(5).SetDelay(time.Millisecond).Do()
	if err != nil {
		t.Fatalf("Do error: %v", err)
	}
	if calls != 3 {
		t.Fatalf("calls = %d, want 3", calls)
	}
}

func TestRetryExhausted(t *testing.T) {
	calls := 0
	last := errors.New("last")
	err := NewRetry(func() error {
		calls++
		if calls == 2 {
			return last
		}
		return errors.New("other")
	}).SetTimes(2).SetDelay(time.Millisecond).Do()
	if !errors.Is(err, last) {
		t.Fatalf("Do error = %v, want last error only", err)
	}
	if calls != 2 {
		t.Fatalf("calls = %d, want 2", calls)
	}
}
