// Package grpcapi adapts the application service to the generated gRPC contract.
// It maps wire types to domain commands and domain errors to gRPC status codes,
// keeping transport concerns out of the core.
package grpcapi

import (
	"context"
	"errors"

	brokerv1 "github.com/ABHIJEET-MUNESHWAR/BrokerCore/gen/broker/v1"
	"github.com/ABHIJEET-MUNESHWAR/BrokerCore/internal/app"
	"github.com/ABHIJEET-MUNESHWAR/BrokerCore/internal/domain"
	"github.com/ABHIJEET-MUNESHWAR/BrokerCore/internal/ports"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

// Server implements brokerv1.OrderServiceServer by delegating to app.OrderService.
type Server struct {
	brokerv1.UnimplementedOrderServiceServer
	svc *app.OrderService
}

// NewServer wires the gRPC adapter to the application service.
func NewServer(svc *app.OrderService) *Server { return &Server{svc: svc} }

// PlaceOrder handles the PlaceOrder RPC.
func (s *Server) PlaceOrder(ctx context.Context, req *brokerv1.PlaceOrderRequest) (*brokerv1.PlaceOrderResponse, error) {
	cmd := app.PlaceOrderCommand{
		ClientID: domain.ClientOrderID(req.GetClientOrderId()),
		Account:  domain.AccountID(req.GetAccountId()),
		Symbol:   domain.Symbol(req.GetSymbol()),
		Side:     sideFromProto(req.GetSide()),
		Type:     typeFromProto(req.GetType()),
		TIF:      tifFromProto(req.GetTimeInForce()),
		Quantity: req.GetQuantity(),
	}
	if lp := req.GetLimitPrice(); lp != nil {
		cmd.Currency = domain.CurrencyCode(lp.GetCurrency())
		cmd.PriceMinor = lp.GetMinorUnits()
	}
	res, err := s.svc.PlaceOrder(ctx, cmd)
	if err != nil {
		return nil, toStatus(err)
	}
	resp := &brokerv1.PlaceOrderResponse{Order: orderToProto(res.Order)}
	if res.Insight != nil {
		resp.Insight = insightToProto(*res.Insight)
	}
	return resp, nil
}

// GetOrder handles the GetOrder RPC.
func (s *Server) GetOrder(ctx context.Context, req *brokerv1.GetOrderRequest) (*brokerv1.GetOrderResponse, error) {
	snap, err := s.svc.GetOrder(ctx, domain.OrderID(req.GetId()))
	if err != nil {
		return nil, toStatus(err)
	}
	return &brokerv1.GetOrderResponse{Order: orderToProto(snap)}, nil
}

// CancelOrder handles the CancelOrder RPC.
func (s *Server) CancelOrder(ctx context.Context, req *brokerv1.CancelOrderRequest) (*brokerv1.CancelOrderResponse, error) {
	snap, err := s.svc.CancelOrder(ctx, domain.OrderID(req.GetId()))
	if err != nil {
		return nil, toStatus(err)
	}
	return &brokerv1.CancelOrderResponse{Order: orderToProto(snap)}, nil
}

// SettleOrder handles the SettleOrder RPC.
func (s *Server) SettleOrder(ctx context.Context, req *brokerv1.SettleOrderRequest) (*brokerv1.SettleOrderResponse, error) {
	snap, err := s.svc.SettleOrder(ctx, domain.OrderID(req.GetId()))
	if err != nil {
		return nil, toStatus(err)
	}
	return &brokerv1.SettleOrderResponse{Order: orderToProto(snap)}, nil
}

// ListOrders handles the ListOrders RPC.
func (s *Server) ListOrders(ctx context.Context, req *brokerv1.ListOrdersRequest) (*brokerv1.ListOrdersResponse, error) {
	snaps, err := s.svc.ListOrders(ctx, domain.AccountID(req.GetAccountId()), int(req.GetLimit()), int(req.GetOffset()))
	if err != nil {
		return nil, toStatus(err)
	}
	out := &brokerv1.ListOrdersResponse{Orders: make([]*brokerv1.Order, len(snaps))}
	for i, snap := range snaps {
		out.Orders[i] = orderToProto(snap)
	}
	return out, nil
}

// toStatus maps domain/port errors to canonical gRPC status codes.
func toStatus(err error) error {
	switch {
	case errors.Is(err, ports.ErrNotFound):
		return status.Error(codes.NotFound, err.Error())
	case errors.Is(err, ports.ErrDuplicate):
		return status.Error(codes.AlreadyExists, err.Error())
	case errors.Is(err, ports.ErrVersionConflict):
		return status.Error(codes.Aborted, err.Error())
	case errors.Is(err, domain.ErrInvalidOrder),
		errors.Is(err, domain.ErrInvalidMoney),
		errors.Is(err, domain.ErrCurrencyMismatch):
		return status.Error(codes.InvalidArgument, err.Error())
	case errors.Is(err, domain.ErrInvalidTransition),
		errors.Is(err, domain.ErrTerminalState),
		errors.Is(err, domain.ErrOverfill):
		return status.Error(codes.FailedPrecondition, err.Error())
	case errors.Is(err, context.DeadlineExceeded):
		return status.Error(codes.DeadlineExceeded, err.Error())
	default:
		return status.Error(codes.Internal, err.Error())
	}
}
