package logging

import (
	"context"
	"encoding/json"
	"log"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"go.opentelemetry.io/otel/trace"
)

func fileLogger(t *testing.T, options Options) (*slog.Logger, func() []map[string]any) {
	t.Helper()
	options.File = filepath.Join(t.TempDir(), "api.json")
	logger, err := New(options)
	if err != nil {
		t.Fatal(err)
	}
	return logger, func() []map[string]any {
		raw, err := os.ReadFile(options.File)
		if err != nil {
			t.Fatal(err)
		}
		var records []map[string]any
		for _, line := range strings.Split(strings.TrimSpace(string(raw)), "\n") {
			var record map[string]any
			if err := json.Unmarshal([]byte(line), &record); err != nil {
				t.Fatalf("not JSON: %q", line)
			}
			records = append(records, record)
		}
		return records
	}
}

func TestTraceRecordsMatchCollectorContract(t *testing.T) {
	logger, read := fileLogger(t, Options{Environment: "production"})
	ctx := trace.ContextWithSpanContext(WithRequestID(context.Background(), "req_safe"),
		trace.NewSpanContext(trace.SpanContextConfig{TraceID: trace.TraceID{1}, SpanID: trace.SpanID{2}}))
	logger.DebugContext(ctx, "hidden")
	logger.InfoContext(ctx, "info", slog.String("code", "x"), slog.Duration("latency", 1500*time.Millisecond))
	logger.WarnContext(ctx, "warn")
	logger.ErrorContext(ctx, "error")
	records := read()
	if len(records) != 3 {
		t.Fatalf("records=%v", records)
	}
	for i, level := range []string{"info", "warn", "error"} {
		// Alloy reads level, ts (Unix seconds), trace_id and span_id by name.
		record := records[i]
		if _, ok := record["ts"].(float64); !ok || record["level"] != level || record["msg"] != level ||
			record["trace_id"] != "01000000000000000000000000000000" || record["span_id"] != "0200000000000000" ||
			record["request_id"] != "req_safe" {
			t.Fatalf("record=%v", record)
		}
		if caller, _ := record["caller"].(string); !strings.Contains(caller, "logger_test.go") {
			t.Fatalf("caller must be the logging code, got %q", caller)
		}
	}
	if records[0]["code"] != "x" || records[0]["latency"] != 1.5 {
		t.Fatalf("caller fields lost or latency not in seconds: %v", records[0])
	}
}

func TestLevels(t *testing.T) {
	for _, test := range []struct {
		level, environment string
		want               slog.Level
	}{
		{"", "production", slog.LevelInfo},
		{"", "development", slog.LevelDebug},
		{"debug", "production", slog.LevelDebug},
		{"info", "development", slog.LevelInfo},
		{"warn", "", slog.LevelWarn},
		{"error", "", slog.LevelError},
	} {
		if got, err := ParseLevel(test.level, test.environment); err != nil || got != test.want {
			t.Errorf("ParseLevel(%q, %q) = %v, %v", test.level, test.environment, got, err)
		}
	}
	if _, err := New(Options{Level: "verbose"}); err == nil {
		t.Fatal("unknown level accepted")
	}

	logger, read := fileLogger(t, Options{Level: "debug", Environment: "production"})
	logger.Debug("1")
	logger.Info("2")
	logger.Warn("3")
	logger.Error("4")
	if records := read(); len(records) != 4 {
		t.Fatalf("records=%v", records)
	}
}

func TestRepeatedFailuresAreNotSampled(t *testing.T) {
	logger, read := fileLogger(t, Options{Environment: "production"})
	for range 300 {
		logger.Error("same failure")
	}
	if got := len(read()); got != 300 {
		t.Fatalf("kept %d of 300 records", got)
	}
}

func TestRedirectStdLog(t *testing.T) {
	logger, read := fileLogger(t, Options{Environment: "production"})
	restore := RedirectStdLog(logger)
	log.Print("telemetry export failed")
	restore()
	if records := read(); len(records) != 1 || records[0]["level"] != "warn" || records[0]["msg"] != "telemetry export failed" {
		t.Fatalf("records=%v", records)
	}
}

func TestInvalidLogFile(t *testing.T) {
	if _, err := New(Options{File: filepath.Join(t.TempDir(), "missing", "api.json")}); err == nil {
		t.Fatal("expected invalid output path error")
	}
	NewNop().Error("discarded")
}
