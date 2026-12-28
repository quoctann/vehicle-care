// Package config loads environment-first server configuration.
package config

import (
	"fmt"
	"net/netip"
	"net/url"
	"strings"
	"time"

	"github.com/caarlos0/env/v11"
	"github.com/joho/godotenv"
	"github.com/quoctann/vehicle-care/server/internal/platform/logging"
)

const (
	Local       string = "local"
	Development string = "development"
	Production  string = "production"
)

type Database struct {
	Host     string `env:"DB_HOST,required"`
	Port     int    `env:"DB_PORT" envDefault:"5432"`
	User     string `env:"DB_USER,required"`
	Password string `env:"DB_PASSWORD,required"`
	Name     string `env:"DB_NAME,required"`
	SSLMode  string `env:"DB_SSLMODE" envDefault:"disable"`
}

// DSN builds the postgres:// connection string pgx/database-sql expects.
func (d Database) DSN() string {
	u := url.URL{
		Scheme: "postgres",
		User:   url.UserPassword(d.User, d.Password),
		Host:   fmt.Sprintf("%s:%d", d.Host, d.Port),
		Path:   "/" + d.Name,
	}
	q := u.Query()
	q.Set("sslmode", d.SSLMode)
	u.RawQuery = q.Encode()
	return u.String()
}

type Config struct {
	Environment string `env:"APP_ENV" envDefault:"development"`
	HTTPHost    string `env:"HTTP_HOST" envDefault:"0.0.0.0"`
	HTTPPort    string `env:"HTTP_PORT" envDefault:"8080"`

	// FrontendOrigin is the public origin serving the SPA. It drives CORS and
	// origin checks. With the recommended same-origin proxy topology this is
	// the public application origin, e.g. https://app.example.com, not a
	// separate backend hostname.
	FrontendOrigin string `env:"FRONTEND_ORIGIN" envDefault:"http://localhost:5173"`

	// FrontendRedirectURL is where the browser is sent after a successful
	// Google OAuth callback. It must be an origin (no path). In production it
	// should match FRONTEND_ORIGIN.
	FrontendRedirectURL string `env:"FRONTEND_REDIRECT_URL" envDefault:"http://localhost:5173"`

	// CookieSecure sets the Secure flag on session and CSRF cookies. Must be
	// true in production over HTTPS; required when GOOGLE_OAUTH_ENABLED=true
	// in production.
	CookieSecure bool `env:"COOKIE_SECURE" envDefault:"false"`

	// CookieDomain scopes cookies. Leave empty for host-only cookies tied to
	// the exact public application host. Only set a parent domain (e.g.
	// .example.com) if the SPA is intentionally served across subdomains.
	CookieDomain string `env:"COOKIE_DOMAIN"`

	SessionTTL            time.Duration `env:"SESSION_TTL" envDefault:"720h"`
	SyncMaxBatchSize      int           `env:"SYNC_MAX_BATCH_SIZE" envDefault:"100"`
	SyncMaxPageSize       int           `env:"SYNC_MAX_PAGE_SIZE" envDefault:"100"`
	APIRateLimitPerMinute int           `env:"API_RATE_LIMIT_PER_MINUTE" envDefault:"600"`
	APIRateLimitBurst     int           `env:"API_RATE_LIMIT_BURST" envDefault:"120"`
	// AutoMigrate applies pending schema migrations before the API starts
	// listening. Local dev convenience only — defaults off so production/k8s
	// keeps migrations as a separate, explicit deploy step (see
	// .docs/decision.md). Safe even if left on with multiple replicas:
	// migrations.Up takes a Postgres advisory lock for the duration of the
	// run.
	AutoMigrate bool `env:"AUTO_MIGRATE" envDefault:"false"`

	Database      Database
	Observability Observability
	LogFile       string `env:"LOG_FILE"`
	// LogLevel is debug, info, warn or error. Empty selects info in production
	// and debug elsewhere. Startup rejects any other value.
	LogLevel string `env:"LOG_LEVEL"`

	RedisAddr         string        `env:"REDIS_ADDR" envDefault:"localhost:6379"`
	RedisPassword     string        `env:"REDIS_PASSWORD"`
	RedisDB           int           `env:"REDIS_DB" envDefault:"0"`
	RedisTLSEnabled   bool          `env:"REDIS_TLS_ENABLED" envDefault:"false"`
	RedisDialTimeout  time.Duration `env:"REDIS_DIAL_TIMEOUT" envDefault:"5s"`
	RedisReadTimeout  time.Duration `env:"REDIS_READ_TIMEOUT" envDefault:"3s"`
	RedisWriteTimeout time.Duration `env:"REDIS_WRITE_TIMEOUT" envDefault:"3s"`
	RedisPoolSize     int           `env:"REDIS_POOL_SIZE" envDefault:"20"`
	RedisMinIdleConns int           `env:"REDIS_MIN_IDLE_CONNS" envDefault:"5"`
	RedisMaxRetries   int           `env:"REDIS_MAX_RETRIES" envDefault:"3"`

	// GoogleOAuthEnabled toggles Google OIDC routes. When true,
	// GOOGLE_CLIENT_ID, GOOGLE_CLIENT_SECRET and GOOGLE_REDIRECT_URL must all
	// be configured and consistent with the Google Cloud client.
	GoogleOAuthEnabled bool   `env:"GOOGLE_OAUTH_ENABLED" envDefault:"false"`
	GoogleClientID     string `env:"GOOGLE_CLIENT_ID"`
	GoogleClientSecret string `env:"GOOGLE_CLIENT_SECRET"`

	// GoogleRedirectURL is the exact URI registered in Google Cloud. With the
	// same-origin frontend proxy topology this is the public application
	// origin plus /auth/google/callback, e.g.
	// https://app.example.com/auth/google/callback. The path must be exactly
	// /auth/google/callback.
	GoogleRedirectURL string `env:"GOOGLE_REDIRECT_URL"`

	// TrustedProxies lists the IPs/CIDRs of the real reverse-proxy chain
	// (frontend nginx, Ingress, load balancer). Only these peers may supply
	// the client IP used for rate limiting, through CF-Connecting-IP first and
	// X-Forwarded-For otherwise. Leave empty to ignore all forwarding headers.
	// Never set to 0.0.0.0/0 or ::/0.
	TrustedProxies []string `env:"TRUSTED_PROXIES"`

	MailFrontendURL string        `env:"MAIL_FRONTEND_URL" envDefault:"http://localhost:5173"`
	SMTPHost        string        `env:"SMTP_HOST" envDefault:"localhost"`
	SMTPPort        int           `env:"SMTP_PORT" envDefault:"1025"`
	SMTPFrom        string        `env:"SMTP_FROM" envDefault:"noreply@vehicle-care.local"`
	SMTPUsername    string        `env:"SMTP_USERNAME"`
	SMTPPassword    string        `env:"SMTP_PASSWORD"`
	SMTPStartTLS    bool          `env:"SMTP_STARTTLS" envDefault:"false"`
	SMTPTimeout     time.Duration `env:"SMTP_TIMEOUT" envDefault:"5s"`
}

// Load reads an optional local .env without overriding injected environment
// variables, then parses and validates the environment into Config.
func Load() (Config, error) {
	_ = godotenv.Load(".env", "../.env")
	var cfg Config
	if err := env.Parse(&cfg); err != nil {
		return Config{}, err
	}
	if err := cfg.ValidateTrustedProxies(); err != nil {
		return Config{}, err
	}
	if err := cfg.ValidateGoogle(); err != nil {
		return Config{}, err
	}
	if err := cfg.ValidateRateLimit(); err != nil {
		return Config{}, err
	}
	if _, err := logging.ParseLevel(cfg.LogLevel, cfg.Environment); err != nil {
		return Config{}, err
	}
	if err := cfg.Observability.Validate(); err != nil {
		return Config{}, err
	}
	return cfg, cfg.ValidateMail()
}

// Only explicit IPs/CIDRs are accepted; an empty list trusts no proxy.
func (c Config) ValidateTrustedProxies() error {
	for _, raw := range c.TrustedProxies {
		if _, err := netip.ParseAddr(raw); err == nil {
			continue
		}
		prefix, err := netip.ParsePrefix(raw)
		if err != nil || prefix.Bits() == 0 {
			return fmt.Errorf("TRUSTED_PROXIES requires explicit IPs or non-global CIDRs")
		}
	}
	return nil
}

// ValidateGoogle checks the two distinct redirect destinations: Google returns
// to the exact backend callback, then the backend redirects to the frontend
// origin. Production requires HTTPS redirects and Secure transaction cookies.
func (c Config) ValidateGoogle() error {
	if !c.GoogleOAuthEnabled {
		return nil
	}

	if c.Environment == Production && !c.CookieSecure {
		return fmt.Errorf("Google OAuth requires COOKIE_SECURE=true in production")
	}

	if strings.TrimSpace(c.GoogleClientID) == "" || strings.TrimSpace(c.GoogleClientSecret) == "" {
		return fmt.Errorf("Google OAuth requires client ID and secret")
	}

	for _, raw := range []string{c.GoogleRedirectURL, c.FrontendRedirectURL} {
		u, err := url.Parse(raw)
		if err != nil || u.Host == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" || (u.Scheme != "https" && !(u.Scheme == "http" && (u.Hostname() == "localhost" || u.Hostname() == "127.0.0.1"))) {
			return fmt.Errorf("invalid Google OAuth redirect configuration")
		}
		if c.Environment == Production && u.Scheme != "https" {
			return fmt.Errorf("Google OAuth requires HTTPS redirects in production")
		}
	}

	u, _ := url.Parse(c.GoogleRedirectURL)
	if u.Path != "/auth/google/callback" {
		return fmt.Errorf("Google redirect must use /auth/google/callback")
	}

	frontend, _ := url.Parse(c.FrontendRedirectURL)
	if frontend.Path != "" && frontend.Path != "/" {
		return fmt.Errorf("FRONTEND_REDIRECT_URL must be an origin")
	}

	return nil
}

// Address returns the configured listen address.
func (c Config) Address() string { return c.HTTPHost + ":" + c.HTTPPort }
