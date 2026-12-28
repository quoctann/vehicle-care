package httpapi

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/quoctann/vehicle-care/server/internal/platform/config"
	"github.com/quoctann/vehicle-care/server/internal/platform/logging"
)

// countingLimiter allows each key up to its capacity and never refills.
type countingLimiter map[string]int

func (l countingLimiter) AllowRate(_ context.Context, key string, capacity, _ int, _ time.Duration) (bool, time.Duration, error) {
	l[key]++
	return l[key] <= capacity, time.Second, nil
}

func (l countingLimiter) AllowAuth(ctx context.Context, key string, limit int, window time.Duration) (bool, error) {
	ok, _, err := l.AllowRate(ctx, key, limit, limit, window)
	return ok, err
}

func proxiedConfig() config.Config {
	return config.Config{TrustedProxies: []string{"10.42.0.0/16", "192.0.2.7"}}
}

func TestClientIPTrustsForwardingHeadersOnlyFromProxies(t *testing.T) {
	for _, test := range []struct {
		name, peer string
		headers    http.Header
		want       string
	}{
		{"cloudflare via proxy", "10.42.0.5:1", http.Header{"Cf-Connecting-Ip": {"198.51.100.1"}}, "198.51.100.1"},
		{"single trusted address", "192.0.2.7:1", http.Header{"Cf-Connecting-Ip": {"198.51.100.1"}}, "198.51.100.1"},
		{"mapped trusted peer", "[::ffff:10.42.0.5]:1", http.Header{"Cf-Connecting-Ip": {"198.51.100.1"}}, "198.51.100.1"},
		{"cloudflare wins over forwarded", "10.42.0.5:1", http.Header{"Cf-Connecting-Ip": {"198.51.100.1"}, "X-Forwarded-For": {"198.51.100.9"}}, "198.51.100.1"},
		{"ipv6 visitor", "10.42.0.5:1", http.Header{"Cf-Connecting-Ip": {"2001:db8::1"}}, "2001:db8::1"},
		{"mapped visitor", "10.42.0.5:1", http.Header{"Cf-Connecting-Ip": {"::ffff:198.51.100.1"}}, "198.51.100.1"},
		{"forged by untrusted peer", "203.0.113.9:1", http.Header{"Cf-Connecting-Ip": {"198.51.100.1"}, "X-Forwarded-For": {"198.51.100.2"}}, "203.0.113.9"},
		{"duplicate header", "10.42.0.5:1", http.Header{"Cf-Connecting-Ip": {"198.51.100.1", "198.51.100.2"}}, "10.42.0.5"},
		{"malformed header", "10.42.0.5:1", http.Header{"Cf-Connecting-Ip": {"198.51.100.1, 1.1.1.1"}}, "10.42.0.5"},
		{"zoned header", "10.42.0.5:1", http.Header{"Cf-Connecting-Ip": {"fe80::1%eth0"}}, "10.42.0.5"},
		{"forwarded fallback", "10.42.0.5:1", http.Header{"X-Forwarded-For": {"198.51.100.3"}}, "198.51.100.3"},
		{"unparsable peer", "pipe", nil, "invalid IP"},
	} {
		t.Run(test.name, func(t *testing.T) {
			s := New(&Service{}, proxiedConfig(), logging.NewNop())
			var got string
			s.router.GET("/probe", func(c *gin.Context) { got = s.clientIP(c).String() })
			req := httptest.NewRequest(http.MethodGet, "/probe", nil)
			req.RemoteAddr = test.peer
			for key, values := range test.headers {
				req.Header[key] = values
			}
			s.Handler().ServeHTTP(httptest.NewRecorder(), req)
			if got != test.want {
				t.Fatalf("got %q, want %q", got, test.want)
			}
		})
	}
}

// throttled sends n logins and reports how many were rejected with 429.
func throttled(s *Server, n int, peer string, visitor, body func(int) string) int {
	rejected := 0
	for i := range n {
		req := httptest.NewRequest(http.MethodPost, "/auth/login", strings.NewReader(body(i)))
		req.RemoteAddr = peer
		req.Header.Set("CF-Connecting-IP", visitor(i))
		w := httptest.NewRecorder()
		s.Handler().ServeHTTP(w, req)
		if w.Code == http.StatusTooManyRequests {
			rejected++
		}
	}
	return rejected
}

func TestAuthRateLimitCannotBeEvadedByAddress(t *testing.T) {
	empty := func(int) string { return `{}` }
	for _, test := range []struct {
		name, peer string
		visitor    func(int) string
		want       int
	}{
		{"forged header from untrusted peer", "203.0.113.9:1", func(i int) string { return fmt.Sprintf("198.51.100.%d", i) }, 10},
		{"rotation inside one IPv6 /64", "10.42.0.5:1", func(i int) string { return fmt.Sprintf("2001:db8::%x", i+1) }, 10},
		{"distinct IPv6 /64s stay separate", "10.42.0.5:1", func(i int) string { return fmt.Sprintf("2001:db8:0:%x::1", i+1) }, 0},
		{"distinct IPv4 visitors stay separate", "10.42.0.5:1", func(i int) string { return fmt.Sprintf("198.51.100.%d", i+1) }, 0},
	} {
		t.Run(test.name, func(t *testing.T) {
			limiter := countingLimiter{}
			s := New(&Service{AuthLimiter: limiter, APILimiter: limiter}, proxiedConfig(), logging.NewNop())
			if got := throttled(s, 40, test.peer, test.visitor, empty); got != test.want {
				t.Fatalf("throttled %d of 40, want %d", got, test.want)
			}
		})
	}
}

func TestLoginRateLimitPerEmailAcrossAddresses(t *testing.T) {
	limiter := countingLimiter{}
	s, _ := googleHTTPServer(t)
	s.authLimiter, s.apiLimiter = limiter, limiter
	s.trustedProxies = parseTrustedProxies([]string{"10.42.0.0/16"})
	visitor := func(i int) string { return fmt.Sprintf("198.51.100.%d", i+1) }
	// Case and surrounding spaces must not open a fresh bucket.
	variants := []string{"victim@example.com", "VICTIM@example.com", " victim@example.com "}
	victim := func(i int) string { return fmt.Sprintf(`{"email":%q,"password":"wrong-password"}`, variants[i%3]) }
	if got := throttled(s, loginRateLimit+5, "10.42.0.5:1", visitor, victim); got != 5 {
		t.Fatalf("throttled %d, want 5", got)
	}
	other := func(int) string { return `{"email":"other@example.com","password":"wrong-password"}` }
	if got := throttled(s, 1, "10.42.0.5:1", visitor, other); got != 0 {
		t.Fatal("another account must keep its own bucket")
	}
	for key := range limiter {
		if strings.Contains(strings.ToLower(key), "victim") {
			t.Fatalf("limiter key exposes the email: %s", key)
		}
	}
}

func TestSecurityHeaders(t *testing.T) {
	w := googleRequest(New(&Service{}, config.Config{}, logging.NewNop()), http.MethodGet, "/health/live", "")
	for name, want := range map[string]string{
		"X-Content-Type-Options":    "nosniff",
		"X-Frame-Options":           "DENY",
		"Referrer-Policy":           "strict-origin-when-cross-origin",
		"Strict-Transport-Security": "max-age=31536000; includeSubDomains",
		"Permissions-Policy":        "geolocation=(), microphone=(), camera=()",
	} {
		if got := w.Header().Get(name); got != want {
			t.Errorf("%s = %q, want %q", name, got, want)
		}
	}
	csp := w.Header().Get("Content-Security-Policy")
	for _, want := range []string{"script-src 'self';", "frame-src 'none';", "object-src 'none';", "frame-ancestors 'none'"} {
		if !strings.Contains(csp, want) {
			t.Errorf("CSP lacks %q: %s", want, csp)
		}
	}
}

func TestBuildDirective(t *testing.T) {
	for _, test := range []struct{ base, extra, want string }{
		{"'self'", "", "'self'"},
		{"'self'", " , ", "'self'"},
		{"'self'", "https://a.test, https://b.test", "'self' https://a.test https://b.test"},
		{"'none'", "", "'none'"},
		{"'none'", "https://a.test", "https://a.test"},
	} {
		if got := buildDirective(test.base, test.extra); got != test.want {
			t.Errorf("buildDirective(%q, %q) = %q, want %q", test.base, test.extra, got, test.want)
		}
	}
}
