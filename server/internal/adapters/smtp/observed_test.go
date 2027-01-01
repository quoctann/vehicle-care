package smtp

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/quoctann/vehicle-care/server/internal/application/user"
	"github.com/quoctann/vehicle-care/server/internal/platform/logging"
	"github.com/quoctann/vehicle-care/server/internal/platform/logging/logtest"
	"go.opentelemetry.io/otel"
	otelcodes "go.opentelemetry.io/otel/codes"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"
)

const secret = "SENTINEL_PRIVATE_MAIL_SECRET"

type stubSender struct{ err error }

func (s stubSender) Send(context.Context, user.MailMessage) error { return s.err }

func observe(t *testing.T, sender user.IMailer) (*Observed, *logtest.Records) {
	t.Helper()
	logger, logs := logtest.New(t, slog.LevelDebug)
	return Observe(sender, logger), logs
}

// record returns the level of the only entry and its own fields.
func record(t *testing.T, logs *logtest.Records) (string, map[string]any) {
	t.Helper()
	entries := logs.TakeAll()
	if len(entries) != 1 {
		t.Fatalf("entries=%d, want 1", len(entries))
	}
	fields := entries[0]
	if strings.Contains(fmt.Sprint(fields), secret) {
		t.Fatalf("secret leaked into log: %v", fields)
	}
	level, _ := fields["level"].(string)
	for _, key := range []string{"ts", "level", "msg", "caller", "latency"} {
		delete(fields, key)
	}
	return level, fields
}

func secretMessage() user.MailMessage {
	return user.MailMessage{To: secret + "@example.com", Subject: secret, Text: secret, HTML: secret, Purpose: "reset"}
}

func TestObservedSendOutcomes(t *testing.T) {
	ctx := logging.WithRequestID(context.Background(), "req_safe")
	for _, test := range []struct {
		name  string
		err   error
		level string
		want  map[string]any
	}{
		{"accepted", nil, "info", map[string]any{"code": "mail_accepted"}},
		{"unclassified", errors.New(secret), "error", map[string]any{"code": "mail_delivery_failed", "stage": "unknown", "reason": "unknown"}},
		{"timeout", &DeliveryError{Stage: "connect", Reason: "timeout"}, "error", map[string]any{"code": "mail_delivery_failed", "stage": "connect", "reason": "timeout"}},
		{"rejected", &DeliveryError{Stage: "auth", Reason: "rejected", Code: 535, EnhancedCode: "5.7.8"}, "error", map[string]any{"code": "mail_delivery_failed", "stage": "auth", "reason": "rejected", "smtp_code": float64(535), "smtp_enhanced_code": "5.7.8"}},
	} {
		t.Run(test.name, func(t *testing.T) {
			sender, logs := observe(t, stubSender{test.err})
			if err := sender.Send(ctx, secretMessage()); !errors.Is(err, test.err) {
				t.Fatalf("err=%v, want %v", err, test.err)
			}
			level, fields := record(t, logs)
			test.want["purpose"], test.want["request_id"] = "reset", "req_safe"
			if level != test.level || !reflect.DeepEqual(fields, test.want) {
				t.Fatalf("level=%v fields=%v, want %v %v", level, fields, test.level, test.want)
			}
		})
	}
}

func TestObservedSendBoundsPurposeAndReportsMissingHTML(t *testing.T) {
	sender, logs := observe(t, stubSender{})
	if err := sender.Send(context.Background(), user.MailMessage{To: secret, Text: secret, Purpose: secret}); err != nil {
		t.Fatal(err)
	}
	entries := logs.TakeAll()
	if len(entries) != 2 || entries[0]["level"] != "warn" || entries[0]["code"] != "mail_html_missing" || entries[0]["purpose"] != "unknown" {
		t.Fatalf("entries=%v", entries)
	}
}

func TestMailSkippedLevels(t *testing.T) {
	for reason, want := range map[user.MailSkipReason]string{
		user.MailSkipAccountNotFound:    "info",
		user.MailSkipAlreadyVerified:    "info",
		user.MailSkipNoPassword:         "info",
		user.MailSkipRateLimited:        "warn",
		user.MailSkipLimiterUnavailable: "error",
		user.MailSkipStoreUnavailable:   "error",
		user.MailSkipNotConfigured:      "error",
	} {
		sender, logs := observe(t, stubSender{})
		sender.MailSkipped(context.Background(), user.TokenKindReset, reason)
		level, fields := record(t, logs)
		if level != want || fields["code"] != "mail_skipped" || fields["reason"] != string(reason) || fields["purpose"] != "reset" {
			t.Errorf("%s: level=%v fields=%v", reason, level, fields)
		}
	}
}

func TestObservedSendSpan(t *testing.T) {
	exporter := tracetest.NewInMemoryExporter()
	provider := sdktrace.NewTracerProvider(sdktrace.WithSyncer(exporter))
	previous := otel.GetTracerProvider()
	otel.SetTracerProvider(provider)
	t.Cleanup(func() { otel.SetTracerProvider(previous); _ = provider.Shutdown(context.Background()) })

	sender, logs := observe(t, stubSender{&DeliveryError{Stage: "connect", Reason: "refused"}})
	_ = sender.Send(context.Background(), secretMessage())
	spans := exporter.GetSpans()
	if len(spans) != 1 || spans[0].Name != "mail.send" || spans[0].Status.Code != otelcodes.Error {
		t.Fatalf("spans=%+v", spans)
	}
	if strings.Contains(fmt.Sprint(spans[0].Attributes), secret) {
		t.Fatal("secret leaked into span")
	}
	if _, fields := record(t, logs); fields["trace_id"] != spans[0].SpanContext.TraceID().String() || fields["span_id"] != spans[0].SpanContext.SpanID().String() {
		t.Fatalf("log is not linked to its span: %v", fields)
	}
}

// respondOnce accepts one connection, sends reply as the greeting and closes.
func respondOnce(t *testing.T, reply string) string {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = listener.Close() })
	go func() {
		conn, err := listener.Accept()
		if err != nil {
			return
		}
		_, _ = io.WriteString(conn, reply)
		_ = conn.Close()
	}()
	return listener.Addr().String()
}

func TestDeliveryErrorClassification(t *testing.T) {
	closed, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	refused := closed.Addr().String()
	_ = closed.Close()
	silent, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer silent.Close()
	canceled, cancel := context.WithCancel(context.Background())
	cancel()

	for _, test := range []struct {
		name string
		ctx  context.Context
		addr string
		from string
		want DeliveryError
	}{
		{"refused", context.Background(), refused, "care@example.com", DeliveryError{Stage: "connect", Reason: "refused"}},
		{"timeout", context.Background(), silent.Addr().String(), "care@example.com", DeliveryError{Stage: "greeting", Reason: "timeout"}},
		{"canceled", canceled, silent.Addr().String(), "care@example.com", DeliveryError{Stage: "connect", Reason: "canceled"}},
		{"closed", context.Background(), respondOnce(t, ""), "care@example.com", DeliveryError{Stage: "greeting", Reason: "connection_closed"}},
		{"rejected", context.Background(), respondOnce(t, "554 5.7.1 "+secret+"@example.com blocked\r\n"), "care@example.com", DeliveryError{Stage: "greeting", Reason: "rejected", Code: 554, EnhancedCode: "5.7.1"}},
		{"rejected without enhanced code", context.Background(), respondOnce(t, "554 "+secret+"\r\n"), "care@example.com", DeliveryError{Stage: "greeting", Reason: "rejected", Code: 554}},
		{"bad sender", context.Background(), refused, "not an address", DeliveryError{Stage: "envelope", Reason: "configuration"}},
	} {
		t.Run(test.name, func(t *testing.T) {
			err := New(Options{Address: test.addr, Host: "localhost", From: test.from, Timeout: 200 * time.Millisecond}).
				Send(test.ctx, user.MailMessage{To: "person@example.com", Subject: "x"})
			var got *DeliveryError
			if !errors.As(err, &got) || *got != test.want {
				t.Fatalf("got %+v, want %+v", got, test.want)
			}
			if strings.Contains(err.Error(), secret) {
				t.Fatal("provider reply leaked into the error")
			}
		})
	}
}
