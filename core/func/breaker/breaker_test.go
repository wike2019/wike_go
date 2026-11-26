package breaker

import (
	"errors"
	"testing"
	"time"

	"github.com/sony/gobreaker"
)

func TestDefaultToTrip(t *testing.T) {
	tests := []struct {
		name   string
		counts gobreaker.Counts
		want   bool
	}{
		{"no requests", gobreaker.Counts{}, false},
		{"too few requests", gobreaker.Counts{Requests: 5, TotalFailures: 5}, false},
		{"low failure ratio", gobreaker.Counts{Requests: 10, TotalFailures: 5}, false},
		{"trip at threshold", gobreaker.Counts{Requests: 10, TotalFailures: 6}, true},
		{"trip all failures", gobreaker.Counts{Requests: 6, TotalFailures: 6}, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := DefaultToTrip(tt.counts); got != tt.want {
				t.Fatalf("DefaultToTrip(%+v) = %v, want %v", tt.counts, got, tt.want)
			}
		})
	}
}

func TestNewCircuitBreaker(t *testing.T) {
	cb := NewCircuitBreaker("test", 1, time.Minute, 50*time.Millisecond)
	if cb.Name() != "test" {
		t.Fatalf("Name = %q", cb.Name())
	}

	fail := errors.New("fail")
	for i := 0; i < 6; i++ {
		_, _ = cb.Execute(func() (interface{}, error) { return nil, fail })
	}
	if cb.State() != gobreaker.StateOpen {
		t.Fatalf("expected open state, got %v", cb.State())
	}
	if _, err := cb.Execute(func() (interface{}, error) { return "ok", nil }); !errors.Is(err, gobreaker.ErrOpenState) {
		t.Fatalf("expected ErrOpenState, got %v", err)
	}

	time.Sleep(60 * time.Millisecond)
	res, err := cb.Execute(func() (interface{}, error) { return "ok", nil })
	if err != nil || res != "ok" {
		t.Fatalf("half-open execute = %v, %v", res, err)
	}
	if cb.State() != gobreaker.StateClosed {
		t.Fatalf("expected closed state, got %v", cb.State())
	}
}

func TestNewCircuitBreakerWithSettings(t *testing.T) {
	cb := NewCircuitBreakerWithSettings(gobreaker.Settings{
		Name:        "custom",
		ReadyToTrip: func(c gobreaker.Counts) bool { return c.ConsecutiveFailures >= 1 },
	})
	if cb.Name() != "custom" {
		t.Fatalf("Name = %q", cb.Name())
	}
	_, _ = cb.Execute(func() (interface{}, error) { return nil, errors.New("x") })
	if cb.State() != gobreaker.StateOpen {
		t.Fatalf("expected open state, got %v", cb.State())
	}
}
