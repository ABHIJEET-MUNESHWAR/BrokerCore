package ai

import (
	"context"
	"strings"
	"testing"

	"github.com/ABHIJEET-MUNESHWAR/BrokerCore/internal/domain"
)

func snap() domain.Snapshot {
	return domain.Snapshot{
		ID: "o1", Account: "a1", Symbol: "AAPL", Side: domain.SideBuy,
		Quantity: 100, State: domain.StateRejected,
	}
}

func TestMockAdvisor_Signals(t *testing.T) {
	t.Parallel()
	m := NewMockAdvisor()
	cases := map[string]string{
		"MAX_QTY_EXCEEDED: too big":   "child slices",
		"MAX_NOTIONAL_EXCEEDED: cap":  "notional cap",
		"SYMBOL_RESTRICTED: no trade": "Compliance",
		"VENUE_REJECTED: down":        "backup venue",
		"UNKNOWN: mystery":            "No action",
	}
	for signal, want := range cases {
		ins, err := m.ExplainRejection(context.Background(), snap(), signal)
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(ins.Recommendation, want) {
			t.Fatalf("signal %q: want recommendation containing %q, got %q", signal, want, ins.Recommendation)
		}
		if ins.Confidence <= 0 || ins.Model == "" {
			t.Fatalf("insight should carry confidence and model")
		}
		if !strings.Contains(ins.Summary, "o1") {
			t.Fatalf("summary should mention the order id")
		}
	}
}
