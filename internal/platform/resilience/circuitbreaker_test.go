package resilience

import (
	"context"
	"errors"
	"testing"
	"time"
)

func TestCircuitBreaker_OpensAfterThreshold(t *testing.T) {
	t.Parallel()
	cb := NewCircuitBreaker(BreakerConfig{FailureThreshold: 3, OpenTimeout: time.Minute})
	failing := func(context.Context) (int, error) { return 0, errors.New("boom") }
	for i := 0; i < 3; i++ {
		_, _ = Execute(context.Background(), cb, failing)
	}
	if cb.State() != StateOpen {
		t.Fatalf("want open, got %s", cb.State())
	}
	// While open, calls are rejected without invoking the operation.
	called := false
	_, err := Execute(context.Background(), cb, func(context.Context) (int, error) {
		called = true
		return 1, nil
	})
	if !errors.Is(err, ErrCircuitOpen) || called {
		t.Fatalf("want ErrCircuitOpen and no call, got err=%v called=%v", err, called)
	}
}

func TestCircuitBreaker_HalfOpenRecovers(t *testing.T) {
	t.Parallel()
	now := time.Unix(0, 0)
	clock := func() time.Time { return now }
	cb := NewCircuitBreaker(BreakerConfig{
		FailureThreshold: 2, SuccessThreshold: 2, OpenTimeout: 10 * time.Second, Now: clock,
	})
	failing := func(context.Context) (int, error) { return 0, errors.New("boom") }
	for i := 0; i < 2; i++ {
		_, _ = Execute(context.Background(), cb, failing)
	}
	if cb.State() != StateOpen {
		t.Fatalf("want open, got %s", cb.State())
	}
	// Advance past the cool-down: breaker should allow trial calls (half-open).
	now = now.Add(11 * time.Second)
	ok := func(context.Context) (int, error) { return 1, nil }
	if _, err := Execute(context.Background(), cb, ok); err != nil {
		t.Fatalf("half-open trial should be allowed: %v", err)
	}
	// One more success closes the breaker.
	if _, err := Execute(context.Background(), cb, ok); err != nil {
		t.Fatal(err)
	}
	if cb.State() != StateClosed {
		t.Fatalf("want closed after recovery, got %s", cb.State())
	}
}

func TestCircuitBreaker_HalfOpenFailureReopens(t *testing.T) {
	t.Parallel()
	now := time.Unix(0, 0)
	clock := func() time.Time { return now }
	cb := NewCircuitBreaker(BreakerConfig{FailureThreshold: 1, OpenTimeout: time.Second, Now: clock})
	_, _ = Execute(context.Background(), cb, func(context.Context) (int, error) { return 0, errors.New("x") })
	now = now.Add(2 * time.Second)
	_ = cb.State() // triggers half-open
	_, _ = Execute(context.Background(), cb, func(context.Context) (int, error) { return 0, errors.New("still failing") })
	if cb.State() != StateOpen {
		t.Fatalf("want reopened, got %s", cb.State())
	}
}

func TestCircuitBreaker_StateChangeCallback(t *testing.T) {
	t.Parallel()
	cb := NewCircuitBreaker(BreakerConfig{FailureThreshold: 1, OpenTimeout: time.Minute})
	var transitions []string
	cb.OnStateChange(func(from, to BreakerState) {
		transitions = append(transitions, from.String()+"->"+to.String())
	})
	_, _ = Execute(context.Background(), cb, func(context.Context) (int, error) { return 0, errors.New("x") })
	if len(transitions) == 0 {
		t.Fatalf("expected a state-change callback")
	}
}
