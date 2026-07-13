// Package venue contains execution-venue adapters (the outbound port to a
// broker-dealer vendor or exchange). The simulated venue lets the full order
// lifecycle run end-to-end in tests and local development without a real venue.
package venue

import (
	"context"
	"fmt"
	"math/rand"
	"sync"
	"time"

	"github.com/ABHIJEET-MUNESHWAR/BrokerCore/internal/domain"
	"github.com/ABHIJEET-MUNESHWAR/BrokerCore/internal/ports"
)

// SimulatedVenue implements ports.ExecutionVenue with deterministic-by-seed
// behaviour: it can fully fill, partially fill, reject, or inject transient
// errors to exercise the resilience layer.
type SimulatedVenue struct {
	name string

	mu             sync.Mutex
	rng            *rand.Rand
	fillPrice      domain.Money
	partialRatio   float64 // probability a fill is partial
	rejectRatio    float64 // probability the venue rejects
	transientRatio float64 // probability of a transient (retryable) error
	latency        time.Duration
}

var _ ports.ExecutionVenue = (*SimulatedVenue)(nil)

// Option configures the simulated venue.
type Option func(*SimulatedVenue)

// WithSeed makes the venue deterministic for tests.
func WithSeed(seed int64) Option {
	return func(v *SimulatedVenue) { v.rng = rand.New(rand.NewSource(seed)) }
}

// WithFillPrice sets the price used for simulated fills.
func WithFillPrice(m domain.Money) Option { return func(v *SimulatedVenue) { v.fillPrice = m } }

// WithBehaviour tunes the partial/reject/transient probabilities.
func WithBehaviour(partial, reject, transient float64) Option {
	return func(v *SimulatedVenue) {
		v.partialRatio, v.rejectRatio, v.transientRatio = partial, reject, transient
	}
}

// WithLatency sets a simulated per-call latency.
func WithLatency(d time.Duration) Option { return func(v *SimulatedVenue) { v.latency = d } }

// NewSimulated builds a simulated venue with sane defaults.
func NewSimulated(name string, opts ...Option) *SimulatedVenue {
	v := &SimulatedVenue{
		name:         name,
		rng:          rand.New(rand.NewSource(1)),
		fillPrice:    domain.MustMoney("USD", 10_000), // $100.00
		partialRatio: 0.0,
		rejectRatio:  0.0,
	}
	for _, o := range opts {
		o(v)
	}
	return v
}

// Name returns the venue identifier.
func (v *SimulatedVenue) Name() string { return v.name }

// ErrTransientVenue is a retryable venue error surfaced to the resilience layer.
var ErrTransientVenue = fmt.Errorf("transient venue error")

// Route simulates submitting an order and returns an execution report.
func (v *SimulatedVenue) Route(ctx context.Context, o *domain.Order) (ports.ExecutionReport, error) {
	if v.latency > 0 {
		select {
		case <-ctx.Done():
			return ports.ExecutionReport{}, ctx.Err()
		case <-time.After(v.latency):
		}
	}
	v.mu.Lock()
	defer v.mu.Unlock()

	if v.rng.Float64() < v.transientRatio {
		return ports.ExecutionReport{}, ErrTransientVenue
	}
	if v.rng.Float64() < v.rejectRatio {
		return ports.ExecutionReport{Accepted: false, RejectCode: "VENUE_REJECTED"}, nil
	}

	price := v.fillPrice
	if o.Type() == domain.OrderTypeLimit {
		price = o.LimitPrice()
	}

	qty := o.RemainingQty()
	if v.rng.Float64() < v.partialRatio && qty > 1 {
		qty = qty/2 + 1
	}
	return ports.ExecutionReport{
		Accepted: true,
		Fills: []domain.Fill{{
			Quantity: qty,
			Price:    price,
			Venue:    v.name,
			At:       time.Now().UTC(),
		}},
	}, nil
}

// Cancel simulates a venue-side cancel acknowledgement.
func (v *SimulatedVenue) Cancel(ctx context.Context, _ *domain.Order) error {
	select {
	case <-ctx.Done():
		return ctx.Err()
	default:
		return nil
	}
}
