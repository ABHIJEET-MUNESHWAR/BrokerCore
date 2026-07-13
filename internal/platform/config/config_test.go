package config

import (
	"testing"
	"time"
)

func TestLoad_Defaults(t *testing.T) {
	// No env set: defaults apply and validate.
	c, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if c.Service != "brokercore" || c.GRPCAddr != ":9090" {
		t.Fatalf("unexpected defaults: %+v", c)
	}
	if c.RequestTimeout != 5*time.Second {
		t.Fatalf("want 5s default request timeout, got %s", c.RequestTimeout)
	}
}

func TestLoad_OverridesFromEnv(t *testing.T) {
	t.Setenv("SERVICE_NAME", "custom")
	t.Setenv("RATE_PER_SECOND", "1000")
	t.Setenv("RATE_BURST", "200")
	t.Setenv("VENUE_TIMEOUT", "750ms")
	t.Setenv("AI_ENABLED", "false")
	c, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if c.Service != "custom" || c.RatePerSecond != 1000 || c.RateBurst != 200 {
		t.Fatalf("env overrides not applied: %+v", c)
	}
	if c.VenueTimeout != 750*time.Millisecond {
		t.Fatalf("want 750ms, got %s", c.VenueTimeout)
	}
	if c.AIEnabled {
		t.Fatalf("AI_ENABLED=false should disable AI")
	}
}

func TestLoad_ValidationFailure(t *testing.T) {
	t.Setenv("RATE_PER_SECOND", "0")
	if _, err := Load(); err == nil {
		t.Fatalf("want validation error for RATE_PER_SECOND=0")
	}
}
