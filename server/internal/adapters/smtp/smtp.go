// Package smtp delivers account mail over SMTP with a bounded connection lifetime.
package smtp

import (
	"bytes"
	"context"
	"crypto/tls"
	"mime"
	"mime/multipart"
	"mime/quotedprintable"
	"net"
	"net/mail"
	"net/smtp"
	"net/textproto"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/quoctann/vehicle-care/server/internal/application/user"
)

type Options struct {
	Address  string
	Host     string
	From     string
	FromName string
	Username string
	Password string
	StartTLS bool
	Timeout  time.Duration
}

type Sender struct {
	options Options
}

func New(options Options) *Sender {
	return &Sender{
		options: options,
	}
}

func validAddress(value string) bool {
	if strings.ContainsAny(value, "\r\n") {
		return false
	}
	address, err := mail.ParseAddress(value)
	return err == nil && address.Address == value
}

// Send returns a *DeliveryError for every failure.
func (s *Sender) Send(ctx context.Context, message user.MailMessage) error {
	if !validAddress(s.options.From) ||
		!validAddress(message.To) ||
		strings.ContainsAny(message.Subject, "\r\n") {
		return &DeliveryError{Stage: "envelope", Reason: "configuration"}
	}
	timeout := s.options.Timeout
	if timeout <= 0 {
		timeout = 5 * time.Second
	}

	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	conn, err := (&net.Dialer{}).DialContext(ctx, "tcp", s.options.Address)
	if err != nil {
		return deliveryError(ctx, "connect", err)
	}
	defer conn.Close()

	// Deadline covers greeting, TLS, AUTH, DATA and QUIT, not only dialing.
	deadline, _ := ctx.Deadline()
	_ = conn.SetDeadline(deadline)

	stop := context.AfterFunc(ctx, func() { _ = conn.Close() })
	defer stop()

	client, err := smtp.NewClient(conn, s.options.Host)
	if err != nil {
		return deliveryError(ctx, "greeting", err)
	}
	defer client.Close()

	if s.options.StartTLS {
		if err = client.StartTLS(&tls.Config{
			ServerName: s.options.Host,
			MinVersion: tls.VersionTLS12,
		}); err != nil {
			return deliveryError(ctx, "starttls", err)
		}
	}

	if s.options.Username != "" {
		// Credentials are never sent without TLS, including localhost.
		if !s.options.StartTLS {
			return &DeliveryError{Stage: "auth", Reason: "configuration"}
		}
		if err = client.Auth(smtp.PlainAuth("", s.options.Username, s.options.Password, s.options.Host)); err != nil {
			return deliveryError(ctx, "auth", err)
		}
	}

	if err = client.Mail(s.options.From); err != nil {
		return deliveryError(ctx, "mail_from", err)
	}

	if err = client.Rcpt(message.To); err != nil {
		return deliveryError(ctx, "rcpt_to", err)
	}

	writer, err := client.Data()
	if err != nil {
		return deliveryError(ctx, "data", err)
	}

	body, err := encodeMessage(s.options.From, s.options.FromName, message, time.Now())
	if err != nil {
		return deliveryError(ctx, "encode", err)
	}

	if _, err = writer.Write(body); err != nil {
		return deliveryError(ctx, "data", err)
	}

	if err = writer.Close(); err != nil {
		return deliveryError(ctx, "data", err)
	}

	// SMTP acceptance is the success boundary; a QUIT failure cannot undo it.
	_ = client.Quit()
	return nil
}

func encodeMessage(from, fromName string, message user.MailMessage, now time.Time) ([]byte, error) {
	var body bytes.Buffer
	alternatives := multipart.NewWriter(&body)

	for _, part := range []struct{ contentType, text string }{{"text/plain", message.Text}, {"text/html", message.HTML}} {
		if part.contentType == "text/html" && part.text == "" {
			continue
		}
		writer, err := alternatives.CreatePart(textproto.MIMEHeader{
			"Content-Type":              []string{part.contentType + "; charset=UTF-8"},
			"Content-Transfer-Encoding": []string{"quoted-printable"},
		})
		if err != nil {
			return nil, err
		}
		// Quoted-printable keeps Vietnamese text and long links intact on relays
		// without 8BITMIME; the writer also normalizes line endings to CRLF.
		encoder := quotedprintable.NewWriter(writer)
		if _, err = encoder.Write([]byte(part.text)); err != nil {
			return nil, err
		}
		if err = encoder.Close(); err != nil {
			return nil, err
		}
	}
	if err := alternatives.Close(); err != nil {
		return nil, err
	}

	// from was validated as a bare address, so it always has a domain.
	domain := from[strings.LastIndex(from, "@")+1:]
	headers := strings.Join([]string{
		"From: " + (&mail.Address{Name: fromName, Address: from}).String(),
		"To: " + message.To,
		"Subject: " + mime.QEncoding.Encode("UTF-8", message.Subject),
		"Date: " + now.Format(time.RFC1123Z),
		"Message-ID: <" + uuid.NewString() + "@" + domain + ">",
		"MIME-Version: 1.0",
		"Content-Type: multipart/alternative; boundary=" + alternatives.Boundary(),
	}, "\r\n") + "\r\n\r\n"
	return append([]byte(headers), body.Bytes()...), nil
}
