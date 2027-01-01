// Package postgres implements the account and sync storage ports (port.go in
// application/user and application/datasync) on top of PostgreSQL. AccountStore
// and SyncStore share one pool but see only their own queries. sqlx owns
// connection setup and transaction orchestration; sqlc (sqlcgen/accountdb and
// sqlcgen/syncdb) owns typed, generated queries that never cross this package
// boundary.
package postgres

import (
	"context"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/stdlib"
	"github.com/jmoiron/sqlx"
)

// Pool tuning defaults. These are conservative values for a single API
// replica talking to a small managed PostgreSQL instance; they are not
// mandated by the plan and can be revisited once real load is observed.
const (
	defaultMaxOpenConns    = 25
	defaultMaxIdleConns    = 25
	defaultConnMaxLifetime = 30 * time.Minute
	defaultConnMaxIdleTime = 5 * time.Minute
)

// DB is the connection pool that the stores in this package share.
type DB struct {
	pool *sqlx.DB
}

// Open opens a PostgreSQL connection pool for dsn and verifies connectivity
// with a ping before returning.
func Open(ctx context.Context, dsn string) (*DB, error) {
	config, err := pgx.ParseConfig(dsn)
	if err != nil {
		return nil, fmt.Errorf("postgres: open: %w", err)
	}
	config.Tracer = queryTracer{}
	sqlDB := stdlib.OpenDB(*config)

	sqlDB.SetMaxOpenConns(defaultMaxOpenConns)
	sqlDB.SetMaxIdleConns(defaultMaxIdleConns)
	sqlDB.SetConnMaxLifetime(defaultConnMaxLifetime)
	sqlDB.SetConnMaxIdleTime(defaultConnMaxIdleTime)

	db := sqlx.NewDb(sqlDB, "pgx")

	pingCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	if err := db.PingContext(pingCtx); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("postgres: ping: %w", err)
	}

	return &DB{pool: db}, nil
}

// Ping reports whether the database is reachable.
func (d *DB) Ping(ctx context.Context) error {
	if err := d.pool.PingContext(ctx); err != nil {
		return fmt.Errorf("postgres: ping: %w", err)
	}
	return nil
}

// Close releases the underlying connection pool.
func (d *DB) Close() error {
	return d.pool.Close()
}
