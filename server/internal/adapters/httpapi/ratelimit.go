package httpapi

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"net/http"
	"net/netip"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	app "github.com/quoctann/vehicle-care/server/internal/application"
	"github.com/quoctann/vehicle-care/server/internal/platform/config"
)

const (
	loginRateLimit  = 10
	loginRateWindow = 15 * time.Minute
)

type AuthLimiter interface {
	AllowAuth(context.Context, string, int, time.Duration) (bool, error)
}

// RateLimiter supports separate burst/refill quotas and precise retry guidance.
type RateLimiter interface {
	AllowRate(context.Context, string, int, int, time.Duration) (bool, time.Duration, error)
}

func (s *Server) allowAuth(ctx context.Context, key string, limit int, window time.Duration) (bool, time.Duration, error) {
	if limiter, ok := s.authLimiter.(RateLimiter); ok {
		return limiter.AllowRate(ctx, key, limit, limit, window)
	}
	if s.authLimiter == nil {
		if s.cfg.Environment == config.Production {
			return false, 0, errors.New("authentication limiter unavailable")
		}
		return true, 0, nil
	}

	ok, err := s.authLimiter.AllowAuth(ctx, key, limit, window)
	// Legacy implementations expose no exact retry time; the whole window is
	// conservative. The Redis adapter always takes the precise path above.
	return ok, window, err
}

// rateSubject groups IPv6 by /64: one subscriber usually controls the whole
// prefix, so counting single addresses would hand out unlimited fresh buckets.
func rateSubject(ip netip.Addr) string {
	if !ip.IsValid() {
		return "unknown"
	}
	if ip.Is6() {
		prefix, _ := ip.Prefix(64)
		return prefix.String()
	}
	return ip.String()
}

// allowLogin bounds password guessing against one account across many IPs. It
// runs before the account lookup, so it does not reveal whether one exists.
// Existing sessions are unaffected when an attacker exhausts the bucket.
func (s *Server) allowLogin(c *gin.Context, email string) bool {
	digest := sha256.Sum256([]byte(strings.ToLower(strings.TrimSpace(email))))
	ok, retry, err := s.allowAuth(c.Request.Context(), "login:"+hex.EncodeToString(digest[:]), loginRateLimit, loginRateWindow)
	if err != nil || !ok {
		s.rejectRate(c, err, retry)
		return false
	}
	return true
}

func (s *Server) rateAuth() gin.HandlerFunc {
	return func(c *gin.Context) {
		ip := s.clientIP(c)
		ok, retry, err := s.allowAuth(c.Request.Context(), "ip:"+rateSubject(ip), 30, time.Minute)
		if err != nil || !ok {
			s.rejectRate(c, err, retry)
			return
		}
		c.Next()
	}
}

func (s *Server) rateAPI() gin.HandlerFunc {
	return func(c *gin.Context) {
		path := c.Request.URL.Path
		if c.Request.Method == http.MethodOptions || path == "/health/live" || path == "/health/ready" || path == "/auth/google/callback" {
			c.Next()
			return
		}

		if s.apiLimiter == nil {
			if s.cfg.Environment == config.Production {
				s.rejectRate(c, errors.New("API limiter unavailable"), 0)
				return
			}
			c.Next()
			return
		}

		capacity, refill := s.cfg.APIRateLimitBurst, s.cfg.APIRateLimitPerMinute
		// Constructors in tests can use a zero-value config; environment loading
		// validates positive values and supplies these defaults in real deployments.
		if capacity == 0 {
			capacity = 120
		}
		if refill == 0 {
			refill = 600
		}

		ip := s.clientIP(c)
		ok, retry, err := s.apiLimiter.AllowRate(c.Request.Context(), "api:ip:"+rateSubject(ip), capacity, refill, time.Minute)
		if err != nil || !ok {
			s.rejectRate(c, err, retry)
			return
		}
		c.Next()
	}
}

func (s *Server) rejectRate(c *gin.Context, err error, retry time.Duration) {
	if err == nil {
		seconds := retry / time.Second
		if retry%time.Second != 0 {
			seconds++
		}
		if seconds < 1 {
			seconds = 1
		}
		c.Header("Retry-After", strconv.FormatInt(int64(seconds), 10))
	}

	if c.Request.URL.Path == "/auth/google/start" {
		s.googleRedirect(c, "login", "unavailable")
	} else {
		s.writeAuthLimitError(c, err)
	}

	c.Abort()
}

func (s *Server) writeAuthLimitError(c *gin.Context, err error) {
	status, code := http.StatusTooManyRequests, app.ErrRateLimited
	if err != nil {
		status, code = http.StatusServiceUnavailable, app.ErrInternalError
	}
	s.writeAPIError(c, status, code, "Requests temporarily unavailable.", true)
}
