package grpcapi_test

import (
	"context"
	"net"
	"testing"

	brokerv1 "github.com/ABHIJEET-MUNESHWAR/BrokerCore/gen/broker/v1"
	"github.com/ABHIJEET-MUNESHWAR/BrokerCore/internal/adapters/ai"
	"github.com/ABHIJEET-MUNESHWAR/BrokerCore/internal/adapters/events"
	"github.com/ABHIJEET-MUNESHWAR/BrokerCore/internal/adapters/grpcapi"
	"github.com/ABHIJEET-MUNESHWAR/BrokerCore/internal/adapters/risk"
	"github.com/ABHIJEET-MUNESHWAR/BrokerCore/internal/adapters/store"
	"github.com/ABHIJEET-MUNESHWAR/BrokerCore/internal/adapters/sys"
	"github.com/ABHIJEET-MUNESHWAR/BrokerCore/internal/adapters/venue"
	"github.com/ABHIJEET-MUNESHWAR/BrokerCore/internal/app"
	"github.com/ABHIJEET-MUNESHWAR/BrokerCore/internal/domain"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/status"
	"google.golang.org/grpc/test/bufconn"
)

// dialer wires an in-process gRPC server over bufconn for hermetic testing.
func newClient(t *testing.T, rules []risk.Rule) brokerv1.OrderServiceClient {
	t.Helper()
	lis := bufconn.Listen(1 << 20)
	bus := events.NewInMemoryBus(64)
	svc := app.NewOrderService(app.Deps{
		Repo:      store.NewShardedOrderRepository(4),
		Venue:     venue.NewSimulated("SIM", venue.WithSeed(1), venue.WithFillPrice(domain.MustMoney("USD", 10_000))),
		Publisher: bus,
		Risk:      risk.NewEngine(rules...),
		AI:        ai.NewMockAdvisor(),
		Clock:     sys.SystemClock{},
		IDs:       &sys.UUIDGenerator{Prefix: "ord"},
		AIEnabled: true,
	})
	srv := grpc.NewServer()
	brokerv1.RegisterOrderServiceServer(srv, grpcapi.NewServer(svc))
	go func() { _ = srv.Serve(lis) }()

	conn, err := grpc.NewClient("passthrough:///bufnet",
		grpc.WithContextDialer(func(ctx context.Context, _ string) (net.Conn, error) { return lis.DialContext(ctx) }),
		grpc.WithTransportCredentials(insecure.NewCredentials()),
	)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = conn.Close()
		srv.Stop()
		bus.Close()
	})
	return brokerv1.NewOrderServiceClient(conn)
}

func TestGRPC_PlaceAndGet(t *testing.T) {
	t.Parallel()
	c := newClient(t, risk.DefaultRules())
	resp, err := c.PlaceOrder(context.Background(), &brokerv1.PlaceOrderRequest{
		AccountId: "acct-1", Symbol: "AAPL", Side: brokerv1.Side_SIDE_BUY,
		Type: brokerv1.OrderType_ORDER_TYPE_MARKET, TimeInForce: brokerv1.TimeInForce_TIME_IN_FORCE_DAY,
		Quantity: 100,
	})
	if err != nil {
		t.Fatal(err)
	}
	if resp.Order.State != brokerv1.OrderState_ORDER_STATE_FILLED {
		t.Fatalf("want FILLED, got %s", resp.Order.State)
	}

	got, err := c.GetOrder(context.Background(), &brokerv1.GetOrderRequest{Id: resp.Order.Id})
	if err != nil {
		t.Fatal(err)
	}
	if got.Order.Id != resp.Order.Id {
		t.Fatalf("get mismatch")
	}
}

func TestGRPC_RiskRejectionCarriesInsight(t *testing.T) {
	t.Parallel()
	c := newClient(t, []risk.Rule{risk.MaxQuantityRule{Max: 10}})
	resp, err := c.PlaceOrder(context.Background(), &brokerv1.PlaceOrderRequest{
		AccountId: "acct-1", Symbol: "AAPL", Side: brokerv1.Side_SIDE_BUY,
		Type: brokerv1.OrderType_ORDER_TYPE_MARKET, TimeInForce: brokerv1.TimeInForce_TIME_IN_FORCE_DAY,
		Quantity: 100,
	})
	if err != nil {
		t.Fatal(err)
	}
	if resp.Order.State != brokerv1.OrderState_ORDER_STATE_REJECTED {
		t.Fatalf("want REJECTED, got %s", resp.Order.State)
	}
	if resp.Insight == nil || resp.Insight.Recommendation == "" {
		t.Fatalf("want AI insight on rejection")
	}
}

func TestGRPC_GetNotFound(t *testing.T) {
	t.Parallel()
	c := newClient(t, risk.DefaultRules())
	_, err := c.GetOrder(context.Background(), &brokerv1.GetOrderRequest{Id: "missing"})
	if status.Code(err) != codes.NotFound {
		t.Fatalf("want NotFound, got %v", err)
	}
}

func TestGRPC_ListOrders(t *testing.T) {
	t.Parallel()
	c := newClient(t, risk.DefaultRules())
	for i := 0; i < 3; i++ {
		_, err := c.PlaceOrder(context.Background(), &brokerv1.PlaceOrderRequest{
			AccountId: "acct-list", Symbol: "AAPL", Side: brokerv1.Side_SIDE_BUY,
			Type: brokerv1.OrderType_ORDER_TYPE_MARKET, TimeInForce: brokerv1.TimeInForce_TIME_IN_FORCE_DAY, Quantity: 10,
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	resp, err := c.ListOrders(context.Background(), &brokerv1.ListOrdersRequest{AccountId: "acct-list", Limit: 10})
	if err != nil {
		t.Fatal(err)
	}
	if len(resp.Orders) != 3 {
		t.Fatalf("want 3 orders, got %d", len(resp.Orders))
	}
}

func TestGRPC_InvalidArgument(t *testing.T) {
	t.Parallel()
	c := newClient(t, risk.DefaultRules())
	_, err := c.PlaceOrder(context.Background(), &brokerv1.PlaceOrderRequest{
		AccountId: "acct-1", Symbol: "AAPL", Side: brokerv1.Side_SIDE_BUY,
		Type: brokerv1.OrderType_ORDER_TYPE_MARKET, TimeInForce: brokerv1.TimeInForce_TIME_IN_FORCE_DAY,
		Quantity: -5,
	})
	if status.Code(err) != codes.InvalidArgument {
		t.Fatalf("want InvalidArgument, got %v", err)
	}
}
