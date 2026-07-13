package venue

import (
	"context"
	"testing"
	"time"

	"github.com/ABHIJEET-MUNESHWAR/BrokerCore/internal/domain"
)

func routableOrder(t *testing.T, qty int64) *domain.Order {
	t.Helper()
	o, err := domain.NewOrder(domain.NewOrderParams{
		ID: "o", Account: "a", Symbol: "AAPL", Side: domain.SideBuy,
		OrderType: domain.OrderTypeMarket, TIF: domain.TIFDay, Quantity: qty,
		Now: time.Now().UTC(),
	})
	if err != nil {
		t.Fatal(err)
	}
	_ = o.Accept(time.Now().UTC())
	return o
}

func TestSimulatedVenue_FullFill(t *testing.T) {
	t.Parallel()
	v := NewSimulated("SIM", WithSeed(1), WithFillPrice(domain.MustMoney("USD", 10_000)))
	rep, err := v.Route(context.Background(), routableOrder(t, 100))
	if err != nil {
		t.Fatal(err)
	}
	if !rep.Accepted || len(rep.Fills) != 1 || rep.Fills[0].Quantity != 100 {
		t.Fatalf("want full fill, got %+v", rep)
	}
}

func TestSimulatedVenue_Reject(t *testing.T) {
	t.Parallel()
	v := NewSimulated("SIM", WithSeed(1), WithBehaviour(0, 1.0, 0))
	rep, err := v.Route(context.Background(), routableOrder(t, 100))
	if err != nil {
		t.Fatal(err)
	}
	if rep.Accepted {
		t.Fatalf("want rejection")
	}
}

func TestSimulatedVenue_Transient(t *testing.T) {
	t.Parallel()
	v := NewSimulated("SIM", WithSeed(1), WithBehaviour(0, 0, 1.0))
	if _, err := v.Route(context.Background(), routableOrder(t, 100)); err != ErrTransientVenue {
		t.Fatalf("want transient error, got %v", err)
	}
}

func TestSimulatedVenue_ContextCancelledDuringLatency(t *testing.T) {
	t.Parallel()
	v := NewSimulated("SIM", WithSeed(1), WithLatency(50*time.Millisecond))
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := v.Route(ctx, routableOrder(t, 100)); err == nil {
		t.Fatalf("want context error")
	}
}

func TestSimulatedVenue_NameAndCancel(t *testing.T) {
	t.Parallel()
	v := NewSimulated("SIM-X")
	if v.Name() != "SIM-X" {
		t.Fatalf("want SIM-X, got %s", v.Name())
	}
	if err := v.Cancel(context.Background(), routableOrder(t, 1)); err != nil {
		t.Fatal(err)
	}
}
