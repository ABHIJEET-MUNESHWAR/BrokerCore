// Package risk implements the pre-trade risk engine. It uses the Strategy +
// Chain-of-Responsibility patterns: a pipeline of independent Rule values is
// evaluated in order, and the first veto rejects the order. New controls are
// added by appending a rule — the engine is closed for modification, open for
// extension (OCP).
package risk

import (
	"context"

	"github.com/ABHIJEET-MUNESHWAR/BrokerCore/internal/domain"
	"github.com/ABHIJEET-MUNESHWAR/BrokerCore/internal/ports"
)

// Rule is a single pre-trade control. It returns approved=false with a code and
// reason to veto an order, or approved=true to pass it to the next rule.
type Rule interface {
	Name() string
	Check(ctx context.Context, o *domain.Order) (approved bool, code, reason string)
}

// Engine evaluates a pipeline of rules.
type Engine struct {
	rules []Rule
}

var _ ports.RiskEngine = (*Engine)(nil)

// NewEngine builds a risk engine from an ordered rule pipeline.
func NewEngine(rules ...Rule) *Engine { return &Engine{rules: rules} }

// Evaluate runs each rule until one vetoes or all pass.
func (e *Engine) Evaluate(ctx context.Context, o *domain.Order) (ports.RiskDecision, error) {
	for _, r := range e.rules {
		if err := ctx.Err(); err != nil {
			return ports.RiskDecision{}, err
		}
		ok, code, reason := r.Check(ctx, o)
		if !ok {
			return ports.RiskDecision{Approved: false, Code: code, Reason: reason}, nil
		}
	}
	return ports.RiskDecision{Approved: true}, nil
}

// MaxQuantityRule vetoes orders whose quantity exceeds a ceiling.
type MaxQuantityRule struct{ Max int64 }

func (r MaxQuantityRule) Name() string { return "max_quantity" }
func (r MaxQuantityRule) Check(_ context.Context, o *domain.Order) (bool, string, string) {
	if o.Quantity() > r.Max {
		return false, "MAX_QTY_EXCEEDED", "order quantity exceeds per-order limit"
	}
	return true, "", ""
}

// MaxNotionalRule vetoes limit orders whose notional (price*qty) exceeds a cap.
// Market orders (no price) are passed through; notional is enforced post-fill.
type MaxNotionalRule struct{ MaxMinor int64 }

func (r MaxNotionalRule) Name() string { return "max_notional" }
func (r MaxNotionalRule) Check(_ context.Context, o *domain.Order) (bool, string, string) {
	if o.Type() != domain.OrderTypeLimit {
		return true, "", ""
	}
	notional, err := o.LimitPrice().MulInt(o.Quantity())
	if err != nil {
		return false, "NOTIONAL_OVERFLOW", "order notional overflows"
	}
	if notional.Minor() > r.MaxMinor {
		return false, "MAX_NOTIONAL_EXCEEDED", "order notional exceeds limit"
	}
	return true, "", ""
}

// RestrictedSymbolRule vetoes orders on a configurable deny-list (e.g. halted or
// jurisdiction-restricted instruments). The set is O(1) lookup.
type RestrictedSymbolRule struct{ Denied map[domain.Symbol]struct{} }

func (r RestrictedSymbolRule) Name() string { return "restricted_symbol" }
func (r RestrictedSymbolRule) Check(_ context.Context, o *domain.Order) (bool, string, string) {
	if _, blocked := r.Denied[o.Symbol()]; blocked {
		return false, "SYMBOL_RESTRICTED", "instrument is restricted for trading"
	}
	return true, "", ""
}

// DefaultRules returns a conservative default pipeline suitable for demos/tests.
func DefaultRules() []Rule {
	return []Rule{
		MaxQuantityRule{Max: 1_000_000},
		MaxNotionalRule{MaxMinor: 5_000_000_000}, // $50,000,000.00
		RestrictedSymbolRule{Denied: map[domain.Symbol]struct{}{}},
	}
}
