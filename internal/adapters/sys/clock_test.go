package sys

import (
	"testing"
	"time"

	"github.com/ABHIJEET-MUNESHWAR/BrokerCore/internal/domain"
)

func TestSystemClock_Now(t *testing.T) {
	t.Parallel()
	before := time.Now().UTC().Add(-time.Second)
	got := SystemClock{}.Now()
	if got.Before(before) {
		t.Fatalf("clock returned stale time")
	}
	if got.Location() != time.UTC {
		t.Fatalf("clock must return UTC")
	}
}

func TestFixedClock_AdvanceIsDeterministic(t *testing.T) {
	t.Parallel()
	c := &FixedClock{T: time.Unix(0, 0).UTC()}
	if !c.Now().Equal(time.Unix(0, 0).UTC()) {
		t.Fatal("fixed clock should return its set time")
	}
	c.Advance(5 * time.Second)
	if !c.Now().Equal(time.Unix(5, 0).UTC()) {
		t.Fatalf("advance failed, got %s", c.Now())
	}
}

func TestUUIDGenerator_Unique(t *testing.T) {
	t.Parallel()
	g := &UUIDGenerator{Prefix: "ord"}
	seen := make(map[domain.OrderID]struct{}, 1000)
	for i := 0; i < 1000; i++ {
		id := g.NewOrderID()
		if _, dup := seen[id]; dup {
			t.Fatalf("duplicate id generated: %s", id)
		}
		seen[id] = struct{}{}
	}
}

func TestUUIDGenerator_DefaultPrefix(t *testing.T) {
	t.Parallel()
	g := &UUIDGenerator{}
	id := string(g.NewOrderID())
	if len(id) < 4 || id[:4] != "ord_" {
		t.Fatalf("want default ord_ prefix, got %s", id)
	}
}
