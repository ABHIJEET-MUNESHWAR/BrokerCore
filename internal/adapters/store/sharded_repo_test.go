package store

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/ABHIJEET-MUNESHWAR/BrokerCore/internal/domain"
	"github.com/ABHIJEET-MUNESHWAR/BrokerCore/internal/ports"
)

func makeOrder(t *testing.T, id domain.OrderID, client domain.ClientOrderID, acct domain.AccountID) *domain.Order {
	t.Helper()
	o, err := domain.NewOrder(domain.NewOrderParams{
		ID: id, ClientID: client, Account: acct, Symbol: "AAPL",
		Side: domain.SideBuy, OrderType: domain.OrderTypeMarket, TIF: domain.TIFDay,
		Quantity: 100, Now: time.Now().UTC(),
	})
	if err != nil {
		t.Fatal(err)
	}
	return o
}

func TestShardedRepo_SaveAndGet(t *testing.T) {
	t.Parallel()
	r := NewShardedOrderRepository(8)
	o := makeOrder(t, "o1", "c1", "a1")
	if err := r.Save(context.Background(), o); err != nil {
		t.Fatal(err)
	}
	got, err := r.Get(context.Background(), "o1")
	if err != nil {
		t.Fatal(err)
	}
	if got.ID() != "o1" {
		t.Fatalf("want o1, got %s", got.ID())
	}
}

func TestShardedRepo_DuplicateID(t *testing.T) {
	t.Parallel()
	r := NewShardedOrderRepository(8)
	o := makeOrder(t, "o1", "c1", "a1")
	_ = r.Save(context.Background(), o)
	if err := r.Save(context.Background(), o); err != ports.ErrDuplicate {
		t.Fatalf("want ErrDuplicate, got %v", err)
	}
}

func TestShardedRepo_DuplicateClientID(t *testing.T) {
	t.Parallel()
	r := NewShardedOrderRepository(8)
	_ = r.Save(context.Background(), makeOrder(t, "o1", "dupe", "a1"))
	if err := r.Save(context.Background(), makeOrder(t, "o2", "dupe", "a1")); err != ports.ErrDuplicate {
		t.Fatalf("want ErrDuplicate on client id, got %v", err)
	}
}

func TestShardedRepo_FindByClientID(t *testing.T) {
	t.Parallel()
	r := NewShardedOrderRepository(8)
	_ = r.Save(context.Background(), makeOrder(t, "o1", "c1", "a1"))
	got, err := r.FindByClientID(context.Background(), "a1", "c1")
	if err != nil {
		t.Fatal(err)
	}
	if got.ID() != "o1" {
		t.Fatalf("want o1, got %s", got.ID())
	}
	if _, err := r.FindByClientID(context.Background(), "a1", "missing"); err != ports.ErrNotFound {
		t.Fatalf("want not found, got %v", err)
	}
}

func TestShardedRepo_OptimisticConcurrency(t *testing.T) {
	t.Parallel()
	r := NewShardedOrderRepository(8)
	o := makeOrder(t, "o1", "c1", "a1")
	_ = r.Save(context.Background(), o)

	expected := o.Version()
	if err := o.Accept(time.Now().UTC()); err != nil {
		t.Fatal(err)
	}
	if err := r.Update(context.Background(), o, expected); err != nil {
		t.Fatalf("first update should succeed: %v", err)
	}
	// A stale expected version must be rejected.
	if err := r.Update(context.Background(), o, expected); err != ports.ErrVersionConflict {
		t.Fatalf("want version conflict, got %v", err)
	}
}

func TestShardedRepo_ListByAccountPaging(t *testing.T) {
	t.Parallel()
	r := NewShardedOrderRepository(8)
	for i := 0; i < 5; i++ {
		o := makeOrder(t, domain.OrderID("o"+string(rune('0'+i))), "", "acct")
		_ = r.Save(context.Background(), o)
	}
	page, err := r.ListByAccount(context.Background(), "acct", 2, 0)
	if err != nil {
		t.Fatal(err)
	}
	if len(page) != 2 {
		t.Fatalf("want 2, got %d", len(page))
	}
	empty, _ := r.ListByAccount(context.Background(), "acct", 2, 99)
	if len(empty) != 0 {
		t.Fatalf("want empty page, got %d", len(empty))
	}
}

func TestShardedRepo_ConcurrentSaves(t *testing.T) {
	t.Parallel()
	r := NewShardedOrderRepository(16)
	var wg sync.WaitGroup
	const n = 200
	for i := 0; i < n; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			id := domain.OrderID("ord-" + string(rune(i%26+'a')) + string(rune(i/26+'a')))
			_ = r.Save(context.Background(), makeOrder(t, id, "", "acct"))
		}(i)
	}
	wg.Wait()
	// No panic / race means the sharded locking is sound (run with -race).
}

func TestShardedRepo_NotFound(t *testing.T) {
	t.Parallel()
	r := NewShardedOrderRepository(4)
	if _, err := r.Get(context.Background(), "nope"); err != ports.ErrNotFound {
		t.Fatalf("want not found, got %v", err)
	}
}
