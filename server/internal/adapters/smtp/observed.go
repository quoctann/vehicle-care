package smtp

import (
	"context"
	"errors"
	"log/slog"
	"time"

	"github.com/quoctann/vehicle-care/server/internal/application/user"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/trace"
)

// Observed records the outcome of every account mail, sent or not. API
// responses stay generic so they cannot reveal accounts; these records are the
// only place a failure shows up.
type Observed struct {
	sender user.IMailer
	logger *slog.Logger
}

var (
	_ user.IMailer       = (*Observed)(nil)
	_ user.IMailObserver = (*Observed)(nil)
)

// Observe never records the recipient, token, message, URL or raw SMTP error.
func Observe(sender user.IMailer, logger *slog.Logger) *Observed {
	return &Observed{sender: sender, logger: logger}
}

func (o *Observed) Send(ctx context.Context, message user.MailMessage) error {
	purpose := boundedPurpose(message.Purpose)
	ctx, span := otel.Tracer("vehicle-care/smtp").Start(ctx, "mail.send",
		trace.WithSpanKind(trace.SpanKindClient),
		trace.WithAttributes(attribute.String("mail.purpose", purpose)))
	defer span.End()

	if message.HTML == "" {
		o.logger.WarnContext(ctx, "account mail has no HTML part",
			slog.String("code", "mail_html_missing"),
			slog.String("purpose", purpose),
		)
	}

	started := time.Now()
	err := o.sender.Send(ctx, message)
	latency := slog.Duration("latency", time.Since(started))
	if err == nil {
		// The provider took the message; it may still bounce or be filtered.
		o.logger.InfoContext(ctx, "account mail accepted by provider",
			slog.String("code", "mail_accepted"), slog.String("purpose", purpose), latency)
		return nil
	}

	failure := &DeliveryError{Stage: "unknown", Reason: "unknown"}
	errors.As(err, &failure)
	span.SetStatus(codes.Error, "")
	span.SetAttributes(attribute.String("mail.stage", failure.Stage), attribute.String("mail.reason", failure.Reason))

	fields := []slog.Attr{
		slog.String("code", "mail_delivery_failed"),
		slog.String("purpose", purpose),
		slog.String("stage", failure.Stage),
		slog.String("reason", failure.Reason),
		latency,
	}
	if failure.Code != 0 {
		fields = append(fields, slog.Int("smtp_code", failure.Code))
	}
	if failure.EnhancedCode != "" {
		fields = append(fields, slog.String("smtp_enhanced_code", failure.EnhancedCode))
	}
	o.logger.LogAttrs(ctx, slog.LevelError, "account mail delivery failed", fields...)
	return err
}

// MailSkipped records mail that was never handed to the provider.
func (o *Observed) MailSkipped(ctx context.Context, purpose user.TokenKind, reason user.MailSkipReason) {
	level := slog.LevelInfo
	switch reason {
	case user.MailSkipRateLimited:
		level = slog.LevelWarn
	case user.MailSkipLimiterUnavailable, user.MailSkipStoreUnavailable, user.MailSkipNotConfigured:
		level = slog.LevelError
	}
	o.logger.LogAttrs(ctx, level, "account mail skipped",
		slog.String("code", "mail_skipped"),
		slog.String("purpose", boundedPurpose(string(purpose))),
		slog.String("reason", string(reason)),
	)
}

func boundedPurpose(purpose string) string {
	if purpose == string(user.TokenKindReset) || purpose == string(user.TokenKindVerification) {
		return purpose
	}
	return "unknown"
}
