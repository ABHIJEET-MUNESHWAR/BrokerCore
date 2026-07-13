// Package ai provides the generative/agentic-AI advisor adapters. The default
// MockAdvisor is fully deterministic so the system compiles, runs, and tests
// without any external model or API key, while HTTPAdvisor shows how a hosted
// LLM plugs into the same port. This satisfies "use GenAI wherever possible"
// without coupling the core to a specific vendor.
package ai

import (
	"context"
	"fmt"
	"strings"

	"github.com/ABHIJEET-MUNESHWAR/BrokerCore/internal/domain"
	"github.com/ABHIJEET-MUNESHWAR/BrokerCore/internal/ports"
)

// MockAdvisor is a deterministic, rules-based stand-in for an LLM. It produces a
// plausible operator-facing narrative from the order snapshot and signal.
type MockAdvisor struct{}

var _ ports.AIAdvisor = (*MockAdvisor)(nil)

// NewMockAdvisor builds a deterministic advisor.
func NewMockAdvisor() *MockAdvisor { return &MockAdvisor{} }

// ExplainRejection synthesises a concise explanation and recommended action.
func (m *MockAdvisor) ExplainRejection(_ context.Context, snap domain.Snapshot, signal string) (ports.AIInsight, error) {
	var b strings.Builder
	fmt.Fprintf(&b, "Order %s (%s %d %s) reached state %s.",
		snap.ID, snap.Side, snap.Quantity, snap.Symbol, snap.State)

	rec := "No action required."
	conf := 0.6
	switch {
	case strings.Contains(signal, "MAX_QTY"):
		rec = "Split the parent order into child slices below the per-order quantity limit and resubmit."
		conf = 0.9
	case strings.Contains(signal, "NOTIONAL"):
		rec = "Reduce order size or route as a limit order within the notional cap; consider a working algo."
		conf = 0.88
	case strings.Contains(signal, "RESTRICTED"):
		rec = "Instrument is restricted in this jurisdiction; confirm eligibility with Compliance before retrying."
		conf = 0.95
	case strings.Contains(signal, "VENUE"):
		rec = "Venue rejected or was unavailable; re-route to a backup venue or retry after the circuit breaker resets."
		conf = 0.8
	}
	return ports.AIInsight{
		Summary:        b.String() + " Signal: " + signal + ".",
		Recommendation: rec,
		Confidence:     conf,
		Model:          "brokercore-mock-advisor/v1",
	}, nil
}
