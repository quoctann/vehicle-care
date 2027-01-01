// Command api runs the Vehicle Care HTTP server.
package main

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net"
	"net/http"
	"os"
	"os/signal"
	"strconv"
	"syscall"
	"time"

	_ "github.com/jackc/pgx/v5/stdlib"

	"github.com/quoctann/vehicle-care/server/db/migrations"
	googleadapter "github.com/quoctann/vehicle-care/server/internal/adapters/google"
	"github.com/quoctann/vehicle-care/server/internal/adapters/httpapi"
	"github.com/quoctann/vehicle-care/server/internal/adapters/postgres"
	redisadapter "github.com/quoctann/vehicle-care/server/internal/adapters/redis"
	smtpadapter "github.com/quoctann/vehicle-care/server/internal/adapters/smtp"
	"github.com/quoctann/vehicle-care/server/internal/application/datasync"
	"github.com/quoctann/vehicle-care/server/internal/application/user"
	"github.com/quoctann/vehicle-care/server/internal/platform/config"
	"github.com/quoctann/vehicle-care/server/internal/platform/logging"
	"github.com/quoctann/vehicle-care/server/internal/platform/observability"
	"go.uber.org/zap"
)

// datasources holds every store the application uses. Services receive only the
// ones they need.
type datasources struct {
	db       *postgres.DB
	accounts *postgres.AccountStore
	sync     *postgres.SyncStore
	redis    *redisadapter.Store
}

func main() {
	const stopped = "API stopped due to a startup or server error"

	// Until the logger exists, stderr is the only place to report a failure.
	cfg, err := config.Load()
	if err != nil {
		fmt.Fprintf(os.Stderr, "%s: %s\n", stopped, err.Error())
		os.Exit(1)
	}
	logger, err := logging.New(logging.Options{Level: cfg.LogLevel, Environment: cfg.Environment, File: cfg.LogFile})
	if err != nil {
		fmt.Fprintf(os.Stderr, "%s: %s\n", stopped, err.Error())
		os.Exit(1)
	}

	err = run(cfg, logger)
	if err != nil {
		// run returns fixed messages, never raw dependency errors.
		logger.Error(stopped, zap.Error(err))
	}
	_ = logger.Sync()
	if err != nil {
		os.Exit(1)
	}
}

func run(cfg config.Config, logger *logging.Logger) error {
	restoreStdLog, err := logger.RedirectStdLog()
	if err != nil {
		return fmt.Errorf("redirect standard log")
	}
	defer restoreStdLog()

	shutdownTelemetry, err := observability.Init(context.Background(), cfg.Observability)
	if err != nil {
		return fmt.Errorf("initialize observability")
	}
	defer func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if err := shutdownTelemetry(ctx); err != nil {
			// Export errors may contain collector endpoint/credential details.
			logger.Warn("telemetry shutdown incomplete")
		}
	}()

	if cfg.AutoMigrate {
		if err := runAutoMigrate(cfg); err != nil {
			return fmt.Errorf("auto migrate")
		}
		logger.Info("auto migrate: schema up to date")
	}

	stores, closeStores, err := openDatasources(context.Background(), cfg, logger)
	if err != nil {
		return fmt.Errorf("initialize datasource")
	}
	defer closeStores()

	var googleProvider user.IGoogleProvider
	if cfg.GoogleOAuthEnabled {
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		googleProvider, err = googleadapter.New(ctx, cfg.GoogleClientID, cfg.GoogleClientSecret, cfg.GoogleRedirectURL)
		cancel()
		if err != nil {
			return fmt.Errorf("initialize Google OIDC")
		}
	}

	mailer := smtpadapter.New(smtpadapter.Options{
		Address:  net.JoinHostPort(cfg.SMTPHost, strconv.Itoa(cfg.SMTPPort)),
		Host:     cfg.SMTPHost,
		From:     cfg.SMTPFrom,
		FromName: "Xế iu",
		Username: cfg.SMTPUsername,
		Password: cfg.SMTPPassword,
		StartTLS: cfg.SMTPStartTLS,
		Timeout:  cfg.SMTPTimeout,
	})

	observedMailer := smtpadapter.Observe(mailer, logger)
	userService := user.
		NewService(stores.accounts, stores.redis, stores.redis, cfg.SessionTTL).
		WithMailDelivery(observedMailer, stores.redis, cfg.MailFrontendURL, cfg.SMTPTimeout).
		WithMailObserver(observedMailer)

	svc := &httpapi.Service{
		User:        userService,
		Google:      user.NewGoogleService(userService, stores.accounts, stores.redis, googleProvider),
		AuthLimiter: stores.redis,
		APILimiter:  stores.redis,
		DataSync:    datasync.NewService(stores.sync, cfg.SyncMaxBatchSize, cfg.SyncMaxPageSize),
	}
	api := httpapi.New(svc, cfg, logger, stores.db, stores.redis)
	server := &http.Server{
		Addr:              cfg.Address(),
		Handler:           api.Handler(),
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       15 * time.Second,
		WriteTimeout:      30 * time.Second,
		IdleTimeout:       60 * time.Second,
		MaxHeaderBytes:    1 << 20,
	}

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	return serve(ctx, server, logger)
}

func serve(ctx context.Context, server *http.Server, logger *logging.Logger) error {
	errorsCh := make(chan error, 1)
	go func() { errorsCh <- server.ListenAndServe() }()
	logger.Info("server listening", zap.String("address", server.Addr))

	select {
	case err := <-errorsCh:
		if !errors.Is(err, http.ErrServerClosed) {
			return fmt.Errorf("serve HTTP")
		}
		return nil
	case <-ctx.Done():
	}

	shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	if err := server.Shutdown(shutdownCtx); err != nil {
		_ = server.Close()
		return fmt.Errorf("graceful shutdown")
	}

	return nil
}

func runAutoMigrate(cfg config.Config) error {
	db, err := sql.Open("pgx", cfg.Database.DSN())
	if err != nil {
		return fmt.Errorf("open database: %w", err)
	}
	defer db.Close()

	if err := db.Ping(); err != nil {
		return fmt.Errorf("ping database: %w", err)
	}

	return migrations.Up(db)
}

func openDatasources(ctx context.Context, cfg config.Config, logger *logging.Logger) (*datasources, func(), error) {
	db, err := postgres.Open(ctx, cfg.Database.DSN())
	if err != nil {
		return nil, nil, err
	}

	redisClient, err := redisadapter.NewClient(redisadapter.Options{
		Addr:         cfg.RedisAddr,
		Password:     cfg.RedisPassword,
		DB:           cfg.RedisDB,
		TLSEnabled:   cfg.RedisTLSEnabled,
		DialTimeout:  cfg.RedisDialTimeout,
		ReadTimeout:  cfg.RedisReadTimeout,
		WriteTimeout: cfg.RedisWriteTimeout,
		PoolSize:     cfg.RedisPoolSize,
		MinIdleConns: cfg.RedisMinIdleConns,
		MaxRetries:   cfg.RedisMaxRetries,
	})
	if err != nil {
		_ = db.Close()
		return nil, nil, err
	}
	closeFn := func() {
		_ = db.Close()
		_ = redisClient.Close()
	}

	return &datasources{
		db:       db,
		accounts: postgres.NewAccountStore(db),
		sync:     postgres.NewSyncStore(db, logger),
		redis:    redisadapter.NewStore(redisClient),
	}, closeFn, nil
}
