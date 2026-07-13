package app_test

import (
	"context"
	"testing"

	"github.com/ABHIJEET-MUNESHWAR/BrokerCore/internal/adapters/ai"
	"github.com/ABHIJEET-MUNESHWAR/BrokerCore/internal/adapters/events"
	"github.com/ABHIJEET-MUNESHWAR/BrokerCore/internal/adapters/risk"
	"github.com/ABHIJEET-MUNESHWAR/BrokerCore/internal/adapters/store"
	"github.com/ABHIJEET-MUNESHWAR/BrokerCore/internal/adapters/sys"
	"github.com/ABHIJEET-MUNESHWAR/BrokerCore/internal/adapters/venue"
	"github.com/ABHIJEET-MUNESHWAR/BrokerCore/internal/app"
	"github.com/ABHIJEET-MUNESHWAR/BrokerCore/internal/domain"
)

// BenchmarkPlaceOrder measures end-to-end order-placement throughput through the
// full lifecycle (validate → persist → risk → route → fill → publish). The
// simulated venue has zero latency so the benchmark isolates in-process cost.
//
// Complexity: O(1) per placement across all stages (hash-sharded store lookups,
// a fixed-length risk pipeline, and a single-fill route), so throughput scales
// linearly with cores under the sharded lock design.
func BenchmarkPlaceOrder(b *testing.B) {
	bus := events.NewInMemoryBus(4096)
	defer bus.Close()
	svc := app.NewOrderService(app.Deps{
		Repo:      store.NewShardedOrderRepository(64),
		Venue:     venue.NewSimulated("SIM", venue.WithSeed(1), venue.WithFillPrice(domain.MustMoney("USD", 10_000))),
		Publisher: bus,
		Risk:      risk.NewEngine(risk.DefaultRules()...),
		AI:        ai.NewMockAdvisor(),
		Clock:     sys.SystemClock{},
		IDs:       &sys.UUIDGenerator{Prefix: "ord"},
		AIEnabled: false,
	})
	cmd := app.PlaceOrderCommand{
		Account: "acct-bench", Symbol: "AAPL", Side: domain.SideBuy,
		Type: domain.OrderTypeMarket, TIF: domain.TIFDay, Quantity: 100,
	}
	ctx := context.Background()
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if _, err := svc.PlaceOrder(ctx, cmd); err != nil {
			b.Fatal(err)
		}
	}
}

// BenchmarkPlaceOrderParallel measures concurrent placement to validate that the
// sharded store scales across goroutines without lock contention collapse.
func BenchmarkPlaceOrderParallel(b *testing.B) {
	bus := events.NewInMemoryBus(4096)
	defer bus.Close()
	svc := app.NewOrderService(app.Deps{
		Repo:      store.NewShardedOrderRepository(256),
		Venue:     venue.NewSimulated("SIM", venue.WithSeed(1), venue.WithFillPrice(domain.MustMoney("USD", 10_000))),
		Publisher: bus,
		Risk:      risk.NewEngine(risk.DefaultRules()...),
		AI:        ai.NewMockAdvisor(),
		Clock:     sys.SystemClock{},
		IDs:       &sys.UUIDGenerator{Prefix: "ord"},
		AIEnabled: false,
	})
	cmd := app.PlaceOrderCommand{
		Account: "acct-bench", Symbol: "AAPL", Side: domain.SideBuy,
		Type: domain.OrderTypeMarket, TIF: domain.TIFDay, Quantity: 100,
	}
	ctx := context.Background()
	b.ReportAllocs()
	b.ResetTimer()
	b.RunParallel(func(pb *testing.PB) {
		for pb.Next() {
			if _, err := svc.PlaceOrder(ctx, cmd); err != nil {
				b.Fatal(err)
			}
		}
	})
}
