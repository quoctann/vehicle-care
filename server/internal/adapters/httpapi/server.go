// Package httpapi exposes application use cases through Gin HTTP routes.
package httpapi

import (
	"context"
	"net/http"
	"net/netip"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/quoctann/vehicle-care/server/internal/application/datasync"
	"github.com/quoctann/vehicle-care/server/internal/application/user"
	"github.com/quoctann/vehicle-care/server/internal/platform/config"
	"github.com/quoctann/vehicle-care/server/internal/platform/logging"
)

const (
	requestIDKey = "request_id"
	sessionIDKey = "session_id"
	sessionKey   = "session"
	accountKey   = "account"
)

// IPinger reports whether a backing dependency (database, cache, ...) is
// reachable. Both the PostgreSQL and Redis adapters implement it.
type IPinger interface {
	Ping(ctx context.Context) error
}

// Server owns the HTTP adapter and its transport configuration.
type Server struct {
	cfg     config.Config
	logger  *logging.Logger
	router  *gin.Engine
	pingers []IPinger

	userService     *user.Service
	datasyncService *datasync.Service
	googleService   *user.GoogleService
	authLimiter     AuthLimiter
	apiLimiter      RateLimiter
	trustedProxies  []netip.Prefix
}

type Service struct {
	User        *user.Service
	DataSync    *datasync.Service
	Google      *user.GoogleService
	AuthLimiter AuthLimiter
	APILimiter  RateLimiter
}

func New(svc *Service, cfg config.Config, logger *logging.Logger, pingers ...IPinger) *Server {
	if cfg.Environment == "production" {
		gin.SetMode(gin.ReleaseMode)
	}

	s := &Server{
		cfg:             cfg,
		logger:          logger,
		pingers:         pingers,
		userService:     svc.User,
		datasyncService: svc.DataSync,
		googleService:   svc.Google,
		authLimiter:     svc.AuthLimiter,
		apiLimiter:      svc.APILimiter,
	}
	if s.apiLimiter == nil {
		s.apiLimiter, _ = svc.AuthLimiter.(RateLimiter)
	}

	router := gin.New()
	// Never trust attacker-controlled forwarding headers by default.
	if err := cfg.ValidateTrustedProxies(); err != nil {
		panic("invalid trusted proxy configuration")
	}
	if err := router.SetTrustedProxies(cfg.TrustedProxies); err != nil {
		panic("invalid trusted proxy configuration")
	}
	router.Use(
		s.requestID(),
		s.telemetry(),
		s.accessLog(),
		s.recovery(),
		s.securityHeaders(CSPOption{}),
		s.cors(),
		s.limitBody(),
	)
	s.trustedProxies = parseTrustedProxies(cfg.TrustedProxies)
	s.router = router
	s.routes()

	return s
}

func (s *Server) Handler() http.Handler {
	return s.router
}

// routes wires the HTTP handlers. With the recommended same-origin proxy
// topology, normal API calls and the Google OAuth callback share the public
// application origin, so session/CSRF cookies remain on one host and CORS is
// unnecessary. /health/* are intended for Kubernetes probes and are not
// exposed through the frontend nginx proxy.
func (s *Server) routes() {
	s.router.Use(s.rateAPI())
	s.router.GET("/health/live", func(c *gin.Context) { c.JSON(http.StatusOK, gin.H{"status": "ok"}) })
	s.router.GET("/health/ready", s.ready)

	s.router.POST("/auth/signup", s.rateAuth(), s.signup)
	s.router.POST("/auth/login", s.rateAuth(), s.login)
	s.router.POST("/auth/verify-email", s.rateAuth(), s.verifyEmail)
	s.router.POST("/auth/verify-email/resend", s.rateAuth(), s.resendVerification)
	s.router.POST("/auth/password/forgot", s.rateAuth(), s.forgotPassword)
	s.router.POST("/auth/password/reset", s.rateAuth(), s.resetPassword)
	s.router.GET("/auth/google/start", s.rateAuth(), s.googleStart)
	s.router.GET("/auth/google/callback", s.googleCallback)

	authenticated := s.router.Group("")
	authenticated.Use(s.requireSession())
	authenticated.GET("/auth/session", s.getSession)
	authenticated.GET("/auth/google/status", s.googleStatus)
	authenticated.GET("/sync/pull", s.pull)
	authenticated.GET("/part-types", s.listPartTypes)

	protected := authenticated.Group("")
	protected.Use(s.requireCSRF())
	protected.POST("/auth/logout", s.logout)
	protected.POST("/auth/google/link", s.rateAuth(), s.googleLink)
	protected.POST("/account/timezone", s.updateTimezone)
	protected.POST("/devices/register", s.registerDevice)
	protected.POST("/sync/push", s.push)
}

// ready reports 503 if any backing dependency (Postgres, Redis) fails a
// short ping, so orchestrators don't route traffic to an instance that can't
// actually serve requests.
func (s *Server) ready(c *gin.Context) {
	ctx, cancel := context.WithTimeout(c.Request.Context(), 2*time.Second)
	defer cancel()

	for _, pinger := range s.pingers {
		if err := pinger.Ping(ctx); err != nil {
			c.JSON(http.StatusServiceUnavailable, gin.H{"status": "unavailable"})
			return
		}
	}

	c.JSON(http.StatusOK, gin.H{"status": "ready"})
}
