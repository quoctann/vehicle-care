package httpapi

import (
	"fmt"
	"log/slog"
	"net/http"
	"net/netip"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	app "github.com/quoctann/vehicle-care/server/internal/application"
	"github.com/quoctann/vehicle-care/server/internal/domain"
	"github.com/quoctann/vehicle-care/server/internal/platform/logging"
)

func (s *Server) requireSession() gin.HandlerFunc {
	return func(c *gin.Context) {
		sessionID, err := c.Cookie("sid")
		if err != nil {
			s.writeAPIError(c, http.StatusUnauthorized, app.ErrSessionExpired, "Session expired or missing.", false)
			c.Abort()
			return
		}

		session, account, err := s.userService.ResolveSession(c.Request.Context(), sessionID)
		if err != nil {
			s.writeError(c, err)
			c.Abort()
			return
		}

		c.Set(sessionIDKey, sessionID)
		c.Set(sessionKey, session)
		c.Set(accountKey, account)
		s.setAuthCookies(c, sessionID, session.CSRFToken)

		c.Next()
	}
}

func (s *Server) requireCSRF() gin.HandlerFunc {
	return func(c *gin.Context) {
		session := c.MustGet(sessionKey).(domain.Session)
		cookieToken, err := c.Cookie("csrf_token")
		headerToken := c.GetHeader("X-CSRF-Token")

		if err != nil || cookieToken == "" || headerToken == "" || cookieToken != session.CSRFToken || headerToken != session.CSRFToken {
			s.writeAPIError(c, http.StatusForbidden, app.ErrValidationFailed, "Invalid CSRF token.", false)
			c.Abort()
			return
		}

		c.Next()
	}
}

func (s *Server) requestID() gin.HandlerFunc {
	return func(c *gin.Context) {
		requestID := c.GetHeader("X-Request-ID")

		if !validRequestID(requestID) {
			requestID = "req_" + uuid.NewString()
		}
		c.Set(requestIDKey, requestID)
		c.Request = c.Request.WithContext(logging.WithRequestID(c.Request.Context(), requestID))
		c.Header("X-Request-ID", requestID)
		c.Next()
	}
}

func (s *Server) limitBody() gin.HandlerFunc {
	return func(c *gin.Context) {
		c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 1<<20)
		c.Next()
	}
}

func (s *Server) cors() gin.HandlerFunc {
	return func(c *gin.Context) {
		if c.GetHeader("Origin") == s.cfg.FrontendOrigin {
			c.Header("Access-Control-Allow-Origin", s.cfg.FrontendOrigin)
			c.Header("Access-Control-Allow-Credentials", "true")
			c.Header("Access-Control-Allow-Headers", "Content-Type, X-CSRF-Token, X-Request-ID")
			c.Header("Access-Control-Allow-Methods", "GET, POST, OPTIONS")
			c.Header("Vary", "Origin")
		}

		if c.Request.Method == http.MethodOptions {
			c.Status(http.StatusNoContent)
			c.Abort()
			return
		}

		c.Next()
	}
}

func (s *Server) recovery() gin.HandlerFunc {
	return func(c *gin.Context) {
		defer func() {
			if recovered := recover(); recovered != nil {
				s.logger.ErrorContext(c.Request.Context(), "request panic")
				s.writeAPIError(c, http.StatusInternalServerError, app.ErrInternalError, "Internal server error.", true)
				c.Abort()
			}
		}()
		c.Next()
	}
}

// accessLog reports server errors at error level, so they can be alerted on by
// level alone, and successful health probes at debug to keep Loki readable.
func (s *Server) accessLog() gin.HandlerFunc {
	return func(c *gin.Context) {
		started := time.Now()
		c.Next()
		status, route := c.Writer.Status(), telemetryRoute(c)
		level := slog.LevelInfo
		switch {
		case status >= http.StatusInternalServerError:
			level = slog.LevelError
		case route == "/health/live" || route == "/health/ready":
			level = slog.LevelDebug
		}
		s.logger.LogAttrs(c.Request.Context(), level, "http request",
			slog.String("method", boundedMethod(c.Request.Method)),
			slog.String("route", route),
			slog.Int("status", status),
			slog.Duration("latency", time.Since(started)),
		)
	}
}

// Content Security Policy (CSP) options is response header telling the browser
// which resources are allowed to be loaded and executed on the page. It helps
// to mitigate XSS attacks and other code injection attacks.
type CSPOption struct {
	DefaultSrc string
	ScriptSrc  string
	StyleSrc   string
	ImgSrc     string
	FontSrc    string
	ConnectSrc string
	FrameSrc   string
	MediaSrc   string
	ObjectSrc  string
}

func (s *Server) securityHeaders(opts CSPOption) gin.HandlerFunc {
	csp := fmt.Sprintf(
		"default-src %s; script-src %s; style-src %s; img-src %s; font-src %s; connect-src %s; frame-src %s; media-src %s; object-src %s; frame-ancestors 'none'",
		buildDirective("'self'", opts.DefaultSrc),
		buildDirective("'self'", opts.ScriptSrc),
		buildDirective("'self' 'unsafe-inline'", opts.StyleSrc),
		buildDirective("'self' data: https:", opts.ImgSrc),
		buildDirective("'self'", opts.FontSrc),
		buildDirective("'self'", opts.ConnectSrc),
		buildDirective("'none'", opts.FrameSrc),
		buildDirective("'self'", opts.MediaSrc),
		buildDirective("'none'", opts.ObjectSrc),
	)

	return func(c *gin.Context) {
		c.Header("X-Content-Type-Options", "nosniff")
		c.Header("X-Frame-Options", "DENY")
		c.Header("Referrer-Policy", "strict-origin-when-cross-origin")
		c.Header("Strict-Transport-Security", "max-age=31536000; includeSubDomains")
		c.Header("Permissions-Policy", "geolocation=(), microphone=(), camera=()")
		c.Header("Content-Security-Policy", csp)
		c.Next()
	}
}

func buildDirective(base string, extra string) string {
	var sources []string
	for _, s := range strings.Split(extra, ",") {
		if trimmed := strings.TrimSpace(s); trimmed != "" {
			sources = append(sources, trimmed)
		}
	}
	if len(sources) == 0 {
		return base
	}
	// 'none' is only valid on its own; explicit sources replace it.
	if base != "'none'" {
		sources = append([]string{base}, sources...)
	}
	return strings.Join(sources, " ")
}

// clientIP returns the visitor address, or the zero Addr if it is unknown.
// CF-Connecting-IP is only honoured from a TRUSTED_PROXIES peer; otherwise Gin
// resolves X-Forwarded-For under the same trust list, or uses the TCP peer.
//
// The peer is always our own nginx pod in production, so this cannot detect a
// request that skipped Cloudflare and reached the ingress directly. The ingress
// itself must only be reachable through the tunnel.
func (s *Server) clientIP(c *gin.Context) netip.Addr {
	if s.trustedPeer(c.Request.RemoteAddr) {
		if ip, err := netip.ParseAddr(singleHeader(c.Request, "CF-Connecting-IP")); err == nil && ip.Zone() == "" {
			return ip.Unmap()
		}
	}

	ip, _ := netip.ParseAddr(c.ClientIP())
	return ip.Unmap()
}

func (s *Server) trustedPeer(remoteAddr string) bool {
	peer, err := netip.ParseAddrPort(remoteAddr)
	if err != nil {
		return false
	}
	addr := peer.Addr().Unmap()
	for _, prefix := range s.trustedProxies {
		if prefix.Contains(addr) {
			return true
		}
	}
	return false
}

// parseTrustedProxies expects values accepted by ValidateTrustedProxies.
func parseTrustedProxies(values []string) []netip.Prefix {
	prefixes := make([]netip.Prefix, 0, len(values))
	for _, value := range values {
		if addr, err := netip.ParseAddr(value); err == nil {
			addr = addr.Unmap()
			prefixes = append(prefixes, netip.PrefixFrom(addr, addr.BitLen()))
		} else if prefix, err := netip.ParsePrefix(value); err == nil {
			prefixes = append(prefixes, prefix.Masked())
		}
	}
	return prefixes
}

func singleHeader(req *http.Request, key string) string {
	if values := req.Header.Values(key); len(values) == 1 {
		return values[0]
	}
	return ""
}
