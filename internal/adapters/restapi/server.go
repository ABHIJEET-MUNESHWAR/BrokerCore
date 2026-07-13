// Package restapi provides a REST/JSON facade over the same application service
// as the gRPC API. Alpaca's brokerage stack exposes both gRPC and REST, so
// BrokerCore does too: gRPC for internal service-to-service calls and REST for
// external/browser clients. A token-bucket rate limiter and panic-recovery
// middleware guard the surface.
package restapi

import (
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"time"

	"github.com/ABHIJEET-MUNESHWAR/BrokerCore/internal/app"
	"github.com/ABHIJEET-MUNESHWAR/BrokerCore/internal/domain"
	"github.com/ABHIJEET-MUNESHWAR/BrokerCore/internal/ports"
	"golang.org/x/time/rate"
)

// Server is the REST adapter.
type Server struct {
	svc     *app.OrderService
	log     *slog.Logger
	limiter *rate.Limiter
	ready   func() bool
}

// Config configures the REST server.
type Config struct {
	RatePerSecond float64
	Burst         int
	Logger        *slog.Logger
	Ready         func() bool
}

// NewServer builds the REST adapter and its rate limiter.
func NewServer(svc *app.OrderService, cfg Config) *Server {
	if cfg.Logger == nil {
		cfg.Logger = slog.Default()
	}
	if cfg.Ready == nil {
		cfg.Ready = func() bool { return true }
	}
	return &Server{
		svc:     svc,
		log:     cfg.Logger,
		limiter: rate.NewLimiter(rate.Limit(cfg.RatePerSecond), cfg.Burst),
		ready:   cfg.Ready,
	}
}

// Handler builds the HTTP handler with routes and middleware applied.
func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("POST /v1/orders", s.handlePlace)
	mux.HandleFunc("GET /v1/orders/{id}", s.handleGet)
	mux.HandleFunc("POST /v1/orders/{id}/cancel", s.handleCancel)
	mux.HandleFunc("POST /v1/orders/{id}/settle", s.handleSettle)
	mux.HandleFunc("GET /v1/accounts/{account}/orders", s.handleList)
	mux.HandleFunc("GET /healthz", s.handleHealth)
	mux.HandleFunc("GET /readyz", s.handleReady)
	return s.recover(s.rateLimit(mux))
}

// rateLimit rejects requests that exceed the token-bucket budget with 429.
func (s *Server) rateLimit(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/healthz" || r.URL.Path == "/readyz" {
			next.ServeHTTP(w, r)
			return
		}
		if !s.limiter.Allow() {
			writeError(w, http.StatusTooManyRequests, "rate_limited", "too many requests")
			return
		}
		next.ServeHTTP(w, r)
	})
}

// recover converts panics into 500s so one bad request cannot crash the process.
func (s *Server) recover(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer func() {
			if rec := recover(); rec != nil {
				s.log.Error("panic in handler", "err", rec, "path", r.URL.Path)
				writeError(w, http.StatusInternalServerError, "internal", "internal error")
			}
		}()
		next.ServeHTTP(w, r)
	})
}

type placeRequest struct {
	ClientOrderID string `json:"client_order_id"`
	AccountID     string `json:"account_id"`
	Symbol        string `json:"symbol"`
	Side          string `json:"side"`
	Type          string `json:"type"`
	TimeInForce   string `json:"time_in_force"`
	Quantity      int64  `json:"quantity"`
	LimitPrice    *struct {
		Currency   string `json:"currency"`
		MinorUnits int64  `json:"minor_units"`
	} `json:"limit_price,omitempty"`
}

func (s *Server) handlePlace(w http.ResponseWriter, r *http.Request) {
	var req placeRequest
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "bad_json", err.Error())
		return
	}
	cmd := app.PlaceOrderCommand{
		ClientID: domain.ClientOrderID(req.ClientOrderID),
		Account:  domain.AccountID(req.AccountID),
		Symbol:   domain.Symbol(req.Symbol),
		Side:     parseSide(req.Side),
		Type:     parseType(req.Type),
		TIF:      parseTIF(req.TimeInForce),
		Quantity: req.Quantity,
	}
	if req.LimitPrice != nil {
		cmd.Currency = domain.CurrencyCode(req.LimitPrice.Currency)
		cmd.PriceMinor = req.LimitPrice.MinorUnits
	}
	res, err := s.svc.PlaceOrder(r.Context(), cmd)
	if err != nil {
		writeDomainError(w, err)
		return
	}
	resp := map[string]any{"order": snapshotToJSON(res.Order)}
	if res.Insight != nil {
		resp["insight"] = res.Insight
	}
	writeJSON(w, http.StatusCreated, resp)
}

func (s *Server) handleGet(w http.ResponseWriter, r *http.Request) {
	snap, err := s.svc.GetOrder(r.Context(), domain.OrderID(r.PathValue("id")))
	if err != nil {
		writeDomainError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, snapshotToJSON(snap))
}

func (s *Server) handleCancel(w http.ResponseWriter, r *http.Request) {
	snap, err := s.svc.CancelOrder(r.Context(), domain.OrderID(r.PathValue("id")))
	if err != nil {
		writeDomainError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, snapshotToJSON(snap))
}

func (s *Server) handleSettle(w http.ResponseWriter, r *http.Request) {
	snap, err := s.svc.SettleOrder(r.Context(), domain.OrderID(r.PathValue("id")))
	if err != nil {
		writeDomainError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, snapshotToJSON(snap))
}

func (s *Server) handleList(w http.ResponseWriter, r *http.Request) {
	limit := parseIntDefault(r.URL.Query().Get("limit"), 50)
	offset := parseIntDefault(r.URL.Query().Get("offset"), 0)
	snaps, err := s.svc.ListOrders(r.Context(), domain.AccountID(r.PathValue("account")), limit, offset)
	if err != nil {
		writeDomainError(w, err)
		return
	}
	out := make([]map[string]any, len(snaps))
	for i, snap := range snaps {
		out[i] = snapshotToJSON(snap)
	}
	writeJSON(w, http.StatusOK, map[string]any{"orders": out})
}

func (s *Server) handleHealth(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

func (s *Server) handleReady(w http.ResponseWriter, _ *http.Request) {
	if !s.ready() {
		writeError(w, http.StatusServiceUnavailable, "not_ready", "dependencies not ready")
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "ready"})
}

// writeDomainError maps a domain/port error to an HTTP status + JSON error body.
func writeDomainError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, ports.ErrNotFound):
		writeError(w, http.StatusNotFound, "not_found", err.Error())
	case errors.Is(err, ports.ErrDuplicate):
		writeError(w, http.StatusConflict, "duplicate", err.Error())
	case errors.Is(err, ports.ErrVersionConflict):
		writeError(w, http.StatusConflict, "version_conflict", err.Error())
	case errors.Is(err, domain.ErrInvalidOrder), errors.Is(err, domain.ErrInvalidMoney):
		writeError(w, http.StatusBadRequest, "invalid_argument", err.Error())
	case errors.Is(err, domain.ErrInvalidTransition), errors.Is(err, domain.ErrTerminalState):
		writeError(w, http.StatusConflict, "invalid_state", err.Error())
	default:
		writeError(w, http.StatusInternalServerError, "internal", err.Error())
	}
}

func writeJSON(w http.ResponseWriter, code int, body any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(body)
}

func writeError(w http.ResponseWriter, code int, kind, msg string) {
	writeJSON(w, code, map[string]any{"error": map[string]string{"code": kind, "message": msg}})
}

func snapshotToJSON(s domain.Snapshot) map[string]any {
	m := map[string]any{
		"id":              string(s.ID),
		"client_order_id": string(s.ClientID),
		"account_id":      string(s.Account),
		"symbol":          string(s.Symbol),
		"side":            s.Side.String(),
		"type":            s.Type.String(),
		"time_in_force":   s.TIF.String(),
		"quantity":        s.Quantity,
		"filled_quantity": s.FilledQty,
		"state":           s.State.String(),
		"venue":           s.Venue,
		"version":         s.Version,
		"reject_code":     s.RejectCode,
		"created_at":      s.CreatedAt.Format(time.RFC3339Nano),
		"updated_at":      s.UpdatedAt.Format(time.RFC3339Nano),
	}
	if s.LimitPrice.Currency() != "" {
		m["limit_price"] = map[string]any{"currency": string(s.LimitPrice.Currency()), "minor_units": s.LimitPrice.Minor()}
	}
	if s.AvgFillPrice.Currency() != "" {
		m["avg_fill_price"] = map[string]any{"currency": string(s.AvgFillPrice.Currency()), "minor_units": s.AvgFillPrice.Minor()}
	}
	return m
}
