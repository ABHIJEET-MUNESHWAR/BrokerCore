package domain

import (
	"testing"
	"time"
)

func TestEnumStringers(t *testing.T) {
	t.Parallel()
	if SideBuy.String() != "BUY" || SideSell.String() != "SELL" || Side(0).String() != "UNKNOWN" {
		t.Fatal("side stringer")
	}
	if OrderTypeMarket.String() != "MARKET" || OrderTypeLimit.String() != "LIMIT" || OrderType(0).String() != "UNKNOWN" {
		t.Fatal("type stringer")
	}
	if TIFDay.String() != "DAY" || TIFGoodTillCancel.String() != "GTC" ||
		TIFImmediateOrCancel.String() != "IOC" || TIFFillOrKill.String() != "FOK" || TimeInForce(0).String() != "UNKNOWN" {
		t.Fatal("tif stringer")
	}
	if StatePending.String() != "PENDING" || StateSettled.String() != "SETTLED" || OrderState(0).String() != "UNKNOWN" {
		t.Fatal("state stringer")
	}
}

func TestOrderStateIsTerminal(t *testing.T) {
	t.Parallel()
	terminal := []OrderState{StateCancelled, StateRejected, StateSettled}
	for _, s := range terminal {
		if !s.IsTerminal() {
			t.Fatalf("%s should be terminal", s)
		}
	}
	nonTerminal := []OrderState{StatePending, StateAccepted, StateRouted, StatePartiallyFilled, StateFilled}
	for _, s := range nonTerminal {
		if s.IsTerminal() {
			t.Fatalf("%s should not be terminal", s)
		}
	}
}

func TestNewEventForState(t *testing.T) {
	t.Parallel()
	o := newTestOrder(t, 100, OrderTypeMarket)
	now := time.Unix(2000, 0).UTC()
	_ = o.Accept(now)
	e := NewEventForState(o, 0, Money{}, now)
	if e.Type != EventOrderAccepted || e.OrderID != o.ID() || e.State != StateAccepted {
		t.Fatalf("unexpected event: %+v", e)
	}

	_ = o.Route("SIM", now)
	_ = o.ApplyFill(Fill{Quantity: 100, Price: MustMoney("USD", 10_000), Venue: "SIM", At: now}, now)
	filled := NewEventForState(o, 100, MustMoney("USD", 10_000), now)
	if filled.Type != EventOrderFilled || filled.LastQty != 100 {
		t.Fatalf("unexpected fill event: %+v", filled)
	}
}

func TestCurrencyValidate(t *testing.T) {
	t.Parallel()
	if err := CurrencyCode("USD").Validate(); err != nil {
		t.Fatal(err)
	}
	for _, bad := range []CurrencyCode{"US", "USDX", "us1", ""} {
		if err := bad.Validate(); err == nil {
			t.Fatalf("currency %q should be invalid", bad)
		}
	}
}
