// Command server is the composition root for BrokerCore. It wires the hexagonal
// adapters to the application core and serves the gRPC API, the REST facade, and
// a Prometheus metrics endpoint, with graceful shutdown on SIGINT/SIGTERM.
package main

import (
	"context"
	"errors"
	"net"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	brokerv1 "github.com/ABHIJEET-MUNESHWAR/BrokerCore/gen/broker/v1"
	"github.com/ABHIJEET-MUNESHWAR/BrokerCore/internal/adapters/ai"
	"github.com/ABHIJEET-MUNESHWAR/BrokerCore/internal/adapters/events"
	"github.com/ABHIJEET-MUNESHWAR/BrokerCore/internal/adapters/grpcapi"
	"github.com/ABHIJEET-MUNESHWAR/BrokerCore/internal/adapters/restapi"
	"github.com/ABHIJEET-MUNESHWAR/BrokerCore/internal/adapters/risk"
	"github.com/ABHIJEET-MUNESHWAR/BrokerCore/internal/adapters/store"
	"github.com/ABHIJEET-MUNESHWAR/BrokerCore/internal/adapters/sys"
	"github.com/ABHIJEET-MUNESHWAR/BrokerCore/internal/adapters/venue"
	"github.com/ABHIJEET-MUNESHWAR/BrokerCore/internal/app"
	"github.com/ABHIJEET-MUNESHWAR/BrokerCore/internal/domain"
	"github.com/ABHIJEET-MUNESHWAR/BrokerCore/internal/platform/config"
	"github.com/ABHIJEET-MUNESHWAR/BrokerCore/internal/platform/observability"
	"github.com/ABHIJEET-MUNESHWAR/BrokerCore/internal/platform/resilience"
	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/collectors"
	"github.com/prometheus/client_golang/prometheus/promhttp"
	"google.golang.org/grpc"
)

func main() {
	if err := run(); err != nil {
		os.Stderr.WriteString("fatal: " + err.Error() + "\n")
		os.Exit(1)
	}
}

func run() error {
	cfg, err := config.Load()
	if err != nil {
		return err
	}
	log := observability.NewLogger(cfg.LogLevel, cfg.Service)
	log.Info("starting brokercore", "version", cfg.Version, "env", cfg.Environment)

	rootCtx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	// Observability: metrics registry + tracing.
	reg := prometheus.NewRegistry()
	reg.MustRegister(collectors.NewGoCollector(), collectors.NewProcessCollector(collectors.ProcessCollectorOpts{}))
	metrics := observability.NewMetrics(reg)

	_, shutdownTracing, err := observability.SetupTracing(rootCtx, observability.TracingConfig{
		ServiceName:    cfg.Service,
		ServiceVersion: cfg.Version,
		OTLPEndpoint:   cfg.OTLPEndpoint,
		SampleRatio:    cfg.TraceRatio,
	})
	if err != nil {
		log.Warn("tracing setup failed; continuing without export", "err", err)
	}
	defer func() {
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		_ = shutdownTracing(ctx)
	}()

	// Adapters (outbound ports).
	repo := store.NewShardedOrderRepository(16)
	execVenue := venue.NewSimulated("SIM-XNAS",
		venue.WithFillPrice(domain.MustMoney("USD", 10_000)),
		venue.WithLatency(2*time.Millisecond),
	)
	bus := events.NewInMemoryBus(1024)
	bus.OnPublish(func(e domain.OrderEvent) {
		metrics.EventsPublished.WithLabelValues(string(e.Type)).Inc()
	})
	defer bus.Close()

	// Example downstream subscriber: an audit log of every lifecycle event. In
	// production these would be ClearLedger (settlement) and RegGate (surveillance).
	bus.Subscribe(func(_ context.Context, e domain.OrderEvent) {
		log.Debug("event", "type", e.Type, "order_id", e.OrderID, "state", e.State.String())
	})

	breaker := resilience.NewCircuitBreaker(resilience.BreakerConfig{
		FailureThreshold: 5, SuccessThreshold: 2, OpenTimeout: 5 * time.Second,
	})
	breaker.OnStateChange(func(_, to resilience.BreakerState) {
		metrics.BreakerState.WithLabelValues("venue").Set(float64(to))
		log.Warn("circuit breaker state change", "dependency", "venue", "state", to.String())
	})

	riskEngine := risk.NewEngine(risk.DefaultRules()...)

	svc := app.NewOrderService(app.Deps{
		Repo:         repo,
		Venue:        execVenue,
		Publisher:    bus,
		Risk:         riskEngine,
		AI:           ai.NewMockAdvisor(),
		Clock:        sys.SystemClock{},
		IDs:          &sys.UUIDGenerator{Prefix: "ord"},
		Metrics:      metrics,
		Breaker:      breaker,
		RetryPolicy:  resilience.DefaultRetryPolicy(),
		VenueTimeout: cfg.VenueTimeout,
		AIEnabled:    cfg.AIEnabled,
	})

	// gRPC server.
	grpcServer := grpc.NewServer(
		grpc.UnaryInterceptor(loggingInterceptor(log)),
	)
	brokerv1.RegisterOrderServiceServer(grpcServer, grpcapi.NewServer(svc))

	var lc net.ListenConfig
	grpcLis, err := lc.Listen(rootCtx, "tcp", cfg.GRPCAddr)
	if err != nil {
		return err
	}

	// REST facade + metrics endpoint.
	restSrv := restapi.NewServer(svc, restapi.Config{
		RatePerSecond: cfg.RatePerSecond,
		Burst:         cfg.RateBurst,
		Logger:        log,
		Ready:         func() bool { return true },
	})
	httpServer := &http.Server{
		Addr:              cfg.HTTPAddr,
		Handler:           restSrv.Handler(),
		ReadHeaderTimeout: 5 * time.Second,
	}
	metricsMux := http.NewServeMux()
	metricsMux.Handle("/metrics", promhttp.HandlerFor(reg, promhttp.HandlerOpts{}))
	metricsServer := &http.Server{Addr: cfg.MetricsAddr, Handler: metricsMux, ReadHeaderTimeout: 5 * time.Second}

	// Launch servers.
	errCh := make(chan error, 3)
	go func() {
		log.Info("grpc listening", "addr", cfg.GRPCAddr)
		errCh <- grpcServer.Serve(grpcLis)
	}()
	go func() {
		log.Info("http listening", "addr", cfg.HTTPAddr)
		if err := httpServer.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			errCh <- err
		}
	}()
	go func() {
		log.Info("metrics listening", "addr", cfg.MetricsAddr)
		if err := metricsServer.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			errCh <- err
		}
	}()

	// Wait for shutdown signal or a fatal server error.
	select {
	case <-rootCtx.Done():
		log.Info("shutdown signal received")
	case err := <-errCh:
		log.Error("server error", "err", err)
	}

	// Graceful shutdown.
	shutdownCtx, cancel := context.WithTimeout(context.Background(), cfg.ShutdownGrace)
	defer cancel()
	grpcServer.GracefulStop()
	_ = httpServer.Shutdown(shutdownCtx)
	_ = metricsServer.Shutdown(shutdownCtx)
	log.Info("shutdown complete")
	return nil
}

// loggingInterceptor logs each unary RPC with its latency and status.
func loggingInterceptor(log interface {
	Info(string, ...any)
}) grpc.UnaryServerInterceptor {
	return func(ctx context.Context, req any, info *grpc.UnaryServerInfo, handler grpc.UnaryHandler) (any, error) {
		start := time.Now()
		resp, err := handler(ctx, req)
		log.Info("grpc call", "method", info.FullMethod, "duration_ms", time.Since(start).Milliseconds(), "error", err != nil)
		return resp, err
	}
}
