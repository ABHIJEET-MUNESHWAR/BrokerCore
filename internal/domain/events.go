package domain

import "time"

// EventType enumerates the domain events emitted across the order lifecycle.
// Events are the integration contract for the event-driven architecture: other
// services (ClearLedger for settlement, RegGate for surveillance) subscribe to
// them rather than calling BrokerCore synchronously.
type EventType string

const (
	EventOrderAccepted   EventType = "order.accepted"
	EventOrderRouted     EventType = "order.routed"
	EventOrderPartFilled EventType = "order.partially_filled"
	EventOrderFilled     EventType = "order.filled"
	EventOrderCancelled  EventType = "order.cancelled"
	EventOrderRejected   EventType = "order.rejected"
	EventOrderSettled    EventType = "order.settled"
)

// OrderEvent is an immutable fact describing something that happened to an order.
// It is deliberately flat and serialisable so it can cross a message bus.
type OrderEvent struct {
	Type       EventType
	OrderID    OrderID
	Account    AccountID
	Symbol     Symbol
	State      OrderState
	FilledQty  int64
	LastQty    int64
	LastPrice  Money
	Venue      string
	Sequence   uint64
	OccurredAt time.Time
}

// NewEventForState builds the event that corresponds to an order's current state
// after a transition, capturing the incremental fill details when relevant.
func NewEventForState(o *Order, lastQty int64, lastPrice Money, at time.Time) OrderEvent {
	var t EventType
	switch o.State() {
	case StateAccepted:
		t = EventOrderAccepted
	case StateRouted:
		t = EventOrderRouted
	case StatePartiallyFilled:
		t = EventOrderPartFilled
	case StateFilled:
		t = EventOrderFilled
	case StateCancelled:
		t = EventOrderCancelled
	case StateRejected:
		t = EventOrderRejected
	case StateSettled:
		t = EventOrderSettled
	}
	return OrderEvent{
		Type:       t,
		OrderID:    o.ID(),
		Account:    o.Account(),
		Symbol:     o.Symbol(),
		State:      o.State(),
		FilledQty:  o.FilledQty(),
		LastQty:    lastQty,
		LastPrice:  lastPrice,
		Venue:      o.Venue(),
		Sequence:   o.Version(),
		OccurredAt: at,
	}
}
