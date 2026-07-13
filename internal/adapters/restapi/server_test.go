package restapi_test

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/ABHIJEET-MUNESHWAR/BrokerCore/internal/adapters/ai"
	"github.com/ABHIJEET-MUNESHWAR/BrokerCore/internal/adapters/events"
	"github.com/ABHIJEET-MUNESHWAR/BrokerCore/internal/adapters/restapi"
	"github.com/ABHIJEET-MUNESHWAR/BrokerCore/internal/adapters/risk"
	"github.com/ABHIJEET-MUNESHWAR/BrokerCore/internal/adapters/store"
	"github.com/ABHIJEET-MUNESHWAR/BrokerCore/internal/adapters/sys"
	"github.com/ABHIJEET-MUNESHWAR/BrokerCore/internal/adapters/venue"
	"github.com/ABHIJEET-MUNESHWAR/BrokerCore/internal/app"
	"github.com/ABHIJEET-MUNESHWAR/BrokerCore/internal/domain"
)

func newTestServer(t *testing.T) *httptest.Server {
	t.Helper()
	bus := events.NewInMemoryBus(64)
	t.Cleanup(bus.Close)
	svc := app.NewOrderService(app.Deps{
		Repo:      store.NewShardedOrderRepository(4),
		Venue:     venue.NewSimulated("SIM", venue.WithSeed(1), venue.WithFillPrice(domain.MustMoney("USD", 10_000))),
		Publisher: bus,
		Risk:      risk.NewEngine(risk.DefaultRules()...),
		AI:        ai.NewMockAdvisor(),
		Clock:     sys.SystemClock{},
		IDs:       &sys.UUIDGenerator{Prefix: "ord"},
		AIEnabled: true,
	})
	h := restapi.NewServer(svc, restapi.Config{RatePerSecond: 1000, Burst: 1000}).Handler()
	srv := httptest.NewServer(h)
	t.Cleanup(srv.Close)
	return srv
}

func placeJSON(qty int64) []byte {
	body := map[string]any{
		"account_id": "acct-1", "symbol": "AAPL", "side": "BUY",
		"type": "MARKET", "time_in_force": "DAY", "quantity": qty,
	}
	b, _ := json.Marshal(body)
	return b
}

func TestREST_PlaceGetListSettleFlow(t *testing.T) {
	t.Parallel()
	srv := newTestServer(t)
	client := srv.Client()

	// Place.
	resp, err := client.Post(srv.URL+"/v1/orders", "application/json", bytes.NewReader(placeJSON(100)))
	if err != nil {
		t.Fatal(err)
	}
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("place: want 201, got %d", resp.StatusCode)
	}
	var placed struct {
		Order map[string]any `json:"order"`
	}
	_ = json.NewDecoder(resp.Body).Decode(&placed)
	resp.Body.Close()
	id, _ := placed.Order["id"].(string)
	if id == "" {
		t.Fatal("no order id returned")
	}

	// Get.
	gresp, err := client.Get(srv.URL + "/v1/orders/" + id)
	if err != nil {
		t.Fatal(err)
	}
	if gresp.StatusCode != http.StatusOK {
		t.Fatalf("get: want 200, got %d", gresp.StatusCode)
	}
	gresp.Body.Close()

	// List.
	lresp, err := client.Get(srv.URL + "/v1/accounts/acct-1/orders?limit=10&offset=0")
	if err != nil {
		t.Fatal(err)
	}
	if lresp.StatusCode != http.StatusOK {
		t.Fatalf("list: want 200, got %d", lresp.StatusCode)
	}
	lresp.Body.Close()

	// Settle (order is filled by the simulated venue).
	sresp, err := client.Post(srv.URL+"/v1/orders/"+id+"/settle", "application/json", nil)
	if err != nil {
		t.Fatal(err)
	}
	if sresp.StatusCode != http.StatusOK {
		t.Fatalf("settle: want 200, got %d", sresp.StatusCode)
	}
	sresp.Body.Close()
}

func TestREST_GetNotFound(t *testing.T) {
	t.Parallel()
	srv := newTestServer(t)
	resp, err := srv.Client().Get(srv.URL + "/v1/orders/does-not-exist")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusNotFound {
		t.Fatalf("want 404, got %d", resp.StatusCode)
	}
}

func TestREST_BadJSON(t *testing.T) {
	t.Parallel()
	srv := newTestServer(t)
	resp, err := srv.Client().Post(srv.URL+"/v1/orders", "application/json", bytes.NewReader([]byte("{bad")))
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("want 400, got %d", resp.StatusCode)
	}
}

func TestREST_InvalidOrderRejected(t *testing.T) {
	t.Parallel()
	srv := newTestServer(t)
	resp, err := srv.Client().Post(srv.URL+"/v1/orders", "application/json", bytes.NewReader(placeJSON(-1)))
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("want 400 for negative qty, got %d", resp.StatusCode)
	}
}

func TestREST_HealthAndReady(t *testing.T) {
	t.Parallel()
	srv := newTestServer(t)
	for _, path := range []string{"/healthz", "/readyz"} {
		resp, err := srv.Client().Get(srv.URL + path)
		if err != nil {
			t.Fatal(err)
		}
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("%s: want 200, got %d", path, resp.StatusCode)
		}
		resp.Body.Close()
	}
}

func TestREST_RateLimit(t *testing.T) {
	t.Parallel()
	// A 1 rps / burst 1 limiter should reject the second immediate request.
	bus := events.NewInMemoryBus(64)
	t.Cleanup(bus.Close)
	svc := app.NewOrderService(app.Deps{
		Repo:      store.NewShardedOrderRepository(2),
		Venue:     venue.NewSimulated("SIM", venue.WithSeed(1)),
		Publisher: bus,
		Risk:      risk.NewEngine(risk.DefaultRules()...),
		AI:        ai.NewMockAdvisor(),
		Clock:     sys.SystemClock{},
		IDs:       &sys.UUIDGenerator{},
		AIEnabled: true,
	})
	h := restapi.NewServer(svc, restapi.Config{RatePerSecond: 1, Burst: 1}).Handler()
	srv := httptest.NewServer(h)
	t.Cleanup(srv.Close)

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	var got429 bool
	for i := 0; i < 5; i++ {
		req, _ := http.NewRequestWithContext(ctx, http.MethodGet, srv.URL+"/v1/orders/x", nil)
		resp, err := srv.Client().Do(req)
		if err != nil {
			t.Fatal(err)
		}
		if resp.StatusCode == http.StatusTooManyRequests {
			got429 = true
		}
		resp.Body.Close()
	}
	if !got429 {
		t.Fatalf("expected at least one 429 under a 1rps limit")
	}
}
