// Package events provides an in-process EventPublisher with a fan-out subscriber
// model. It stands in for a real message bus (Kafka/NATS): the application core
// depends only on ports.EventPublisher, so swapping this for a durable broker is
// a one-line change in the composition root.
package events

import (
	"context"
	"sync"

	"github.com/ABHIJEET-MUNESHWAR/BrokerCore/internal/domain"
	"github.com/ABHIJEET-MUNESHWAR/BrokerCore/internal/ports"
)

// Handler consumes a published domain event.
type Handler func(ctx context.Context, e domain.OrderEvent)

// InMemoryBus is a concurrency-safe, fan-out publish/subscribe bus. Published
// events are buffered per subscriber and delivered by a dedicated goroutine so a
// slow consumer never blocks the publisher (bounded, back-pressured channels).
type InMemoryBus struct {
	mu          sync.RWMutex
	subscribers []chan domain.OrderEvent
	handlers    []Handler
	bufSize     int
	wg          sync.WaitGroup
	onPublish   func(domain.OrderEvent)
	closed      bool
}

var _ ports.EventPublisher = (*InMemoryBus)(nil)

// NewInMemoryBus builds a bus with the given per-subscriber buffer size.
func NewInMemoryBus(bufSize int) *InMemoryBus {
	if bufSize <= 0 {
		bufSize = 256
	}
	return &InMemoryBus{bufSize: bufSize}
}

// OnPublish registers an observer (e.g. metrics) called for every event.
func (b *InMemoryBus) OnPublish(fn func(domain.OrderEvent)) {
	b.mu.Lock()
	b.onPublish = fn
	b.mu.Unlock()
}

// Subscribe registers a handler and starts its delivery goroutine.
func (b *InMemoryBus) Subscribe(h Handler) {
	b.mu.Lock()
	defer b.mu.Unlock()
	ch := make(chan domain.OrderEvent, b.bufSize)
	b.subscribers = append(b.subscribers, ch)
	b.handlers = append(b.handlers, h)
	b.wg.Add(1)
	go func() {
		defer b.wg.Done()
		for e := range ch {
			h(context.Background(), e)
		}
	}()
}

// Publish fans an event out to all subscribers. Delivery is non-blocking: if a
// subscriber's buffer is full the event is dropped for that subscriber only,
// preserving publisher liveness (at-most-once for slow consumers).
func (b *InMemoryBus) Publish(_ context.Context, events ...domain.OrderEvent) error {
	b.mu.RLock()
	defer b.mu.RUnlock()
	if b.closed {
		return nil
	}
	for _, e := range events {
		if b.onPublish != nil {
			b.onPublish(e)
		}
		for _, ch := range b.subscribers {
			select {
			case ch <- e:
			default:
			}
		}
	}
	return nil
}

// Close stops all subscriber goroutines and waits for them to drain.
func (b *InMemoryBus) Close() {
	b.mu.Lock()
	if b.closed {
		b.mu.Unlock()
		return
	}
	b.closed = true
	for _, ch := range b.subscribers {
		close(ch)
	}
	b.mu.Unlock()
	b.wg.Wait()
}
