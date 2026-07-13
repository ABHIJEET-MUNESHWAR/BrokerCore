// Package domain contains the pure business model for the brokerage order
// lifecycle. It has no dependencies on I/O, transport, or storage frameworks
// (hexagonal architecture / ports-and-adapters). Every invariant that can be
// pushed to compile time or guarded at construction time lives here.
package domain

import (
	"errors"
	"fmt"
	"math"
	"math/big"
)

// CurrencyCode is an ISO-4217 alphabetic currency code (e.g. "USD", "SGD").
// It is a newtype so a raw string can never be mistaken for a validated code.
type CurrencyCode string

// Validate reports whether the currency code is a plausible ISO-4217 code.
func (c CurrencyCode) Validate() error {
	if len(c) != 3 {
		return fmt.Errorf("%w: currency %q must be 3 letters", ErrInvalidMoney, string(c))
	}
	for _, r := range c {
		if r < 'A' || r > 'Z' {
			return fmt.Errorf("%w: currency %q must be uppercase A-Z", ErrInvalidMoney, string(c))
		}
	}
	return nil
}

// Money is an exact, overflow-safe monetary amount held as an integer number of
// minor units (e.g. cents). Money never uses floating point on the value path,
// so amounts always reconcile to the last minor unit.
type Money struct {
	currency CurrencyCode
	minor    int64 // amount in the currency's minor unit (e.g. 100 == $1.00)
}

// NewMoney constructs a validated Money value.
func NewMoney(currency CurrencyCode, minor int64) (Money, error) {
	if err := currency.Validate(); err != nil {
		return Money{}, err
	}
	return Money{currency: currency, minor: minor}, nil
}

// MustMoney is a test/seed helper that panics on invalid input. It must never be
// used on a runtime request path.
func MustMoney(currency CurrencyCode, minor int64) Money {
	m, err := NewMoney(currency, minor)
	if err != nil {
		panic(err)
	}
	return m
}

// Currency returns the money's currency code.
func (m Money) Currency() CurrencyCode { return m.currency }

// Minor returns the raw amount in minor units.
func (m Money) Minor() int64 { return m.minor }

// IsZero reports whether the amount is exactly zero.
func (m Money) IsZero() bool { return m.minor == 0 }

// IsNegative reports whether the amount is below zero.
func (m Money) IsNegative() bool { return m.minor < 0 }

// sameCurrency guards binary operations against mixing currencies.
func (m Money) sameCurrency(other Money) error {
	if m.currency != other.currency {
		return fmt.Errorf("%w: cannot combine %s and %s", ErrCurrencyMismatch, m.currency, other.currency)
	}
	return nil
}

// Add returns m+other, guarding against currency mismatch and int64 overflow.
func (m Money) Add(other Money) (Money, error) {
	if err := m.sameCurrency(other); err != nil {
		return Money{}, err
	}
	sum, err := addI64(m.minor, other.minor)
	if err != nil {
		return Money{}, err
	}
	return Money{currency: m.currency, minor: sum}, nil
}

// Sub returns m-other, guarding against currency mismatch and int64 overflow.
func (m Money) Sub(other Money) (Money, error) {
	if err := m.sameCurrency(other); err != nil {
		return Money{}, err
	}
	neg, err := negI64(other.minor)
	if err != nil {
		return Money{}, err
	}
	diff, err := addI64(m.minor, neg)
	if err != nil {
		return Money{}, err
	}
	return Money{currency: m.currency, minor: diff}, nil
}

// MulInt returns m*factor using a 128-bit intermediate (via math/big) so the
// multiplication of a unit price by a share quantity can never silently wrap.
func (m Money) MulInt(factor int64) (Money, error) {
	prod := new(big.Int).Mul(big.NewInt(m.minor), big.NewInt(factor))
	if !prod.IsInt64() {
		return Money{}, fmt.Errorf("%w: %d * %d overflows int64", ErrMoneyOverflow, m.minor, factor)
	}
	return Money{currency: m.currency, minor: prod.Int64()}, nil
}

// Cmp compares two same-currency amounts: -1 if m<other, 0 if equal, 1 if m>other.
func (m Money) Cmp(other Money) (int, error) {
	if err := m.sameCurrency(other); err != nil {
		return 0, err
	}
	switch {
	case m.minor < other.minor:
		return -1, nil
	case m.minor > other.minor:
		return 1, nil
	default:
		return 0, nil
	}
}

// String renders the amount with two-decimal display (documentation/logging only).
func (m Money) String() string {
	sign := ""
	v := m.minor
	if v < 0 {
		sign = "-"
		v = -v
	}
	return fmt.Sprintf("%s%s%d.%02d", sign, m.currency, v/100, v%100)
}

// addI64 adds two int64 values, returning ErrMoneyOverflow on wraparound.
func addI64(a, b int64) (int64, error) {
	if (b > 0 && a > math.MaxInt64-b) || (b < 0 && a < math.MinInt64-b) {
		return 0, fmt.Errorf("%w: %d + %d", ErrMoneyOverflow, a, b)
	}
	return a + b, nil
}

// negI64 negates an int64, guarding the math.MinInt64 edge case.
func negI64(a int64) (int64, error) {
	if a == math.MinInt64 {
		return 0, fmt.Errorf("%w: negate %d", ErrMoneyOverflow, a)
	}
	return -a, nil
}

// Sentinel errors for the money value object.
var (
	ErrInvalidMoney     = errors.New("invalid money")
	ErrCurrencyMismatch = errors.New("currency mismatch")
	ErrMoneyOverflow    = errors.New("money arithmetic overflow")
)
