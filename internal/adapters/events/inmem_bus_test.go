package events

import (
	"context"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/ABHIJEET-MUNESHWAR/BrokerCore/internal/domain"
)

func sampleEvent() domain.OrderEvent {
	return domain.OrderEvent{Type: domain.EventOrderAccepted, OrderID: "o1", State: domain.StateAccepted}
}

func TestInMemoryBus_FanOut(t *testing.T) {
	t.Parallel()
	b := NewInMemoryBus(16)
	defer b.Close()

	var wg sync.WaitGroup
	wg.Add(2)
	var a, c int32
	b.Subscribe(func(_ context.Context, _ domain.OrderEvent) { atomic.AddInt32(&a, 1); wg.Done() })
	b.Subscribe(func(_ context.Context, _ domain.OrderEvent) { atomic.AddInt32(&c, 1); wg.Done() })

	if err := b.Publish(context.Background(), sampleEvent()); err != nil {
		t.Fatal(err)
	}
	waitOrTimeout(t, &wg, time.Second)
	if atomic.LoadInt32(&a) != 1 || atomic.LoadInt32(&c) != 1 {
		t.Fatalf("both subscribers should receive the event: a=%d c=%d", a, c)
	}
}

func TestInMemoryBus_OnPublishObserver(t *testing.T) {
	t.Parallel()
	b := NewInMemoryBus(16)
	defer b.Close()
	var count int32
	b.OnPublish(func(domain.OrderEvent) { atomic.AddInt32(&count, 1) })
	_ = b.Publish(context.Background(), sampleEvent(), sampleEvent())
	if atomic.LoadInt32(&count) != 2 {
		t.Fatalf("want 2 observed, got %d", count)
	}
}

func TestInMemoryBus_PublishAfterCloseIsNoop(t *testing.T) {
	t.Parallel()
	b := NewInMemoryBus(16)
	b.Close()
	if err := b.Publish(context.Background(), sampleEvent()); err != nil {
		t.Fatalf("publish after close should be a no-op, got %v", err)
	}
	b.Close() // idempotent close
}

func waitOrTimeout(t *testing.T, wg *sync.WaitGroup, d time.Duration) {
	t.Helper()
	done := make(chan struct{})
	go func() { wg.Wait(); close(done) }()
	select {
	case <-done:
	case <-time.After(d):
		t.Fatal("timed out waiting for subscribers")
	}
}
