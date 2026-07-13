package domain

import (
	"errors"
	"fmt"
	"time"
)

// Sentinel errors for the order aggregate. Callers use errors.Is to branch.
var (
	ErrInvalidOrder      = errors.New("invalid order")
	ErrInvalidTransition = errors.New("invalid order state transition")
	ErrOverfill          = errors.New("fill quantity exceeds remaining quantity")
	ErrTerminalState     = errors.New("order is in a terminal state")
	ErrRiskRejected      = errors.New("order rejected by pre-trade risk")
)

// Side is the direction of an order.
type Side uint8

const (
	SideBuy Side = iota + 1
	SideSell
)

func (s Side) String() string {
	switch s {
	case SideBuy:
		return "BUY"
	case SideSell:
		return "SELL"
	default:
		return "UNKNOWN"
	}
}

// Valid reports whether the side is a recognised value.
func (s Side) Valid() bool { return s == SideBuy || s == SideSell }

// OrderType is the execution type of an order.
type OrderType uint8

const (
	OrderTypeMarket OrderType = iota + 1
	OrderTypeLimit
)

func (t OrderType) String() string {
	switch t {
	case OrderTypeMarket:
		return "MARKET"
	case OrderTypeLimit:
		return "LIMIT"
	default:
		return "UNKNOWN"
	}
}

// Valid reports whether the order type is recognised.
func (t OrderType) Valid() bool { return t == OrderTypeMarket || t == OrderTypeLimit }

// TimeInForce controls how long an order remains active.
type TimeInForce uint8

const (
	TIFDay TimeInForce = iota + 1
	TIFGoodTillCancel
	TIFImmediateOrCancel
	TIFFillOrKill
)

func (t TimeInForce) String() string {
	switch t {
	case TIFDay:
		return "DAY"
	case TIFGoodTillCancel:
		return "GTC"
	case TIFImmediateOrCancel:
		return "IOC"
	case TIFFillOrKill:
		return "FOK"
	default:
		return "UNKNOWN"
	}
}

// Valid reports whether the time-in-force is recognised.
func (t TimeInForce) Valid() bool {
	return t >= TIFDay && t <= TIFFillOrKill
}

// OrderState is a node in the order lifecycle state machine.
//
// Lifecycle:
//
//	Pending ──accept──▶ Accepted ──route──▶ Routed ──┬─partial─▶ PartiallyFilled ─┐
//	   │                   │                          │                 │ (more fills)
//	   └─reject─▶ Rejected └─reject─▶ Rejected        ├─fill────▶ Filled ◀─────────┘
//	                                                  └─cancel──▶ Cancelled
//	   Filled ──settle──▶ Settled
type OrderState uint8

const (
	StatePending OrderState = iota + 1
	StateAccepted
	StateRouted
	StatePartiallyFilled
	StateFilled
	StateCancelled
	StateRejected
	StateSettled
)

var stateNames = map[OrderState]string{
	StatePending:         "PENDING",
	StateAccepted:        "ACCEPTED",
	StateRouted:          "ROUTED",
	StatePartiallyFilled: "PARTIALLY_FILLED",
	StateFilled:          "FILLED",
	StateCancelled:       "CANCELLED",
	StateRejected:        "REJECTED",
	StateSettled:         "SETTLED",
}

func (s OrderState) String() string {
	if n, ok := stateNames[s]; ok {
		return n
	}
	return "UNKNOWN"
}

// IsTerminal reports whether no further transitions are possible.
func (s OrderState) IsTerminal() bool {
	switch s {
	case StateCancelled, StateRejected, StateSettled:
		return true
	default:
		return false
	}
}

// allowedTransitions encodes the state machine as data, keeping transition logic
// declarative and exhaustively testable.
var allowedTransitions = map[OrderState]map[OrderState]struct{}{
	StatePending:         {StateAccepted: {}, StateRejected: {}},
	StateAccepted:        {StateRouted: {}, StateRejected: {}, StateCancelled: {}},
	StateRouted:          {StatePartiallyFilled: {}, StateFilled: {}, StateCancelled: {}, StateRejected: {}},
	StatePartiallyFilled: {StatePartiallyFilled: {}, StateFilled: {}, StateCancelled: {}},
	StateFilled:          {StateSettled: {}},
	StateCancelled:       {},
	StateRejected:        {},
	StateSettled:         {},
}

// canTransition reports whether from→to is a legal edge in the state machine.
func canTransition(from, to OrderState) bool {
	targets, ok := allowedTransitions[from]
	if !ok {
		return false
	}
	_, ok = targets[to]
	return ok
}

// Fill is an immutable execution report applied to an order.
type Fill struct {
	Quantity int64
	Price    Money
	Venue    string
	At       time.Time
}

// Order is the aggregate root for the brokerage order lifecycle. All mutation
// flows through methods that enforce the state machine and quantity invariants.
type Order struct {
	id          OrderID
	clientID    ClientOrderID
	account     AccountID
	symbol      Symbol
	side        Side
	orderType   OrderType
	tif         TimeInForce
	quantity    int64
	limitPrice  Money // zero-value currency for market orders
	filledQty   int64
	avgPriceNum Money // running sum of price*qty for VWAP numerator
	state       OrderState
	venue       string
	createdAt   time.Time
	updatedAt   time.Time
	version     uint64 // optimistic-concurrency token
	rejectCode  string
}

// NewOrderParams carries the validated inputs required to open an order.
type NewOrderParams struct {
	ID         OrderID
	ClientID   ClientOrderID
	Account    AccountID
	Symbol     Symbol
	Side       Side
	OrderType  OrderType
	TIF        TimeInForce
	Quantity   int64
	LimitPrice Money
	Now        time.Time
}

// NewOrder validates the parameters and returns an order in the Pending state.
// Illegal combinations (e.g. a limit order with no price) are rejected here so a
// malformed order can never enter the system.
func NewOrder(p NewOrderParams) (*Order, error) {
	if p.ID == "" {
		return nil, fmt.Errorf("%w: empty order id", ErrInvalidOrder)
	}
	if p.Account == "" {
		return nil, fmt.Errorf("%w: empty account id", ErrInvalidOrder)
	}
	if err := p.Symbol.Validate(); err != nil {
		return nil, err
	}
	if !p.Side.Valid() {
		return nil, fmt.Errorf("%w: bad side", ErrInvalidOrder)
	}
	if !p.OrderType.Valid() {
		return nil, fmt.Errorf("%w: bad order type", ErrInvalidOrder)
	}
	if !p.TIF.Valid() {
		return nil, fmt.Errorf("%w: bad time in force", ErrInvalidOrder)
	}
	if p.Quantity <= 0 {
		return nil, fmt.Errorf("%w: quantity must be positive, got %d", ErrInvalidOrder, p.Quantity)
	}
	if p.OrderType == OrderTypeLimit {
		if err := p.LimitPrice.Currency().Validate(); err != nil {
			return nil, fmt.Errorf("%w: limit order requires a valid price currency", ErrInvalidOrder)
		}
		if p.LimitPrice.IsZero() || p.LimitPrice.IsNegative() {
			return nil, fmt.Errorf("%w: limit order requires a positive price", ErrInvalidOrder)
		}
	}
	now := p.Now
	if now.IsZero() {
		now = time.Now().UTC()
	}
	// The VWAP numerator accumulates in the price currency; default to the limit
	// currency when present, otherwise a neutral zero that adopts the fill currency.
	numCurrency := p.LimitPrice.Currency()
	return &Order{
		id:          p.ID,
		clientID:    p.ClientID,
		account:     p.Account,
		symbol:      p.Symbol,
		side:        p.Side,
		orderType:   p.OrderType,
		tif:         p.TIF,
		quantity:    p.Quantity,
		limitPrice:  p.LimitPrice,
		avgPriceNum: Money{currency: numCurrency},
		state:       StatePending,
		createdAt:   now,
		updatedAt:   now,
		version:     1,
	}, nil
}

// Accessors (read-only projections of the aggregate).

func (o *Order) ID() OrderID             { return o.id }
func (o *Order) ClientID() ClientOrderID { return o.clientID }
func (o *Order) Account() AccountID      { return o.account }
func (o *Order) Symbol() Symbol          { return o.symbol }
func (o *Order) Side() Side              { return o.side }
func (o *Order) Type() OrderType         { return o.orderType }
func (o *Order) TIF() TimeInForce        { return o.tif }
func (o *Order) Quantity() int64         { return o.quantity }
func (o *Order) FilledQty() int64        { return o.filledQty }
func (o *Order) RemainingQty() int64     { return o.quantity - o.filledQty }
func (o *Order) LimitPrice() Money       { return o.limitPrice }
func (o *Order) State() OrderState       { return o.state }
func (o *Order) Venue() string           { return o.venue }
func (o *Order) Version() uint64         { return o.version }
func (o *Order) CreatedAt() time.Time    { return o.createdAt }
func (o *Order) UpdatedAt() time.Time    { return o.updatedAt }
func (o *Order) RejectCode() string      { return o.rejectCode }

// AvgFillPrice returns the volume-weighted average fill price, or a zero Money
// when the order has no fills yet.
func (o *Order) AvgFillPrice() Money {
	if o.filledQty == 0 {
		return Money{currency: o.avgPriceNum.currency}
	}
	return Money{currency: o.avgPriceNum.currency, minor: o.avgPriceNum.minor / o.filledQty}
}

// transition performs a guarded state change and bumps the version/timestamp.
func (o *Order) transition(to OrderState, now time.Time) error {
	if o.state.IsTerminal() {
		return fmt.Errorf("%w: %s", ErrTerminalState, o.state)
	}
	if !canTransition(o.state, to) {
		return fmt.Errorf("%w: %s -> %s", ErrInvalidTransition, o.state, to)
	}
	o.state = to
	o.touch(now)
	return nil
}

// touch advances the updatedAt clock and optimistic-concurrency version.
func (o *Order) touch(now time.Time) {
	if now.IsZero() {
		now = time.Now().UTC()
	}
	o.updatedAt = now
	o.version++
}

// Accept moves a pending order to accepted after it passes intake validation.
func (o *Order) Accept(now time.Time) error { return o.transition(StateAccepted, now) }

// Route records that the order was sent to an execution venue.
func (o *Order) Route(venue string, now time.Time) error {
	if venue == "" {
		return fmt.Errorf("%w: empty venue", ErrInvalidOrder)
	}
	if err := o.transition(StateRouted, now); err != nil {
		return err
	}
	o.venue = venue
	return nil
}

// Reject terminally rejects the order with a machine-readable reason code.
func (o *Order) Reject(code string, now time.Time) error {
	if err := o.transition(StateRejected, now); err != nil {
		return err
	}
	o.rejectCode = code
	return nil
}

// Cancel terminally cancels a working order.
func (o *Order) Cancel(now time.Time) error { return o.transition(StateCancelled, now) }

// ApplyFill applies an execution report, enforcing the no-overfill invariant and
// advancing to PartiallyFilled or Filled as appropriate. The VWAP numerator is
// accumulated with overflow-safe money arithmetic.
func (o *Order) ApplyFill(f Fill, now time.Time) error {
	if f.Quantity <= 0 {
		return fmt.Errorf("%w: fill quantity must be positive", ErrInvalidOrder)
	}
	if f.Quantity > o.RemainingQty() {
		return fmt.Errorf("%w: fill %d > remaining %d", ErrOverfill, f.Quantity, o.RemainingQty())
	}
	if o.state != StateRouted && o.state != StatePartiallyFilled {
		return fmt.Errorf("%w: cannot fill from %s", ErrInvalidTransition, o.state)
	}
	// Adopt the fill currency on the first fill if the order had no price currency.
	if o.avgPriceNum.currency == "" {
		o.avgPriceNum.currency = f.Price.currency
	}
	line, err := f.Price.MulInt(f.Quantity)
	if err != nil {
		return err
	}
	newNum, err := o.avgPriceNum.Add(line)
	if err != nil {
		return err
	}
	o.avgPriceNum = newNum
	o.filledQty += f.Quantity
	o.venue = f.Venue

	target := StatePartiallyFilled
	if o.filledQty == o.quantity {
		target = StateFilled
	}
	return o.transition(target, now)
}

// Settle moves a fully-filled order into the terminal settled state, which is the
// hand-off point to the clearing/settlement system (e.g. ClearLedger).
func (o *Order) Settle(now time.Time) error { return o.transition(StateSettled, now) }

// Snapshot is a flat, transport-agnostic view of an order for adapters to map.
type Snapshot struct {
	ID           OrderID
	ClientID     ClientOrderID
	Account      AccountID
	Symbol       Symbol
	Side         Side
	Type         OrderType
	TIF          TimeInForce
	Quantity     int64
	FilledQty    int64
	LimitPrice   Money
	AvgFillPrice Money
	State        OrderState
	Venue        string
	Version      uint64
	RejectCode   string
	CreatedAt    time.Time
	UpdatedAt    time.Time
}

// Snapshot returns an immutable projection of the aggregate's current state.
func (o *Order) Snapshot() Snapshot {
	return Snapshot{
		ID:           o.id,
		ClientID:     o.clientID,
		Account:      o.account,
		Symbol:       o.symbol,
		Side:         o.side,
		Type:         o.orderType,
		TIF:          o.tif,
		Quantity:     o.quantity,
		FilledQty:    o.filledQty,
		LimitPrice:   o.limitPrice,
		AvgFillPrice: o.AvgFillPrice(),
		State:        o.state,
		Venue:        o.venue,
		Version:      o.version,
		RejectCode:   o.rejectCode,
		CreatedAt:    o.createdAt,
		UpdatedAt:    o.updatedAt,
	}
}
