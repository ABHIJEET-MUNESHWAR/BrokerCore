// Package resilience provides reusable, dependency-light fault-tolerance
// primitives — bounded retry with exponential backoff and jitter, and a
// three-state circuit breaker. They are generic over the operation result so
// they compose around any fallible call (venue routing, AI calls, DB writes).
package resilience

import (
	"context"
	"errors"
	"math"
	"math/rand"
	"time"
)

// RetryPolicy configures bounded exponential backoff with full jitter.
type RetryPolicy struct {
	MaxAttempts int           // total attempts including the first (>=1)
	BaseDelay   time.Duration // delay before the second attempt
	MaxDelay    time.Duration // cap on any single backoff delay
	Multiplier  float64       // backoff growth factor (>=1)
}

// DefaultRetryPolicy returns a sensible policy for outbound I/O.
func DefaultRetryPolicy() RetryPolicy {
	return RetryPolicy{MaxAttempts: 3, BaseDelay: 50 * time.Millisecond, MaxDelay: 2 * time.Second, Multiplier: 2.0}
}

// Permanent wraps an error to signal that it must not be retried. The retry loop
// stops immediately and unwraps the underlying cause.
type Permanent struct{ Err error }

func (p *Permanent) Error() string { return p.Err.Error() }
func (p *Permanent) Unwrap() error { return p.Err }

// AsPermanent marks an error as non-retryable.
func AsPermanent(err error) error {
	if err == nil {
		return nil
	}
	return &Permanent{Err: err}
}

// Do executes op under the retry policy, returning the first success or the last
// error. It honours context cancellation between attempts and stops early on a
// Permanent error. It is generic so the operation may return any value type.
func Do[T any](ctx context.Context, p RetryPolicy, op func(ctx context.Context) (T, error)) (T, error) {
	var zero T
	if p.MaxAttempts < 1 {
		p.MaxAttempts = 1
	}
	var lastErr error
	for attempt := 1; attempt <= p.MaxAttempts; attempt++ {
		if err := ctx.Err(); err != nil {
			return zero, err
		}
		v, err := op(ctx)
		if err == nil {
			return v, nil
		}
		var perm *Permanent
		if errors.As(err, &perm) {
			return zero, perm.Err
		}
		lastErr = err
		if attempt == p.MaxAttempts {
			break
		}
		if !sleep(ctx, p.backoff(attempt)) {
			return zero, ctx.Err()
		}
	}
	return zero, lastErr
}

// backoff computes the jittered delay before the (attempt+1)-th try.
func (p RetryPolicy) backoff(attempt int) time.Duration {
	if p.Multiplier < 1 {
		p.Multiplier = 1
	}
	d := float64(p.BaseDelay) * math.Pow(p.Multiplier, float64(attempt-1))
	if p.MaxDelay > 0 && d > float64(p.MaxDelay) {
		d = float64(p.MaxDelay)
	}
	// Full jitter in [0, d] decorrelates concurrent retriers (thundering herd).
	return time.Duration(rand.Int63n(int64(d) + 1))
}

// sleep waits for d or until ctx is done, reporting whether it slept fully.
func sleep(ctx context.Context, d time.Duration) bool {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return false
	case <-t.C:
		return true
	}
}
