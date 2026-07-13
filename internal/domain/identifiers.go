package domain

import "fmt"

// OrderID is the broker-assigned unique identifier for an order.
type OrderID string

// ClientOrderID is the caller-supplied idempotency key. Two place-order requests
// with the same ClientOrderID for the same account refer to the same order.
type ClientOrderID string

// AccountID identifies the brokerage account the order belongs to.
type AccountID string

// Symbol is a tradable instrument symbol (e.g. "AAPL").
type Symbol string

// Validate checks that the symbol is a plausible, non-empty ticker.
func (s Symbol) Validate() error {
	if len(s) == 0 || len(s) > 12 {
		return fmt.Errorf("%w: symbol %q length must be 1..12", ErrInvalidOrder, string(s))
	}
	for _, r := range s {
		isUpper := r >= 'A' && r <= 'Z'
		isDigit := r >= '0' && r <= '9'
		if !isUpper && !isDigit && r != '.' && r != '-' {
			return fmt.Errorf("%w: symbol %q has invalid rune %q", ErrInvalidOrder, string(s), r)
		}
	}
	return nil
}
