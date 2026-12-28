package user

import (
	"context"
	"errors"
	"html/template"
	"strings"
	"testing"
	"time"

	"github.com/quoctann/vehicle-care/server/internal/domain"
)

type mailDependencies struct {
	IPorts
	account  *domain.Account
	err      error
	tokens   int
	tokenErr error
	token    string
}

func (d *mailDependencies) AccountByEmail(context.Context, string) (*domain.Account, error) {
	return d.account, d.err
}
func (d *mailDependencies) CreateToken(_ context.Context, _ TokenKind, token string, _ string, _ time.Time) error {
	d.tokens++
	d.token = token
	return d.tokenErr
}

func (d *mailDependencies) CreateAccount(context.Context, domain.Account) error         { return nil }
func (d *mailDependencies) CreateSession(context.Context, string, domain.Session) error { return nil }

type recordingMailer struct {
	messages []MailMessage
	err      error
}

func (m *recordingMailer) Send(_ context.Context, message MailMessage) error {
	m.messages = append(m.messages, message)
	return m.err
}

type mailLimiter struct {
	allowed bool
	err     error
}

func (l mailLimiter) AllowAuth(context.Context, string, int, time.Duration) (bool, error) {
	return l.allowed, l.err
}

func TestMailDelivery(t *testing.T) {
	for _, kind := range []TokenKind{TokenKindVerification, TokenKindReset} {
		t.Run(string(kind), func(t *testing.T) {
			deps := &mailDependencies{account: &domain.Account{ID: "id", Email: "person@example.com", PasswordHash: []byte("hash")}}
			mailer := &recordingMailer{err: errors.New("SMTP unavailable")}
			svc := NewService(deps, time.Hour).WithMailDelivery(mailer, mailLimiter{allowed: true}, "https://app.example.com", time.Second)
			var err error
			if kind == TokenKindReset {
				_, _, err = svc.CreateResetToken(context.Background(), "person@example.com")
			} else {
				_, _, err = svc.CreateVerificationToken(context.Background(), "person@example.com")
			}
			if err != nil || len(mailer.messages) != 1 || deps.tokens != 1 {
				t.Fatalf("delivery failed: messages=%d tokens=%d err=%v", len(mailer.messages), deps.tokens, err)
			}
			msg := mailer.messages[0]
			path, subject, ttl := "/verify-email#token=", "Xác thực email", "24 giờ"
			if kind == TokenKindReset {
				path, subject, ttl = "/reset-password#token=", "Đặt lại mật khẩu", "30 phút"
			}
			if !strings.Contains(msg.Subject, subject) || !strings.Contains(msg.Text, ttl) || !strings.Contains(msg.HTML, ttl) {
				t.Fatalf("wrong mail copy: %#v", msg)
			}
			if msg.To != "person@example.com" || !strings.Contains(msg.Text, "https://app.example.com"+path+deps.token) || strings.Contains(msg.Text, "?token=") {
				t.Fatalf("unsafe or missing mail link: %#v", msg)
			}
			if !strings.Contains(msg.HTML, `href="https://app.example.com`+path+deps.token+`"`) {
				t.Fatalf("missing HTML action link: %s", msg.HTML)
			}
			for _, want := range []string{"person@example.com", `src="https://app.example.com/icons/apple-touch-icon.png"`, "<!--[if mso]>"} {
				if !strings.Contains(msg.HTML, want) {
					t.Fatalf("HTML mail lacks %q", want)
				}
			}
		})
	}
}

func TestMailTemplateEscapesHTML(t *testing.T) {
	html, err := tokenMail{Subject: `<script>alert(1)</script>`, Expiry: `<img src=x onerror=alert(1)>`}.html(`<b>x</b>@example.com`, "https://app.test", "https://app.test/verify-email")
	if err != nil || strings.Contains(html, "<script>") || strings.Contains(html, "<img src=x") || strings.Contains(html, "<b>x</b>") || !strings.Contains(html, "&lt;script&gt;") {
		t.Fatal("template text must be HTML escaped")
	}
	mailer := &recordingMailer{}
	svc := NewService(&mailDependencies{}, time.Hour).WithMailDelivery(mailer, mailLimiter{allowed: true}, "https://app.test", time.Second)
	svc.sendTokenMail(context.Background(), "person@example.com", TokenKindVerification, `"><script>alert(1)</script>`)
	if len(mailer.messages) != 1 || strings.Contains(mailer.messages[0].HTML, "<script>") || !strings.Contains(mailer.messages[0].HTML, "%3Cscript%3E") {
		t.Fatal("HTML template must safely encode untrusted data")
	}
}

func TestMailTokenStoreFailures(t *testing.T) {
	for _, reset := range []bool{false, true} {
		for _, storeError := range []error{ErrAccountNotFound, errors.New("store unavailable")} {
			deps := &mailDependencies{err: storeError}
			svc := NewService(deps, time.Hour)
			var err error
			if reset {
				_, _, err = svc.CreateResetToken(context.Background(), "person@example.com")
			} else {
				_, _, err = svc.CreateVerificationToken(context.Background(), "person@example.com")
			}
			if (err == nil) != errors.Is(storeError, ErrAccountNotFound) {
				t.Fatalf("incorrect store error: %v", err)
			}
		}
		deps := &mailDependencies{account: &domain.Account{Email: "person@example.com", PasswordHash: []byte("hash")}, tokenErr: errors.New("token store down")}
		mailer := &recordingMailer{}
		svc := NewService(deps, time.Hour).WithMailDelivery(mailer, mailLimiter{allowed: true}, "https://app.test", time.Second)
		var err error
		if reset {
			_, _, err = svc.CreateResetToken(context.Background(), "person@example.com")
		} else {
			_, _, err = svc.CreateVerificationToken(context.Background(), "person@example.com")
		}
		if err == nil || len(mailer.messages) != 0 {
			t.Fatal("must not deliver unstored token")
		}
	}
}

func TestSignupKeepsImmediateSessionWhenMailFails(t *testing.T) {
	deps := &mailDependencies{}
	mailer := &recordingMailer{err: errors.New("SMTP unavailable")}
	svc := NewService(deps, time.Hour).WithMailDelivery(mailer, mailLimiter{allowed: true}, "https://app.test", time.Second)
	account, sid, csrf, token, err := svc.Signup(context.Background(), "Person@example.com", "password123", nil)
	if err != nil || sid == "" || csrf == "" || token == "" || account.EmailVerified || len(mailer.messages) != 1 {
		t.Fatalf("signup must retain unverified access: %v", err)
	}
}

func TestMailDeliveryConfigurationAndOptionalConsumer(t *testing.T) {
	deps := &mailDependencies{account: &domain.Account{Email: "person@example.com", PasswordHash: []byte("hash")}}
	plain := NewService(deps, time.Hour)
	if _, ok, err := plain.CreateResetToken(context.Background(), "person@example.com"); !ok || err != nil {
		t.Fatalf("non-delivery consumer changed: %v", err)
	}
	configured := plain.WithMailDelivery(nil, nil, "https://app.test", 0)
	if configured.mail.timeout != 5*time.Second || plain.mail != nil {
		t.Fatal("configuration must copy receiver with bounded default")
	}
	if _, ok, err := configured.CreateResetToken(context.Background(), "person@example.com"); ok || err != nil {
		t.Fatal("configured mail without limiter must fail closed")
	}
	configured.sendTokenMail(context.Background(), "person@example.com", TokenKindReset, "token")
}

func TestMailDeliverySuppression(t *testing.T) {
	for _, test := range []struct {
		name       string
		account    *domain.Account
		allowed    bool
		limiterErr error
		reset      bool
	}{
		{name: "missing", allowed: true},
		{name: "verified", account: &domain.Account{EmailVerified: true}, allowed: true},
		{name: "passwordless", account: &domain.Account{}, allowed: true, reset: true},
		{name: "throttled", account: &domain.Account{PasswordHash: []byte("hash")}},
		{name: "limiter unavailable", account: &domain.Account{}, limiterErr: errors.New("redis down")},
	} {
		t.Run(test.name, func(t *testing.T) {
			deps := &mailDependencies{account: test.account}
			mailer := &recordingMailer{}
			svc := NewService(deps, time.Hour).WithMailDelivery(mailer, mailLimiter{allowed: test.allowed, err: test.limiterErr}, "https://app.example.com", time.Second)
			if test.reset {
				_, _, _ = svc.CreateResetToken(context.Background(), "person@example.com")
			} else {
				_, _, _ = svc.CreateVerificationToken(context.Background(), "person@example.com")
			}
			if len(mailer.messages) != 0 || deps.tokens != 0 {
				t.Fatalf("suppressed request issued token or mail")
			}
		})
	}
}

func TestMailFallsBackToPlainTextWhenHTMLFails(t *testing.T) {
	original := tokenHTMLTemplate
	t.Cleanup(func() { tokenHTMLTemplate = original })
	tokenHTMLTemplate = template.Must(template.New("broken").Parse("{{.Missing}}"))

	mailer := &recordingMailer{}
	svc := NewService(&mailDependencies{}, time.Hour).WithMailDelivery(mailer, mailLimiter{allowed: true}, "https://app.test", time.Second)
	svc.sendTokenMail(context.Background(), "person@example.com", TokenKindReset, "token")
	if len(mailer.messages) != 1 || mailer.messages[0].HTML != "" || !strings.Contains(mailer.messages[0].Text, "/reset-password#token=token") {
		t.Fatalf("link must still be delivered as text: %#v", mailer.messages)
	}
}

type skipObserver struct {
	kinds   []TokenKind
	reasons []MailSkipReason
}

func (o *skipObserver) MailSkipped(_ context.Context, kind TokenKind, reason MailSkipReason) {
	o.kinds, o.reasons = append(o.kinds, kind), append(o.reasons, reason)
}

func TestEveryUnsentMailIsReported(t *testing.T) {
	withPassword := &domain.Account{PasswordHash: []byte("hash")}
	allowed := mailLimiter{allowed: true}
	down := errors.New("store down")
	for _, test := range []struct {
		name    string
		deps    mailDependencies
		limiter IMailLimiter
		kind    TokenKind
		want    MailSkipReason
	}{
		{"unknown reset", mailDependencies{err: ErrAccountNotFound}, allowed, TokenKindReset, MailSkipAccountNotFound},
		{"unknown verification", mailDependencies{err: ErrAccountNotFound}, allowed, TokenKindVerification, MailSkipAccountNotFound},
		{"nil account reset", mailDependencies{}, allowed, TokenKindReset, MailSkipAccountNotFound},
		{"nil account verification", mailDependencies{}, allowed, TokenKindVerification, MailSkipAccountNotFound},
		{"google only", mailDependencies{account: &domain.Account{}}, allowed, TokenKindReset, MailSkipNoPassword},
		{"verified", mailDependencies{account: &domain.Account{EmailVerified: true}}, allowed, TokenKindVerification, MailSkipAlreadyVerified},
		{"account store reset", mailDependencies{err: down}, allowed, TokenKindReset, MailSkipStoreUnavailable},
		{"account store verification", mailDependencies{err: down}, allowed, TokenKindVerification, MailSkipStoreUnavailable},
		{"token store reset", mailDependencies{account: withPassword, tokenErr: down}, allowed, TokenKindReset, MailSkipStoreUnavailable},
		{"token store verification", mailDependencies{account: withPassword, tokenErr: down}, allowed, TokenKindVerification, MailSkipStoreUnavailable},
		{"throttled", mailDependencies{account: withPassword}, mailLimiter{}, TokenKindReset, MailSkipRateLimited},
		{"limiter down", mailDependencies{account: withPassword}, mailLimiter{err: down}, TokenKindVerification, MailSkipLimiterUnavailable},
		{"no limiter", mailDependencies{account: withPassword}, nil, TokenKindReset, MailSkipNotConfigured},
	} {
		t.Run(test.name, func(t *testing.T) {
			observer, mailer := &skipObserver{}, &recordingMailer{}
			svc := NewService(&test.deps, time.Hour).WithMailDelivery(mailer, test.limiter, "https://app.test", time.Second).WithMailObserver(observer)
			if test.kind == TokenKindReset {
				_, _, _ = svc.CreateResetToken(context.Background(), "person@example.com")
			} else {
				_, _, _ = svc.CreateVerificationToken(context.Background(), "person@example.com")
			}
			if len(mailer.messages) != 0 || len(observer.reasons) != 1 || observer.reasons[0] != test.want || observer.kinds[0] != test.kind {
				t.Fatalf("mails=%d kinds=%v reasons=%v, want %s", len(mailer.messages), observer.kinds, observer.reasons, test.want)
			}
		})
	}

	t.Run("signup throttled", func(t *testing.T) {
		observer := &skipObserver{}
		svc := NewService(&mailDependencies{}, time.Hour).WithMailDelivery(&recordingMailer{}, mailLimiter{}, "https://app.test", time.Second).WithMailObserver(observer)
		if _, _, _, _, err := svc.Signup(context.Background(), "person@example.com", "password123", nil); err != nil || len(observer.reasons) != 1 {
			t.Fatalf("err=%v reasons=%v", err, observer.reasons)
		}
	})
	t.Run("no sender", func(t *testing.T) {
		observer := &skipObserver{}
		svc := NewService(&mailDependencies{account: withPassword}, time.Hour).WithMailDelivery(nil, allowed, "https://app.test", time.Second).WithMailObserver(observer)
		_, _, _ = svc.CreateResetToken(context.Background(), "person@example.com")
		if len(observer.reasons) != 1 || observer.reasons[0] != MailSkipNotConfigured {
			t.Fatalf("reasons=%v", observer.reasons)
		}
	})
	if NewService(&mailDependencies{}, time.Hour).WithMailObserver(&skipObserver{}).mail != nil {
		t.Fatal("an observer must not enable delivery")
	}
}

type contextMailer struct {
	err      error
	deadline time.Time
}

func (m *contextMailer) Send(ctx context.Context, _ MailMessage) error {
	m.err = ctx.Err()
	m.deadline, _ = ctx.Deadline()
	return nil
}

func TestMailSurvivesVisitorLeaving(t *testing.T) {
	mailer := &contextMailer{}
	svc := NewService(&mailDependencies{}, time.Hour).WithMailDelivery(mailer, mailLimiter{allowed: true}, "https://app.test", time.Minute)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	want, _ := ctx.Deadline()
	cancel()
	svc.sendTokenMail(ctx, "person@example.com", TokenKindReset, "token")
	if mailer.err != nil || !mailer.deadline.Equal(want) {
		t.Fatalf("err=%v deadline=%v, want live context ending at %v", mailer.err, mailer.deadline, want)
	}
}
