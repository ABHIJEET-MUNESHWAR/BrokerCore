package restapi

import (
	"strconv"
	"strings"

	"github.com/ABHIJEET-MUNESHWAR/BrokerCore/internal/domain"
)

// parseSide maps a case-insensitive string to a domain Side (0 if unknown, which
// the domain rejects at construction).
func parseSide(s string) domain.Side {
	switch strings.ToUpper(strings.TrimSpace(s)) {
	case "BUY":
		return domain.SideBuy
	case "SELL":
		return domain.SideSell
	default:
		return 0
	}
}

func parseType(s string) domain.OrderType {
	switch strings.ToUpper(strings.TrimSpace(s)) {
	case "MARKET":
		return domain.OrderTypeMarket
	case "LIMIT":
		return domain.OrderTypeLimit
	default:
		return 0
	}
}

func parseTIF(s string) domain.TimeInForce {
	switch strings.ToUpper(strings.TrimSpace(s)) {
	case "DAY":
		return domain.TIFDay
	case "GTC":
		return domain.TIFGoodTillCancel
	case "IOC":
		return domain.TIFImmediateOrCancel
	case "FOK":
		return domain.TIFFillOrKill
	default:
		return 0
	}
}

// parseIntDefault parses s as an int, returning def on any error.
func parseIntDefault(s string, def int) int {
	if s == "" {
		return def
	}
	n, err := strconv.Atoi(s)
	if err != nil {
		return def
	}
	return n
}
