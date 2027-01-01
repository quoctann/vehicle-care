// Package logging configures structured, leveled application logging. Records
// are one JSON object per line on stdout, which Alloy ships to Loki; request
// logs carry the trace_id/span_id that link them to traces in Tempo.
//
// The rest of the code depends only on *slog.Logger from the standard library.
// Pass a request context whenever there is one (ErrorContext, LogAttrs): the
// handler adds its request and trace IDs. Use fixed messages and bounded
// fields, and never log emails, tokens, credentials or raw dependency errors:
// every record is retained in Loki.
package logging

import (
	"context"
	"fmt"
	"io"
	"log"
	"log/slog"
	"os"
	"path/filepath"
	"strconv"
	"strings"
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

// ParseLevel accepts the four supported levels; empty selects the default for
// the environment.
func ParseLevel(level, environment string) (slog.Level, error) {
	switch level {
	case "":
		if environment == "production" {
			return slog.LevelInfo, nil
		}
		return slog.LevelDebug, nil
	case "debug":
		return slog.LevelDebug, nil
	case "info":
		return slog.LevelInfo, nil
	case "warn":
		return slog.LevelWarn, nil
	case "error":
		return slog.LevelError, nil
	default:
		return 0, fmt.Errorf("LOG_LEVEL must be debug, info, warn or error")
	}
}

// New creates a JSON logger suitable for container log collection. Records are
// written at once, so there is nothing to flush at shutdown.
func New(options Options) (*slog.Logger, error) {
	level, err := ParseLevel(options.Level, options.Environment)
	if err != nil {
		return nil, err
	}
	output := io.Writer(os.Stdout)
	if options.File != "" {
		file, err := os.OpenFile(options.File, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o666)
		if err != nil {
			return nil, err
		}
		output = io.MultiWriter(os.Stdout, file)
	}
	return slog.New(NewHandler(output, level)), nil
}

// NewHandler writes the record format that the collectors and dashboards read:
// ts in Unix seconds, lowercase level, short caller, and durations in seconds.
func NewHandler(w io.Writer, level slog.Leveler) slog.Handler {
	return contextHandler{slog.NewJSONHandler(w, &slog.HandlerOptions{
		AddSource:   true,
		Level:       level,
		ReplaceAttr: collectorFormat,
	})}
}

func collectorFormat(groups []string, attr slog.Attr) slog.Attr {
	if attr.Value.Kind() == slog.KindDuration {
		return slog.Float64(attr.Key, attr.Value.Duration().Seconds())
	}
	if len(groups) > 0 {
		return attr
	}
	switch attr.Key {
	case slog.TimeKey:
		if attr.Value.Kind() == slog.KindTime {
			return slog.Float64("ts", float64(attr.Value.Time().UnixMicro())/1e6)
		}
	case slog.LevelKey:
		if level, ok := attr.Value.Any().(slog.Level); ok {
			return slog.String(slog.LevelKey, strings.ToLower(level.String()))
		}
	case slog.SourceKey:
		if source, ok := attr.Value.Any().(*slog.Source); ok {
			if source == nil || source.File == "" {
				return slog.Attr{}
			}
			directory, file := filepath.Split(source.File)
			return slog.String("caller", filepath.Base(directory)+"/"+file+":"+strconv.Itoa(source.Line))
		}
	}
	return attr
}

// contextHandler adds the correlation fields held by the record's context.
type contextHandler struct{ slog.Handler }

func (h contextHandler) Handle(ctx context.Context, record slog.Record) error {
	if attrs := ContextAttrs(ctx); len(attrs) > 0 {
		record = record.Clone()
		record.AddAttrs(attrs...)
	}
	return h.Handler.Handle(ctx, record)
}

func (h contextHandler) WithAttrs(attrs []slog.Attr) slog.Handler {
	return contextHandler{h.Handler.WithAttrs(attrs)}
}

func (h contextHandler) WithGroup(name string) slog.Handler {
	return contextHandler{h.Handler.WithGroup(name)}
}

// NewNop returns a logger that discards everything.
func NewNop() *slog.Logger { return slog.New(slog.DiscardHandler) }

// RedirectStdLog turns output of the standard log package (net/http, OTel
// diagnostics) into JSON warnings. The returned function restores it.
func RedirectStdLog(logger *slog.Logger) func() {
	writer, flags, prefix := log.Writer(), log.Flags(), log.Prefix()
	log.SetOutput(slog.NewLogLogger(logger.Handler(), slog.LevelWarn).Writer())
	log.SetFlags(0)
	log.SetPrefix("")
	return func() {
		log.SetOutput(writer)
		log.SetFlags(flags)
		log.SetPrefix(prefix)
	}
}
