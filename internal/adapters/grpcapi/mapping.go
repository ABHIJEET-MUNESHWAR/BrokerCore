package grpcapi

import (
	"time"

	brokerv1 "github.com/ABHIJEET-MUNESHWAR/BrokerCore/gen/broker/v1"
	"github.com/ABHIJEET-MUNESHWAR/BrokerCore/internal/domain"
	"github.com/ABHIJEET-MUNESHWAR/BrokerCore/internal/ports"
)

// sideFromProto maps a wire Side to the domain Side.
func sideFromProto(s brokerv1.Side) domain.Side {
	switch s {
	case brokerv1.Side_SIDE_BUY:
		return domain.SideBuy
	case brokerv1.Side_SIDE_SELL:
		return domain.SideSell
	default:
		return 0
	}
}

func sideToProto(s domain.Side) brokerv1.Side {
	switch s {
	case domain.SideBuy:
		return brokerv1.Side_SIDE_BUY
	case domain.SideSell:
		return brokerv1.Side_SIDE_SELL
	default:
		return brokerv1.Side_SIDE_UNSPECIFIED
	}
}

func typeFromProto(t brokerv1.OrderType) domain.OrderType {
	switch t {
	case brokerv1.OrderType_ORDER_TYPE_MARKET:
		return domain.OrderTypeMarket
	case brokerv1.OrderType_ORDER_TYPE_LIMIT:
		return domain.OrderTypeLimit
	default:
		return 0
	}
}

func typeToProto(t domain.OrderType) brokerv1.OrderType {
	switch t {
	case domain.OrderTypeMarket:
		return brokerv1.OrderType_ORDER_TYPE_MARKET
	case domain.OrderTypeLimit:
		return brokerv1.OrderType_ORDER_TYPE_LIMIT
	default:
		return brokerv1.OrderType_ORDER_TYPE_UNSPECIFIED
	}
}

func tifFromProto(t brokerv1.TimeInForce) domain.TimeInForce {
	switch t {
	case brokerv1.TimeInForce_TIME_IN_FORCE_DAY:
		return domain.TIFDay
	case brokerv1.TimeInForce_TIME_IN_FORCE_GTC:
		return domain.TIFGoodTillCancel
	case brokerv1.TimeInForce_TIME_IN_FORCE_IOC:
		return domain.TIFImmediateOrCancel
	case brokerv1.TimeInForce_TIME_IN_FORCE_FOK:
		return domain.TIFFillOrKill
	default:
		return 0
	}
}

func tifToProto(t domain.TimeInForce) brokerv1.TimeInForce {
	switch t {
	case domain.TIFDay:
		return brokerv1.TimeInForce_TIME_IN_FORCE_DAY
	case domain.TIFGoodTillCancel:
		return brokerv1.TimeInForce_TIME_IN_FORCE_GTC
	case domain.TIFImmediateOrCancel:
		return brokerv1.TimeInForce_TIME_IN_FORCE_IOC
	case domain.TIFFillOrKill:
		return brokerv1.TimeInForce_TIME_IN_FORCE_FOK
	default:
		return brokerv1.TimeInForce_TIME_IN_FORCE_UNSPECIFIED
	}
}

func stateToProto(s domain.OrderState) brokerv1.OrderState {
	switch s {
	case domain.StatePending:
		return brokerv1.OrderState_ORDER_STATE_PENDING
	case domain.StateAccepted:
		return brokerv1.OrderState_ORDER_STATE_ACCEPTED
	case domain.StateRouted:
		return brokerv1.OrderState_ORDER_STATE_ROUTED
	case domain.StatePartiallyFilled:
		return brokerv1.OrderState_ORDER_STATE_PARTIALLY_FILLED
	case domain.StateFilled:
		return brokerv1.OrderState_ORDER_STATE_FILLED
	case domain.StateCancelled:
		return brokerv1.OrderState_ORDER_STATE_CANCELLED
	case domain.StateRejected:
		return brokerv1.OrderState_ORDER_STATE_REJECTED
	case domain.StateSettled:
		return brokerv1.OrderState_ORDER_STATE_SETTLED
	default:
		return brokerv1.OrderState_ORDER_STATE_UNSPECIFIED
	}
}

func moneyToProto(m domain.Money) *brokerv1.Money {
	if m.Currency() == "" {
		return nil
	}
	return &brokerv1.Money{Currency: string(m.Currency()), MinorUnits: m.Minor()}
}

// orderToProto maps a domain snapshot to the wire Order message.
func orderToProto(s domain.Snapshot) *brokerv1.Order {
	return &brokerv1.Order{
		Id:             string(s.ID),
		ClientOrderId:  string(s.ClientID),
		AccountId:      string(s.Account),
		Symbol:         string(s.Symbol),
		Side:           sideToProto(s.Side),
		Type:           typeToProto(s.Type),
		TimeInForce:    tifToProto(s.TIF),
		Quantity:       s.Quantity,
		FilledQuantity: s.FilledQty,
		LimitPrice:     moneyToProto(s.LimitPrice),
		AvgFillPrice:   moneyToProto(s.AvgFillPrice),
		State:          stateToProto(s.State),
		Venue:          s.Venue,
		Version:        s.Version,
		RejectCode:     s.RejectCode,
		CreatedAt:      s.CreatedAt.Format(time.RFC3339Nano),
		UpdatedAt:      s.UpdatedAt.Format(time.RFC3339Nano),
	}
}

// insightToProto maps an AI insight to the wire message.
func insightToProto(i ports.AIInsight) *brokerv1.AIInsight {
	return &brokerv1.AIInsight{
		Summary:        i.Summary,
		Recommendation: i.Recommendation,
		Confidence:     i.Confidence,
		Model:          i.Model,
	}
}
