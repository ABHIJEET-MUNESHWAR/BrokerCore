// Package sys provides small infrastructure adapters for time and identity that
// keep the domain deterministic and testable.
package sys

import (
	"time"

	"github.com/ABHIJEET-MUNESHWAR/BrokerCore/internal/domain"
	"github.com/ABHIJEET-MUNESHWAR/BrokerCore/internal/ports"
	"github.com/google/uuid"
)

// SystemClock returns real UTC wall-clock time.
type SystemClock struct{}

var _ ports.Clock = SystemClock{}

// Now returns the current UTC time.
func (SystemClock) Now() time.Time { return time.Now().UTC() }

// FixedClock returns a constant time; used to make tests deterministic.
type FixedClock struct{ T time.Time }

var _ ports.Clock = (*FixedClock)(nil)

// Now returns the fixed time.
func (c *FixedClock) Now() time.Time { return c.T }

// Advance moves the fixed clock forward and returns the new time.
func (c *FixedClock) Advance(d time.Duration) time.Time {
	c.T = c.T.Add(d)
	return c.T
}

// UUIDGenerator issues time-ordered, unique order IDs prefixed for readability.
type UUIDGenerator struct{ Prefix string }

var _ ports.IDGenerator = (*UUIDGenerator)(nil)

// NewOrderID returns a new unique order identifier.
func (g *UUIDGenerator) NewOrderID() domain.OrderID {
	prefix := g.Prefix
	if prefix == "" {
		prefix = "ord"
	}
	return domain.OrderID(prefix + "_" + uuid.NewString())
}
