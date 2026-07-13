package resilience

import (
	"context"
	"errors"
	"testing"
	"time"
)

func TestDo_SucceedsFirstTry(t *testing.T) {
	t.Parallel()
	calls := 0
	v, err := Do(context.Background(), DefaultRetryPolicy(), func(context.Context) (int, error) {
		calls++
		return 42, nil
	})
	if err != nil || v != 42 || calls != 1 {
		t.Fatalf("want 42,nil,1 got %d,%v,%d", v, err, calls)
	}
}

func TestDo_RetriesThenSucceeds(t *testing.T) {
	t.Parallel()
	calls := 0
	p := RetryPolicy{MaxAttempts: 5, BaseDelay: time.Millisecond, MaxDelay: 5 * time.Millisecond, Multiplier: 2}
	v, err := Do(context.Background(), p, func(context.Context) (string, error) {
		calls++
		if calls < 3 {
			return "", errors.New("transient")
		}
		return "ok", nil
	})
	if err != nil || v != "ok" || calls != 3 {
		t.Fatalf("want ok,nil,3 got %q,%v,%d", v, err, calls)
	}
}

func TestDo_ExhaustsAttempts(t *testing.T) {
	t.Parallel()
	calls := 0
	p := RetryPolicy{MaxAttempts: 3, BaseDelay: time.Millisecond, MaxDelay: time.Millisecond, Multiplier: 1}
	_, err := Do(context.Background(), p, func(context.Context) (int, error) {
		calls++
		return 0, errors.New("always fails")
	})
	if err == nil || calls != 3 {
		t.Fatalf("want error after 3 calls, got %v,%d", err, calls)
	}
}

func TestDo_PermanentStopsImmediately(t *testing.T) {
	t.Parallel()
	calls := 0
	sentinel := errors.New("fatal")
	_, err := Do(context.Background(), DefaultRetryPolicy(), func(context.Context) (int, error) {
		calls++
		return 0, AsPermanent(sentinel)
	})
	if !errors.Is(err, sentinel) || calls != 1 {
		t.Fatalf("want sentinel after 1 call, got %v,%d", err, calls)
	}
}

func TestDo_RespectsContextCancellation(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	_, err := Do(ctx, DefaultRetryPolicy(), func(context.Context) (int, error) {
		return 0, errors.New("should not run")
	})
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("want context canceled, got %v", err)
	}
}
