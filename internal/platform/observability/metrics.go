// Package observability centralises structured logging, Prometheus metrics, and
// OpenTelemetry tracing so every request and background task is measurable
// (the RED method: Rate, Errors, Duration).
package observability

import (
	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/promauto"
)

// Metrics holds the application's Prometheus collectors. Grouping them in one
// struct keeps instrumentation cohesive and injectable.
type Metrics struct {
	OrdersPlaced    *prometheus.CounterVec
	OrdersRejected  *prometheus.CounterVec
	FillsApplied    prometheus.Counter
	OrderLatency    *prometheus.HistogramVec
	VenueLatency    *prometheus.HistogramVec
	BreakerState    *prometheus.GaugeVec
	EventsPublished *prometheus.CounterVec
	InflightOrders  prometheus.Gauge
}

// NewMetrics registers and returns the collectors on the given registerer.
func NewMetrics(reg prometheus.Registerer) *Metrics {
	factory := promauto.With(reg)
	return &Metrics{
		OrdersPlaced: factory.NewCounterVec(prometheus.CounterOpts{
			Name: "brokercore_orders_placed_total",
			Help: "Total orders accepted into the lifecycle, by symbol and side.",
		}, []string{"symbol", "side"}),
		OrdersRejected: factory.NewCounterVec(prometheus.CounterOpts{
			Name: "brokercore_orders_rejected_total",
			Help: "Total orders rejected, by reason code.",
		}, []string{"code"}),
		FillsApplied: factory.NewCounter(prometheus.CounterOpts{
			Name: "brokercore_fills_applied_total",
			Help: "Total execution fills applied to orders.",
		}),
		OrderLatency: factory.NewHistogramVec(prometheus.HistogramOpts{
			Name:    "brokercore_order_place_duration_seconds",
			Help:    "End-to-end latency of PlaceOrder, by outcome.",
			Buckets: prometheus.DefBuckets,
		}, []string{"outcome"}),
		VenueLatency: factory.NewHistogramVec(prometheus.HistogramOpts{
			Name:    "brokercore_venue_route_duration_seconds",
			Help:    "Latency of routing an order to an execution venue.",
			Buckets: prometheus.DefBuckets,
		}, []string{"venue"}),
		BreakerState: factory.NewGaugeVec(prometheus.GaugeOpts{
			Name: "brokercore_circuit_breaker_state",
			Help: "Circuit breaker state per dependency (0=closed,1=open,2=half_open).",
		}, []string{"dependency"}),
		EventsPublished: factory.NewCounterVec(prometheus.CounterOpts{
			Name: "brokercore_events_published_total",
			Help: "Domain events published, by type.",
		}, []string{"type"}),
		InflightOrders: factory.NewGauge(prometheus.GaugeOpts{
			Name: "brokercore_inflight_orders",
			Help: "Orders currently being processed.",
		}),
	}
}
