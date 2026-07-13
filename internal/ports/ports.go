// Package ports declares the interfaces (hexagonal "ports") that the application
// core depends on. Concrete adapters (in-memory store, mock venue, AI client)
// implement these, so the domain and use-case layers never import an I/O
// framework. Dependencies point inward.
package ports

import (
	"context"
	"time"

	"github.com/ABHIJEET-MUNESHWAR/BrokerCore/internal/domain"
)

// OrderRepository persists and retrieves order aggregates. Implementations must
// be safe for concurrent use and enforce optimistic concurrency via version.
type OrderRepository interface {
	// Save inserts a new order. It returns ErrDuplicate if the ID already exists.
	Save(ctx context.Context, o *domain.Order) error
	// Update persists a mutated order using expectedVersion for optimistic
	// concurrency; a mismatch returns ErrVersionConflict.
	Update(ctx context.Context, o *domain.Order, expectedVersion uint64) error
	// Get returns the order by ID or ErrNotFound.
	Get(ctx context.Context, id domain.OrderID) (*domain.Order, error)
	// FindByClientID resolves a caller idempotency key to an existing order.
	// It returns ErrNotFound when no such order exists.
	FindByClientID(ctx context.Context, acct domain.AccountID, clientID domain.ClientOrderID) (*domain.Order, error)
	// ListByAccount returns a page of orders for an account, newest first.
	ListByAccount(ctx context.Context, acct domain.AccountID, limit, offset int) ([]*domain.Order, error)
}

// ExecutionReport is a venue's response describing fills for a routed order.
type ExecutionReport struct {
	Accepted   bool
	RejectCode string
	Fills      []domain.Fill
}

// ExecutionVenue is the outbound port to an execution venue or broker-dealer
// vendor. Real adapters wrap a gRPC/FIX client; the bundled adapter simulates it.
type ExecutionVenue interface {
	// Name identifies the venue for routing and observability.
	Name() string
	// Route submits an accepted order to the venue and returns its execution report.
	Route(ctx context.Context, o *domain.Order) (ExecutionReport, error)
	// Cancel requests cancellation of a working order at the venue.
	Cancel(ctx context.Context, o *domain.Order) error
}

// EventPublisher publishes domain events to the rest of the platform. It backs
// the event-driven integration with ClearLedger and RegGate.
type EventPublisher interface {
	Publish(ctx context.Context, events ...domain.OrderEvent) error
}

// RiskDecision is the outcome of a pre-trade risk evaluation.
type RiskDecision struct {
	Approved bool
	Code     string
	Reason   string
}

// RiskEngine performs synchronous pre-trade risk checks before an order is routed.
type RiskEngine interface {
	Evaluate(ctx context.Context, o *domain.Order) (RiskDecision, error)
}

// AIAdvisor is the port to a generative/agentic AI provider. It produces a
// human-readable narrative for anomalous or rejected orders. The interface is
// intentionally minimal so a deterministic mock, a local model, or a hosted LLM
// are drop-in interchangeable.
type AIAdvisor interface {
	// ExplainRejection returns a concise operator-facing explanation and an
	// optional recommended action for a rejected/anomalous order.
	ExplainRejection(ctx context.Context, snap domain.Snapshot, signal string) (AIInsight, error)
}

// AIInsight is the structured output of the AI advisor.
type AIInsight struct {
	Summary        string
	Recommendation string
	Confidence     float64
	Model          string
}

// Clock abstracts time to make the domain deterministically testable.
type Clock interface {
	Now() time.Time
}

// IDGenerator produces unique order identifiers.
type IDGenerator interface {
	NewOrderID() domain.OrderID
}
