// Package logging configures structured, leveled application logging. Records
// are one JSON object per line on stdout, which Alloy ships to Loki; request
// logs carry the trace_id/span_id that link them to traces in Tempo.
package logging

import (
	"context"
	"fmt"

	"go.uber.org/zap"
	"go.uber.org/zap/zapcore"
)

// Options configures New. The zero value logs everything to stdout.
type Options struct {
	// Level is debug, info, warn or error. Empty means info in production and
	// debug elsewhere.
	Level       string
	Environment string
	// File optionally duplicates records to an operator-managed file. The parent
	// directory must exist; operators must configure external log rotation.
	File string
}

// Logger writes leveled records. Use the Trace methods wherever a request
// context is available, and the plain ones only for process lifecycle events.
//
// Pass fixed messages and bounded fields. Never log emails, tokens, credentials
// or raw dependency errors: every record is retained in Loki.
type Logger struct {
	zap *zap.Logger
}

// ParseLevel accepts the four supported levels; empty selects the default for
// the environment.
func ParseLevel(level, environment string) (zapcore.Level, error) {
	switch level {
	case "":
		if environment == "production" {
			return zapcore.InfoLevel, nil
		}
		return zapcore.DebugLevel, nil
	case "debug":
		return zapcore.DebugLevel, nil
	case "info":
		return zapcore.InfoLevel, nil
	case "warn":
		return zapcore.WarnLevel, nil
	case "error":
		return zapcore.ErrorLevel, nil
	default:
		return 0, fmt.Errorf("LOG_LEVEL must be debug, info, warn or error")
	}
}

// New creates a JSON logger suitable for container log collection.
func New(options Options) (*Logger, error) {
	level, err := ParseLevel(options.Level, options.Environment)
	if err != nil {
		return nil, err
	}
	cfg := zap.NewProductionConfig()
	cfg.Level = zap.NewAtomicLevelAt(level)
	// Stack traces are not needed for collector correlation and can expose paths.
	cfg.DisableStacktrace = true
	// Zap would silently drop repeated messages, which hides failure bursts.
	cfg.Sampling = nil
	cfg.OutputPaths = []string{"stdout"}
	if options.File != "" {
		cfg.OutputPaths = append(cfg.OutputPaths, options.File)
	}
	base, err := cfg.Build()
	if err != nil {
		return nil, err
	}
	return FromZap(base), nil
}

// FromZap wraps an existing zap logger, mainly an observer in tests.
func FromZap(base *zap.Logger) *Logger {
	// Skip this package's frame so "caller" points at the logging code.
	return &Logger{zap: base.WithOptions(zap.AddCallerSkip(1))}
}

// NewNop returns a logger that discards everything.
func NewNop() *Logger { return FromZap(zap.NewNop()) }

func (l *Logger) Debug(msg string, fields ...zap.Field) { l.zap.Debug(msg, fields...) }
func (l *Logger) Info(msg string, fields ...zap.Field)  { l.zap.Info(msg, fields...) }
func (l *Logger) Warn(msg string, fields ...zap.Field)  { l.zap.Warn(msg, fields...) }
func (l *Logger) Error(msg string, fields ...zap.Field) { l.zap.Error(msg, fields...) }

// TraceDebug and its siblings add the request and trace IDs held by ctx.
func (l *Logger) TraceDebug(ctx context.Context, msg string, fields ...zap.Field) {
	l.zap.Debug(msg, withContext(ctx, fields)...)
}

func (l *Logger) TraceInfo(ctx context.Context, msg string, fields ...zap.Field) {
	l.zap.Info(msg, withContext(ctx, fields)...)
}

func (l *Logger) TraceWarn(ctx context.Context, msg string, fields ...zap.Field) {
	l.zap.Warn(msg, withContext(ctx, fields)...)
}

func (l *Logger) TraceError(ctx context.Context, msg string, fields ...zap.Field) {
	l.zap.Error(msg, withContext(ctx, fields)...)
}

func withContext(ctx context.Context, fields []zap.Field) []zap.Field {
	return append(ContextFields(ctx), fields...)
}

// RedirectStdLog turns output of the standard log package (net/http, OTel
// diagnostics) into JSON warnings. The returned function restores it.
func (l *Logger) RedirectStdLog() (func(), error) {
	return zap.RedirectStdLogAt(l.zap, zapcore.WarnLevel)
}

// Sync flushes buffered records.
func (l *Logger) Sync() error { return l.zap.Sync() }
