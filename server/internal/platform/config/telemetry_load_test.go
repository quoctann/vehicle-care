package config

import (
	"testing"

	"github.com/caarlos0/env/v11"
)

func TestTelemetryConfigEnvironment(t *testing.T) {
	for _, key := range []string{"DB_HOST", "DB_USER", "DB_PASSWORD", "DB_NAME"} {
		t.Setenv(key, "test")
	}
	t.Setenv("OTEL_ENABLED", "true")
	t.Setenv("OTEL_SERVICE_NAME", "test-api")
	t.Setenv("LOG_FILE", "test.json")
	t.Setenv("LOG_LEVEL", "warn")
	var cfg Config
	if err := env.Parse(&cfg); err != nil {
		t.Fatal(err)
	}
	if !cfg.Observability.Enabled || cfg.Observability.ServiceName != "test-api" || cfg.LogFile != "test.json" || cfg.LogLevel != "warn" {
		t.Fatal("telemetry configuration not loaded")
	}

	if _, err := Load(); err != nil {
		t.Fatalf("valid configuration rejected: %v", err)
	}
	t.Setenv("LOG_LEVEL", "verbose")
	if _, err := Load(); err == nil {
		t.Fatal("unknown LOG_LEVEL must stop startup")
	}
}
