// Package config loads and validates runtime configuration from the environment
// (twelve-factor). It centralises all tunables so the composition root can wire
// the app from a single validated struct.
package config

import (
	"fmt"
	"os"
	"strconv"
	"time"
)

// Config is the fully-resolved runtime configuration.
type Config struct {
	Service        string
	Version        string
	Environment    string
	LogLevel       string
	GRPCAddr       string
	HTTPAddr       string
	MetricsAddr    string
	OTLPEndpoint   string
	TraceRatio     float64
	RequestTimeout time.Duration
	VenueTimeout   time.Duration
	RatePerSecond  float64
	RateBurst      int
	AIEnabled      bool
	AIEndpoint     string
	AIAPIKey       string
	ShutdownGrace  time.Duration
}

// Load reads configuration from environment variables, applying documented
// defaults and validating invariants.
func Load() (Config, error) {
	c := Config{
		Service:        getEnv("SERVICE_NAME", "brokercore"),
		Version:        getEnv("SERVICE_VERSION", "0.1.0"),
		Environment:    getEnv("ENVIRONMENT", "development"),
		LogLevel:       getEnv("LOG_LEVEL", "info"),
		GRPCAddr:       getEnv("GRPC_ADDR", ":9090"),
		HTTPAddr:       getEnv("HTTP_ADDR", ":8080"),
		MetricsAddr:    getEnv("METRICS_ADDR", ":9091"),
		OTLPEndpoint:   getEnv("OTLP_ENDPOINT", ""),
		TraceRatio:     getEnvFloat("TRACE_RATIO", 0.1),
		RequestTimeout: getEnvDuration("REQUEST_TIMEOUT", 5*time.Second),
		VenueTimeout:   getEnvDuration("VENUE_TIMEOUT", 2*time.Second),
		RatePerSecond:  getEnvFloat("RATE_PER_SECOND", 500),
		RateBurst:      getEnvInt("RATE_BURST", 100),
		AIEnabled:      getEnvBool("AI_ENABLED", true),
		AIEndpoint:     getEnv("AI_ENDPOINT", ""),
		AIAPIKey:       getEnv("AI_API_KEY", ""),
		ShutdownGrace:  getEnvDuration("SHUTDOWN_GRACE", 15*time.Second),
	}
	return c, c.validate()
}

// validate enforces cross-field invariants.
func (c Config) validate() error {
	if c.RatePerSecond <= 0 {
		return fmt.Errorf("RATE_PER_SECOND must be > 0")
	}
	if c.RateBurst <= 0 {
		return fmt.Errorf("RATE_BURST must be > 0")
	}
	if c.RequestTimeout <= 0 {
		return fmt.Errorf("REQUEST_TIMEOUT must be > 0")
	}
	return nil
}

func getEnv(key, def string) string {
	if v, ok := os.LookupEnv(key); ok && v != "" {
		return v
	}
	return def
}

func getEnvInt(key string, def int) int {
	if v, ok := os.LookupEnv(key); ok {
		if n, err := strconv.Atoi(v); err == nil {
			return n
		}
	}
	return def
}

func getEnvFloat(key string, def float64) float64 {
	if v, ok := os.LookupEnv(key); ok {
		if f, err := strconv.ParseFloat(v, 64); err == nil {
			return f
		}
	}
	return def
}

func getEnvBool(key string, def bool) bool {
	if v, ok := os.LookupEnv(key); ok {
		if b, err := strconv.ParseBool(v); err == nil {
			return b
		}
	}
	return def
}

func getEnvDuration(key string, def time.Duration) time.Duration {
	if v, ok := os.LookupEnv(key); ok {
		if d, err := time.ParseDuration(v); err == nil {
			return d
		}
	}
	return def
}
