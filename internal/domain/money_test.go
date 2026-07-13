package domain

import (
	"errors"
	"testing"
)

func TestNewMoney_Validation(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name     string
		currency CurrencyCode
		minor    int64
		wantErr  error
	}{
		{"valid usd", "USD", 100, nil},
		{"valid sgd negative", "SGD", -50, nil},
		{"too short", "US", 100, ErrInvalidMoney},
		{"too long", "USDD", 100, ErrInvalidMoney},
		{"lowercase", "usd", 100, ErrInvalidMoney},
		{"digits", "US1", 100, ErrInvalidMoney},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			_, err := NewMoney(tc.currency, tc.minor)
			if tc.wantErr == nil && err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if tc.wantErr != nil && !errors.Is(err, tc.wantErr) {
				t.Fatalf("want %v, got %v", tc.wantErr, err)
			}
		})
	}
}

func TestMoney_Add(t *testing.T) {
	t.Parallel()
	a := MustMoney("USD", 100)
	b := MustMoney("USD", 250)
	sum, err := a.Add(b)
	if err != nil {
		t.Fatal(err)
	}
	if sum.Minor() != 350 {
		t.Fatalf("want 350, got %d", sum.Minor())
	}
}

func TestMoney_Add_CurrencyMismatch(t *testing.T) {
	t.Parallel()
	a := MustMoney("USD", 100)
	b := MustMoney("SGD", 250)
	if _, err := a.Add(b); !errors.Is(err, ErrCurrencyMismatch) {
		t.Fatalf("want currency mismatch, got %v", err)
	}
}

func TestMoney_Add_Overflow(t *testing.T) {
	t.Parallel()
	a := MustMoney("USD", 1<<62)
	b := MustMoney("USD", 1<<62)
	if _, err := a.Add(b); !errors.Is(err, ErrMoneyOverflow) {
		t.Fatalf("want overflow, got %v", err)
	}
}

func TestMoney_Sub(t *testing.T) {
	t.Parallel()
	a := MustMoney("USD", 500)
	b := MustMoney("USD", 200)
	diff, err := a.Sub(b)
	if err != nil {
		t.Fatal(err)
	}
	if diff.Minor() != 300 {
		t.Fatalf("want 300, got %d", diff.Minor())
	}
}

func TestMoney_MulInt(t *testing.T) {
	t.Parallel()
	price := MustMoney("USD", 10_000) // $100.00
	notional, err := price.MulInt(50)
	if err != nil {
		t.Fatal(err)
	}
	if notional.Minor() != 500_000 {
		t.Fatalf("want 500000, got %d", notional.Minor())
	}
}

func TestMoney_MulInt_Overflow(t *testing.T) {
	t.Parallel()
	price := MustMoney("USD", 1<<40)
	if _, err := price.MulInt(1 << 40); !errors.Is(err, ErrMoneyOverflow) {
		t.Fatalf("want overflow, got %v", err)
	}
}

func TestMoney_Cmp(t *testing.T) {
	t.Parallel()
	a := MustMoney("USD", 100)
	b := MustMoney("USD", 200)
	if c, _ := a.Cmp(b); c != -1 {
		t.Fatalf("want -1, got %d", c)
	}
	if c, _ := b.Cmp(a); c != 1 {
		t.Fatalf("want 1, got %d", c)
	}
	if c, _ := a.Cmp(a); c != 0 {
		t.Fatalf("want 0, got %d", c)
	}
}

func TestMoney_String(t *testing.T) {
	t.Parallel()
	if got := MustMoney("USD", 12345).String(); got != "USD123.45" {
		t.Fatalf("want USD123.45, got %s", got)
	}
	if got := MustMoney("USD", -5).String(); got != "-USD0.05" {
		t.Fatalf("want -USD0.05, got %s", got)
	}
}
