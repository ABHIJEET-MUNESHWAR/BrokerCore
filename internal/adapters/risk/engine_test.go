package risk

import (
	"context"
	"testing"
	"time"

	"github.com/ABHIJEET-MUNESHWAR/BrokerCore/internal/domain"
)

func limitOrder(t *testing.T, qty, priceMinor int64, sym domain.Symbol) *domain.Order {
	t.Helper()
	o, err := domain.NewOrder(domain.NewOrderParams{
		ID: "o", Account: "a", Symbol: sym, Side: domain.SideBuy,
		OrderType: domain.OrderTypeLimit, TIF: domain.TIFDay, Quantity: qty,
		LimitPrice: domain.MustMoney("USD", priceMinor), Now: time.Now().UTC(),
	})
	if err != nil {
		t.Fatal(err)
	}
	return o
}

func TestEngine_ApprovesWithinLimits(t *testing.T) {
	t.Parallel()
	e := NewEngine(DefaultRules()...)
	d, err := e.Evaluate(context.Background(), limitOrder(t, 100, 10_000, "AAPL"))
	if err != nil {
		t.Fatal(err)
	}
	if !d.Approved {
		t.Fatalf("want approved, got %+v", d)
	}
}

func TestEngine_VetoesOnMaxQuantity(t *testing.T) {
	t.Parallel()
	e := NewEngine(MaxQuantityRule{Max: 50})
	d, _ := e.Evaluate(context.Background(), limitOrder(t, 100, 10_000, "AAPL"))
	if d.Approved || d.Code != "MAX_QTY_EXCEEDED" {
		t.Fatalf("want MAX_QTY_EXCEEDED veto, got %+v", d)
	}
}

func TestEngine_VetoesOnMaxNotional(t *testing.T) {
	t.Parallel()
	e := NewEngine(MaxNotionalRule{MaxMinor: 1_000_000})
	// 100 * $100.00 = $10,000.00 = 1,000,000 minor -> at the cap, allowed.
	if d, _ := e.Evaluate(context.Background(), limitOrder(t, 100, 10_000, "AAPL")); !d.Approved {
		t.Fatalf("at-cap order should pass, got %+v", d)
	}
	// 200 * $100.00 exceeds the cap.
	if d, _ := e.Evaluate(context.Background(), limitOrder(t, 200, 10_000, "AAPL")); d.Approved {
		t.Fatalf("over-cap order should be vetoed")
	}
}

func TestEngine_VetoesRestrictedSymbol(t *testing.T) {
	t.Parallel()
	e := NewEngine(RestrictedSymbolRule{Denied: map[domain.Symbol]struct{}{"GME": {}}})
	d, _ := e.Evaluate(context.Background(), limitOrder(t, 1, 10_000, "GME"))
	if d.Approved || d.Code != "SYMBOL_RESTRICTED" {
		t.Fatalf("want SYMBOL_RESTRICTED, got %+v", d)
	}
}

func TestEngine_FirstVetoWins(t *testing.T) {
	t.Parallel()
	// Order matters: quantity rule vetoes before notional is evaluated.
	e := NewEngine(
		MaxQuantityRule{Max: 10},
		MaxNotionalRule{MaxMinor: 1},
	)
	d, _ := e.Evaluate(context.Background(), limitOrder(t, 100, 10_000, "AAPL"))
	if d.Code != "MAX_QTY_EXCEEDED" {
		t.Fatalf("want first rule to win, got %s", d.Code)
	}
}

func TestEngine_ContextCancellation(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	e := NewEngine(DefaultRules()...)
	if _, err := e.Evaluate(ctx, limitOrder(t, 1, 1, "AAPL")); err == nil {
		t.Fatalf("want context error")
	}
}
