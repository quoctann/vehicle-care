package user

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"net/url"
	"strings"
	"time"
)

// MailMessage is deliberately transport-neutral. Tokens must never be logged.
type MailMessage struct {
	To      string
	Subject string
	Text    string
	HTML    string
	Purpose string
}

type IMailer interface {
	Send(context.Context, MailMessage) error
}

// MailSkipReason is a fixed word explaining why no mail was attempted.
type MailSkipReason string

const (
	MailSkipRateLimited        MailSkipReason = "rate_limited"
	MailSkipLimiterUnavailable MailSkipReason = "limiter_unavailable"
	MailSkipStoreUnavailable   MailSkipReason = "store_unavailable"
	MailSkipNotConfigured      MailSkipReason = "not_configured"
	MailSkipAccountNotFound    MailSkipReason = "account_not_found"
	MailSkipAlreadyVerified    MailSkipReason = "already_verified"
	MailSkipNoPassword         MailSkipReason = "no_password"
)

// IMailObserver is told when a request ends without a send attempt. Responses
// hide this from callers, so without it the request would vanish silently.
type IMailObserver interface {
	MailSkipped(context.Context, TokenKind, MailSkipReason)
}

type IMailLimiter interface {
	AllowAuth(context.Context, string, int, time.Duration) (bool, error)
}

type mailDelivery struct {
	sender      IMailer
	limiter     IMailLimiter
	observer    IMailObserver
	frontendURL string
	timeout     time.Duration
}

// WithMailDelivery returns a configured copy; startup owns configuration validation.
func (s *Service) WithMailDelivery(sender IMailer, limiter IMailLimiter, frontendURL string, timeout time.Duration) *Service {
	copy := *s
	if timeout <= 0 {
		timeout = 5 * time.Second
	}
	copy.mail = &mailDelivery{
		sender:      sender,
		limiter:     limiter,
		frontendURL: strings.TrimRight(frontendURL, "/"),
		timeout:     timeout,
	}
	return &copy
}

// WithMailObserver returns a copy that reports skipped mail. It must follow
// WithMailDelivery; without delivery there is nothing to report.
func (s *Service) WithMailObserver(observer IMailObserver) *Service {
	copy := *s
	if s.mail != nil {
		delivery := *s.mail
		delivery.observer = observer
		copy.mail = &delivery
	}
	return &copy
}

func (s *Service) mailSkipped(ctx context.Context, kind TokenKind, reason MailSkipReason) {
	if s.mail != nil && s.mail.observer != nil {
		s.mail.observer.MailSkipped(ctx, kind, reason)
	}
}

func (s *Service) allowMail(ctx context.Context, email string, kind TokenKind) bool {
	if s.mail == nil {
		return true
	} // Existing non-delivery application consumers.

	if s.mail.limiter == nil {
		s.mailSkipped(ctx, kind, MailSkipNotConfigured)
		return false
	} // Fail closed in configured delivery mode.

	digest := sha256.Sum256([]byte(strings.ToLower(strings.TrimSpace(email))))
	ok, err := s.mail.limiter.AllowAuth(ctx, "mail:recipient:"+hex.EncodeToString(digest[:]), 3, time.Hour)
	if err != nil {
		s.mailSkipped(ctx, kind, MailSkipLimiterUnavailable)
		return false
	}
	if !ok {
		s.mailSkipped(ctx, kind, MailSkipRateLimited)
	}
	return ok
}

// Best-effort bounded delivery preserves signup sessions and generic recovery
// responses. A failed SMTP attempt can be retried through resend/forgot later.
func (s *Service) sendTokenMail(ctx context.Context, email string, kind TokenKind, token string) {
	if s.mail == nil {
		return
	}
	if s.mail.sender == nil {
		s.mailSkipped(ctx, kind, MailSkipNotConfigured)
		return
	}

	path, content := "/verify-email", verificationMail
	if kind == TokenKindReset {
		path, content = "/reset-password", resetMail
	}

	link := s.mail.frontendURL + path + "#" + url.Values{"token": []string{token}}.Encode()
	html, err := content.html(email, s.mail.frontendURL, link)
	if err != nil {
		// Still deliver the link as plain text; the mail observer logs this.
		html = ""
	}

	// The token is already stored, so a visitor closing the page must not abort
	// the mail halfway. The caller's deadline still applies.
	sendCtx := context.WithoutCancel(ctx)
	if deadline, ok := ctx.Deadline(); ok {
		var cancel context.CancelFunc
		sendCtx, cancel = context.WithDeadline(sendCtx, deadline)
		defer cancel()
	}
	sendCtx, cancel := context.WithTimeout(sendCtx, s.mail.timeout)
	defer cancel()
	// The sender decorator reports failures; they must not fail the request.
	_ = s.mail.sender.Send(sendCtx, MailMessage{To: email, Subject: content.Subject, Text: content.text(email, link), HTML: html, Purpose: string(kind)})
}
