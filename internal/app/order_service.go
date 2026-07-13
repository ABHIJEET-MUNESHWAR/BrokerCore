// Package app contains the application use-case layer: it orchestrates the
// domain aggregate and the outbound ports (repository, venue, risk, events, AI)
// to execute the order lifecycle. It depends only on interfaces (DIP) and holds
// no transport or storage concerns.
package app

import (
	"context"
	"errors"
	"time"

	"github.com/ABHIJEET-MUNESHWAR/BrokerCore/internal/domain"
	"github.com/ABHIJEET-MUNESHWAR/BrokerCore/internal/platform/observability"
	"github.com/ABHIJEET-MUNESHWAR/BrokerCore/internal/platform/resilience"
	"github.com/ABHIJEET-MUNESHWAR/BrokerCore/internal/ports"
)

// Deps is the injected dependency set for the OrderService (constructor
// injection keeps the service testable and framework-free).
type Deps struct {
	Repo         ports.OrderRepository
	Venue        ports.ExecutionVenue
	Publisher    ports.EventPublisher
	Risk         ports.RiskEngine
	AI           ports.AIAdvisor
	Clock        ports.Clock
	IDs          ports.IDGenerator
	Metrics      *observability.Metrics
	Breaker      *resilience.CircuitBreaker
	RetryPolicy  resilience.RetryPolicy
	VenueTimeout time.Duration
	AIEnabled    bool
}

// OrderService executes the brokerage order lifecycle.
type OrderService struct {
	d Deps
}

// NewOrderService constructs the service, applying defaults for optional deps.
func NewOrderService(d Deps) *OrderService {
	if d.VenueTimeout <= 0 {
		d.VenueTimeout = 2 * time.Second
	}
	if d.RetryPolicy.MaxAttempts == 0 {
		d.RetryPolicy = resilience.DefaultRetryPolicy()
	}
	return &OrderService{d: d}
}

// PlaceOrderCommand is the validated input to PlaceOrder.
type PlaceOrderCommand struct {
	ClientID   domain.ClientOrderID
	Account    domain.AccountID
	Symbol     domain.Symbol
	Side       domain.Side
	Type       domain.OrderType
	TIF        domain.TimeInForce
	Quantity   int64
	PriceMinor int64
	Currency   domain.CurrencyCode
}

// PlacedOrder is the result of PlaceOrder: the resulting snapshot plus an
// optional AI insight generated for rejected/anomalous orders.
type PlacedOrder struct {
	Order   domain.Snapshot
	Insight *ports.AIInsight
}

// PlaceOrder runs the full lifecycle: idempotency check → construct → persist →
// pre-trade risk → accept → route (behind circuit breaker + retry + timeout) →
// apply fills → publish events. It is safe to retry: the ClientID makes it
// idempotent.
func (s *OrderService) PlaceOrder(ctx context.Context, cmd PlaceOrderCommand) (PlacedOrder, error) {
	start := s.now()
	log := observability.LoggerFrom(ctx)
	if s.d.Metrics != nil {
		s.d.Metrics.InflightOrders.Inc()
		defer s.d.Metrics.InflightOrders.Dec()
	}

	// 1. Idempotent replay: a repeated ClientID returns the existing order.
	if cmd.ClientID != "" {
		if existing, err := s.d.Repo.FindByClientID(ctx, cmd.Account, cmd.ClientID); err == nil {
			s.observePlace("idempotent_replay", start)
			return PlacedOrder{Order: existing.Snapshot()}, nil
		} else if !errors.Is(err, ports.ErrNotFound) {
			return PlacedOrder{}, err
		}
	}

	// 2. Construct the aggregate (intake validation lives in the domain).
	price := domain.Money{}
	if cmd.Type == domain.OrderTypeLimit {
		m, err := domain.NewMoney(cmd.Currency, cmd.PriceMinor)
		if err != nil {
			return PlacedOrder{}, err
		}
		price = m
	}
	order, err := domain.NewOrder(domain.NewOrderParams{
		ID:         s.d.IDs.NewOrderID(),
		ClientID:   cmd.ClientID,
		Account:    cmd.Account,
		Symbol:     cmd.Symbol,
		Side:       cmd.Side,
		OrderType:  cmd.Type,
		TIF:        cmd.TIF,
		Quantity:   cmd.Quantity,
		LimitPrice: price,
		Now:        s.now(),
	})
	if err != nil {
		s.observePlace("invalid", start)
		return PlacedOrder{}, err
	}

	// 3. Persist in the initial Pending state.
	if err := s.d.Repo.Save(ctx, order); err != nil {
		return PlacedOrder{}, err
	}

	// 4. Pre-trade risk. A veto rejects the order and produces an AI narrative.
	decision, err := s.d.Risk.Evaluate(ctx, order)
	if err != nil {
		return PlacedOrder{}, err
	}
	if !decision.Approved {
		insight := s.rejectOrder(ctx, order, decision.Code, decision.Reason)
		s.observePlace("rejected", start)
		s.countReject(decision.Code)
		log.Info("order rejected by risk", "order_id", order.ID(), "code", decision.Code)
		return PlacedOrder{Order: order.Snapshot(), Insight: insight}, nil
	}

	// 5. Accept.
	if err := s.mutate(ctx, order, func() error { return order.Accept(s.now()) }); err != nil {
		return PlacedOrder{}, err
	}
	s.publish(ctx, domain.NewEventForState(order, 0, domain.Money{}, s.now()))
	s.countPlaced(order)

	// 6. Route to the venue behind the resilience stack, then apply fills.
	if err := s.routeAndFill(ctx, order); err != nil {
		// A routing failure leaves the order in a safe terminal rejected state.
		insight := s.rejectOrder(ctx, order, "ROUTE_FAILED", err.Error())
		s.observePlace("route_failed", start)
		log.Error("routing failed", "order_id", order.ID(), "err", err)
		return PlacedOrder{Order: order.Snapshot(), Insight: insight}, nil
	}

	s.observePlace("accepted", start)
	return PlacedOrder{Order: order.Snapshot()}, nil
}

// routeAndFill submits the order to the venue with timeout + retry + circuit
// breaker and applies the returned fills to the aggregate.
func (s *OrderService) routeAndFill(ctx context.Context, order *domain.Order) error {
	report, err := s.routeWithResilience(ctx, order)
	if err != nil {
		return err
	}
	if !report.Accepted {
		code := report.RejectCode
		if code == "" {
			code = "VENUE_REJECTED"
		}
		return errors.New(code)
	}

	if err := s.mutate(ctx, order, func() error { return order.Route(s.d.Venue.Name(), s.now()) }); err != nil {
		return err
	}
	s.publish(ctx, domain.NewEventForState(order, 0, domain.Money{}, s.now()))

	for _, f := range report.Fills {
		lastQty, lastPrice := f.Quantity, f.Price
		if err := s.mutate(ctx, order, func() error { return order.ApplyFill(f, s.now()) }); err != nil {
			return err
		}
		if s.d.Metrics != nil {
			s.d.Metrics.FillsApplied.Inc()
		}
		s.publish(ctx, domain.NewEventForState(order, lastQty, lastPrice, s.now()))
	}
	return nil
}

// routeWithResilience wraps the venue call with a per-call timeout, bounded
// retry with backoff, and a circuit breaker to shed load from a failing venue.
func (s *OrderService) routeWithResilience(ctx context.Context, order *domain.Order) (ports.ExecutionReport, error) {
	op := func(ctx context.Context) (ports.ExecutionReport, error) {
		cctx, cancel := context.WithTimeout(ctx, s.d.VenueTimeout)
		defer cancel()
		start := s.now()
		rep, err := s.d.Venue.Route(cctx, order)
		if s.d.Metrics != nil {
			s.d.Metrics.VenueLatency.WithLabelValues(s.d.Venue.Name()).
				Observe(time.Since(start).Seconds())
		}
		return rep, err
	}

	if s.d.Breaker != nil {
		return resilience.Do(ctx, s.d.RetryPolicy, func(ctx context.Context) (ports.ExecutionReport, error) {
			return resilience.Execute(ctx, s.d.Breaker, op)
		})
	}
	return resilience.Do(ctx, s.d.RetryPolicy, op)
}

// CancelOrder cancels a working order and requests venue cancellation.
func (s *OrderService) CancelOrder(ctx context.Context, id domain.OrderID) (domain.Snapshot, error) {
	order, err := s.d.Repo.Get(ctx, id)
	if err != nil {
		return domain.Snapshot{}, err
	}
	if err := s.mutate(ctx, order, func() error { return order.Cancel(s.now()) }); err != nil {
		return domain.Snapshot{}, err
	}
	_ = s.d.Venue.Cancel(ctx, order) // best-effort venue notification
	s.publish(ctx, domain.NewEventForState(order, 0, domain.Money{}, s.now()))
	return order.Snapshot(), nil
}

// SettleOrder transitions a filled order to settled — the hand-off to clearing.
func (s *OrderService) SettleOrder(ctx context.Context, id domain.OrderID) (domain.Snapshot, error) {
	order, err := s.d.Repo.Get(ctx, id)
	if err != nil {
		return domain.Snapshot{}, err
	}
	if err := s.mutate(ctx, order, func() error { return order.Settle(s.now()) }); err != nil {
		return domain.Snapshot{}, err
	}
	s.publish(ctx, domain.NewEventForState(order, 0, domain.Money{}, s.now()))
	return order.Snapshot(), nil
}

// GetOrder returns a single order snapshot.
func (s *OrderService) GetOrder(ctx context.Context, id domain.OrderID) (domain.Snapshot, error) {
	order, err := s.d.Repo.Get(ctx, id)
	if err != nil {
		return domain.Snapshot{}, err
	}
	return order.Snapshot(), nil
}

// ListOrders returns a page of an account's orders.
func (s *OrderService) ListOrders(ctx context.Context, acct domain.AccountID, limit, offset int) ([]domain.Snapshot, error) {
	orders, err := s.d.Repo.ListByAccount(ctx, acct, limit, offset)
	if err != nil {
		return nil, err
	}
	out := make([]domain.Snapshot, len(orders))
	for i, o := range orders {
		out[i] = o.Snapshot()
	}
	return out, nil
}

// mutate applies a domain mutation and persists it under optimistic concurrency.
func (s *OrderService) mutate(ctx context.Context, order *domain.Order, fn func() error) error {
	expected := order.Version()
	if err := fn(); err != nil {
		return err
	}
	return s.d.Repo.Update(ctx, order, expected)
}

// rejectOrder terminally rejects an order, publishes the event, and (optionally)
// asks the AI advisor for an operator-facing explanation.
func (s *OrderService) rejectOrder(ctx context.Context, order *domain.Order, code, reason string) *ports.AIInsight {
	_ = s.mutate(ctx, order, func() error { return order.Reject(code, s.now()) })
	s.publish(ctx, domain.NewEventForState(order, 0, domain.Money{}, s.now()))

	if !s.d.AIEnabled || s.d.AI == nil {
		return nil
	}
	insight, err := s.d.AI.ExplainRejection(ctx, order.Snapshot(), code+": "+reason)
	if err != nil {
		return nil
	}
	return &insight
}

// publish emits events and records the metric, tolerating publisher errors.
func (s *OrderService) publish(ctx context.Context, events ...domain.OrderEvent) {
	if s.d.Publisher == nil {
		return
	}
	_ = s.d.Publisher.Publish(ctx, events...)
	if s.d.Metrics != nil {
		for _, e := range events {
			s.d.Metrics.EventsPublished.WithLabelValues(string(e.Type)).Inc()
		}
	}
}

func (s *OrderService) now() time.Time {
	if s.d.Clock != nil {
		return s.d.Clock.Now()
	}
	return time.Now().UTC()
}

func (s *OrderService) observePlace(outcome string, start time.Time) {
	if s.d.Metrics != nil {
		s.d.Metrics.OrderLatency.WithLabelValues(outcome).Observe(time.Since(start).Seconds())
	}
}

func (s *OrderService) countPlaced(o *domain.Order) {
	if s.d.Metrics != nil {
		s.d.Metrics.OrdersPlaced.WithLabelValues(string(o.Symbol()), o.Side().String()).Inc()
	}
}

func (s *OrderService) countReject(code string) {
	if s.d.Metrics != nil {
		s.d.Metrics.OrdersRejected.WithLabelValues(code).Inc()
	}
}
