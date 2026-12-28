package smtp

import (
	"context"
	"crypto/tls"
	"errors"
	"io"
	"net"
	"net/textproto"
	"regexp"
	"strings"
	"syscall"
)

// DeliveryError says where and why a delivery failed using only fixed words and
// numeric SMTP codes, so it is safe to log. The provider's reply text is left
// out on purpose: it often quotes the recipient, sender or message.
type DeliveryError struct {
	// Stage is the SMTP step: envelope, connect, greeting, starttls, auth,
	// mail_from, rcpt_to, data or encode.
	Stage string
	// Reason is timeout, canceled, dns, refused, certificate, rejected,
	// connection_closed, configuration or unknown.
	Reason string
	// Code and EnhancedCode are the server's reply, such as 550 and 5.7.1.
	// Both are empty unless Reason is rejected.
	Code         int
	EnhancedCode string
}

func (e *DeliveryError) Error() string { return "mail delivery failed: " + e.Stage + ": " + e.Reason }

var enhancedCode = regexp.MustCompile(`^[245]\.\d{1,3}\.\d{1,3}\b`)

// deliveryError classifies err. The context is checked first because its end
// closes the connection, which then surfaces as an unrelated network error.
func deliveryError(ctx context.Context, stage string, err error) *DeliveryError {
	result := &DeliveryError{Stage: stage, Reason: "unknown"}
	var (
		reply       *textproto.Error
		network     net.Error
		dns         *net.DNSError
		certificate *tls.CertificateVerificationError
	)
	switch {
	case errors.As(err, &reply):
		result.Reason = "rejected"
		result.Code = reply.Code
		result.EnhancedCode = enhancedCode.FindString(strings.TrimSpace(reply.Msg))
	case errors.Is(ctx.Err(), context.Canceled):
		result.Reason = "canceled"
	case ctx.Err() != nil, errors.As(err, &network) && network.Timeout():
		result.Reason = "timeout"
	case errors.As(err, &dns):
		result.Reason = "dns"
	case errors.Is(err, syscall.ECONNREFUSED):
		result.Reason = "refused"
	case errors.As(err, &certificate):
		result.Reason = "certificate"
	case errors.Is(err, io.EOF), errors.Is(err, io.ErrUnexpectedEOF), errors.Is(err, syscall.ECONNRESET), errors.Is(err, syscall.EPIPE):
		result.Reason = "connection_closed"
	}
	return result
}
