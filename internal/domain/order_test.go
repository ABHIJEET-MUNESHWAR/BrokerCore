package domain

import (
	"errors"
	"testing"
	"time"
)

func newTestOrder(t *testing.T, qty int64, typ OrderType) *Order {
	t.Helper()
	p := NewOrderParams{
		ID:        "ord_1",
		ClientID:  "client_1",
		Account:   "acct_1",
		Symbol:    "AAPL",
		Side:      SideBuy,
		OrderType: typ,
		TIF:       TIFDay,
		Quantity:  qty,
		Now:       time.Unix(1000, 0).UTC(),
	}
	if typ == OrderTypeLimit {
		p.LimitPrice = MustMoney("USD", 10_000)
	}
	o, err := NewOrder(p)
	if err != nil {
		t.Fatalf("NewOrder: %v", err)
	}
	return o
}

func TestNewOrder_Validation(t *testing.T) {
	t.Parallel()
	base := func() NewOrderParams {
		return NewOrderParams{
			ID: "o", Account: "a", Symbol: "AAPL", Side: SideBuy,
			OrderType: OrderTypeMarket, TIF: TIFDay, Quantity: 10,
		}
	}
	tests := []struct {
		name   string
		mutate func(*NewOrderParams)
	}{
		{"empty id", func(p *NewOrderParams) { p.ID = "" }},
		{"empty account", func(p *NewOrderParams) { p.Account = "" }},
		{"bad symbol", func(p *NewOrderParams) { p.Symbol = "" }},
		{"bad side", func(p *NewOrderParams) { p.Side = 0 }},
		{"bad type", func(p *NewOrderParams) { p.OrderType = 0 }},
		{"bad tif", func(p *NewOrderParams) { p.TIF = 0 }},
		{"zero qty", func(p *NewOrderParams) { p.Quantity = 0 }},
		{"negative qty", func(p *NewOrderParams) { p.Quantity = -5 }},
		{"limit without price", func(p *NewOrderParams) { p.OrderType = OrderTypeLimit }},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			p := base()
			tc.mutate(&p)
			if _, err := NewOrder(p); !errors.Is(err, ErrInvalidOrder) {
				t.Fatalf("want ErrInvalidOrder, got %v", err)
			}
		})
	}
}

func TestOrder_HappyPath_FullFill(t *testing.T) {
	t.Parallel()
	o := newTestOrder(t, 100, OrderTypeMarket)
	now := time.Unix(2000, 0).UTC()

	mustNoErr(t, o.Accept(now))
	if o.State() != StateAccepted {
		t.Fatalf("want accepted, got %s", o.State())
	}
	mustNoErr(t, o.Route("SIM", now))
	if o.State() != StateRouted {
		t.Fatalf("want routed, got %s", o.State())
	}
	mustNoErr(t, o.ApplyFill(Fill{Quantity: 100, Price: MustMoney("USD", 10_050), Venue: "SIM", At: now}, now))
	if o.State() != StateFilled {
		t.Fatalf("want filled, got %s", o.State())
	}
	if o.FilledQty() != 100 {
		t.Fatalf("want 100 filled, got %d", o.FilledQty())
	}
	if o.AvgFillPrice().Minor() != 10_050 {
		t.Fatalf("want avg 10050, got %d", o.AvgFillPrice().Minor())
	}
	mustNoErr(t, o.Settle(now))
	if !o.State().IsTerminal() {
		t.Fatalf("settled should be terminal")
	}
}

func TestOrder_PartialFills_VWAP(t *testing.T) {
	t.Parallel()
	o := newTestOrder(t, 100, OrderTypeMarket)
	now := time.Unix(2000, 0).UTC()
	mustNoErr(t, o.Accept(now))
	mustNoErr(t, o.Route("SIM", now))

	mustNoErr(t, o.ApplyFill(Fill{Quantity: 40, Price: MustMoney("USD", 10_000), Venue: "SIM", At: now}, now))
	if o.State() != StatePartiallyFilled {
		t.Fatalf("want partially filled, got %s", o.State())
	}
	mustNoErr(t, o.ApplyFill(Fill{Quantity: 60, Price: MustMoney("USD", 10_100), Venue: "SIM", At: now}, now))
	if o.State() != StateFilled {
		t.Fatalf("want filled, got %s", o.State())
	}
	// VWAP = (40*10000 + 60*10100) / 100 = (400000 + 606000)/100 = 10060
	if got := o.AvgFillPrice().Minor(); got != 10_060 {
		t.Fatalf("want VWAP 10060, got %d", got)
	}
}

func TestOrder_Overfill_Rejected(t *testing.T) {
	t.Parallel()
	o := newTestOrder(t, 100, OrderTypeMarket)
	now := time.Unix(2000, 0).UTC()
	mustNoErr(t, o.Accept(now))
	mustNoErr(t, o.Route("SIM", now))
	err := o.ApplyFill(Fill{Quantity: 101, Price: MustMoney("USD", 10_000), Venue: "SIM", At: now}, now)
	if !errors.Is(err, ErrOverfill) {
		t.Fatalf("want ErrOverfill, got %v", err)
	}
}

func TestOrder_InvalidTransitions(t *testing.T) {
	t.Parallel()
	o := newTestOrder(t, 100, OrderTypeMarket)
	now := time.Unix(2000, 0).UTC()
	// Cannot route before accept.
	if err := o.Route("SIM", now); !errors.Is(err, ErrInvalidTransition) {
		t.Fatalf("want invalid transition, got %v", err)
	}
	// Cannot fill before route.
	mustNoErr(t, o.Accept(now))
	if err := o.ApplyFill(Fill{Quantity: 1, Price: MustMoney("USD", 1), Venue: "SIM", At: now}, now); !errors.Is(err, ErrInvalidTransition) {
		t.Fatalf("want invalid transition on fill, got %v", err)
	}
}

func TestOrder_TerminalStateRejectsTransitions(t *testing.T) {
	t.Parallel()
	o := newTestOrder(t, 10, OrderTypeMarket)
	now := time.Unix(2000, 0).UTC()
	mustNoErr(t, o.Accept(now))
	mustNoErr(t, o.Cancel(now))
	if err := o.Route("SIM", now); !errors.Is(err, ErrTerminalState) {
		t.Fatalf("want terminal state error, got %v", err)
	}
}

func TestOrder_RejectCapturesCode(t *testing.T) {
	t.Parallel()
	o := newTestOrder(t, 10, OrderTypeMarket)
	now := time.Unix(2000, 0).UTC()
	mustNoErr(t, o.Reject("RISK_VETO", now))
	if o.State() != StateRejected {
		t.Fatalf("want rejected, got %s", o.State())
	}
	if o.RejectCode() != "RISK_VETO" {
		t.Fatalf("want RISK_VETO, got %s", o.RejectCode())
	}
}

func TestOrder_VersionIncrements(t *testing.T) {
	t.Parallel()
	o := newTestOrder(t, 10, OrderTypeMarket)
	now := time.Unix(2000, 0).UTC()
	v0 := o.Version()
	mustNoErr(t, o.Accept(now))
	if o.Version() != v0+1 {
		t.Fatalf("version should increment on transition")
	}
}

func TestOrder_SnapshotRoundTrip(t *testing.T) {
	t.Parallel()
	o := newTestOrder(t, 100, OrderTypeLimit)
	now := time.Unix(2000, 0).UTC()
	mustNoErr(t, o.Accept(now))
	mustNoErr(t, o.Route("SIM", now))
	mustNoErr(t, o.ApplyFill(Fill{Quantity: 50, Price: MustMoney("USD", 10_000), Venue: "SIM", At: now}, now))

	restored := RestoreFromSnapshot(o.Snapshot())
	if restored.State() != o.State() || restored.FilledQty() != o.FilledQty() {
		t.Fatalf("snapshot round trip mismatch")
	}
	// Continue filling the restored order to prove VWAP numerator was rebuilt.
	mustNoErr(t, restored.ApplyFill(Fill{Quantity: 50, Price: MustMoney("USD", 10_200), Venue: "SIM", At: now}, now))
	if got := restored.AvgFillPrice().Minor(); got != 10_100 {
		t.Fatalf("want VWAP 10100 after restore, got %d", got)
	}
}

func TestSymbol_Validate(t *testing.T) {
	t.Parallel()
	valid := []Symbol{"AAPL", "BRK.B", "SPY", "TSM-N"}
	for _, s := range valid {
		if err := s.Validate(); err != nil {
			t.Fatalf("symbol %q should be valid: %v", s, err)
		}
	}
	invalid := []Symbol{"", "toolongsymbol1", "ab cd", "low"}
	for _, s := range invalid {
		if err := s.Validate(); err == nil {
			t.Fatalf("symbol %q should be invalid", s)
		}
	}
}

func mustNoErr(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
}
