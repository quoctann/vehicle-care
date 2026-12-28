package smtp

import (
	"context"
	"errors"
	"time"

	"github.com/quoctann/vehicle-care/server/internal/application/user"
	"github.com/quoctann/vehicle-care/server/internal/platform/logging"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/trace"
	"go.uber.org/zap"
)

// Observed records the outcome of every account mail, sent or not. API
// responses stay generic so they cannot reveal accounts; these records are the
// only place a failure shows up.
type Observed struct {
	sender user.IMailer
	logger *logging.Logger
}

var (
	_ user.IMailer       = (*Observed)(nil)
	_ user.IMailObserver = (*Observed)(nil)
)

// Observe never records the recipient, token, message, URL or raw SMTP error.
func Observe(sender user.IMailer, logger *logging.Logger) *Observed {
	return &Observed{sender: sender, logger: logger}
}

func (o *Observed) Send(ctx context.Context, message user.MailMessage) error {
	purpose := boundedPurpose(message.Purpose)
	ctx, span := otel.Tracer("vehicle-care/smtp").Start(ctx, "mail.send",
		trace.WithSpanKind(trace.SpanKindClient),
		trace.WithAttributes(attribute.String("mail.purpose", purpose)))
	defer span.End()

	if message.HTML == "" {
		o.logger.TraceWarn(ctx, "account mail has no HTML part",
			zap.String("code", "mail_html_missing"),
			zap.String("purpose", purpose),
		)
	}

	started := time.Now()
	err := o.sender.Send(ctx, message)
	latency := zap.Duration("latency", time.Since(started))
	if err == nil {
		// The provider took the message; it may still bounce or be filtered.
		o.logger.TraceInfo(ctx, "account mail accepted by provider",
			zap.String("code", "mail_accepted"), zap.String("purpose", purpose), latency)
		return nil
	}

	failure := &DeliveryError{Stage: "unknown", Reason: "unknown"}
	errors.As(err, &failure)
	span.SetStatus(codes.Error, "")
	span.SetAttributes(attribute.String("mail.stage", failure.Stage), attribute.String("mail.reason", failure.Reason))

	fields := []zap.Field{
		zap.String("code", "mail_delivery_failed"),
		zap.String("purpose", purpose),
		zap.String("stage", failure.Stage),
		zap.String("reason", failure.Reason),
		latency,
	}
	if failure.Code != 0 {
		fields = append(fields, zap.Int("smtp_code", failure.Code))
	}
	if failure.EnhancedCode != "" {
		fields = append(fields, zap.String("smtp_enhanced_code", failure.EnhancedCode))
	}
	o.logger.TraceError(ctx, "account mail delivery failed", fields...)
	return err
}

// MailSkipped records mail that was never handed to the provider.
func (o *Observed) MailSkipped(ctx context.Context, purpose user.TokenKind, reason user.MailSkipReason) {
	write := o.logger.TraceInfo
	switch reason {
	case user.MailSkipRateLimited:
		write = o.logger.TraceWarn
	case user.MailSkipLimiterUnavailable, user.MailSkipStoreUnavailable, user.MailSkipNotConfigured:
		write = o.logger.TraceError
	}
	write(ctx, "account mail skipped",
		zap.String("code", "mail_skipped"),
		zap.String("purpose", boundedPurpose(string(purpose))),
		zap.String("reason", string(reason)),
	)
}

func boundedPurpose(purpose string) string {
	if purpose == string(user.TokenKindReset) || purpose == string(user.TokenKindVerification) {
		return purpose
	}
	return "unknown"
}
