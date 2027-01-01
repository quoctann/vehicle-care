package postgres

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jmoiron/sqlx"

	"github.com/quoctann/vehicle-care/server/internal/adapters/postgres/seed"
	"github.com/quoctann/vehicle-care/server/internal/adapters/postgres/sqlcgen/accountdb"
	"github.com/quoctann/vehicle-care/server/internal/adapters/postgres/sqlcgen/syncdb"
	app_user "github.com/quoctann/vehicle-care/server/internal/application/user"
	"github.com/quoctann/vehicle-care/server/internal/domain"
)

const pgUniqueViolation = "23505"

// AccountStore keeps accounts and their Google identities.
type AccountStore struct {
	db      *sqlx.DB
	queries *accountdb.Queries
}

var (
	_ app_user.IAccountStore        = (*AccountStore)(nil)
	_ app_user.IGoogleIdentityStore = (*AccountStore)(nil)
)

func NewAccountStore(db *DB) *AccountStore {
	return &AccountStore{db: db.pool, queries: accountdb.New(db.pool)}
}

// startAccountSync gives a new account its sequence and default catalog. It must
// share the transaction that inserts the account: no account may exist without them.
func startAccountSync(ctx context.Context, tx *sqlx.Tx, accountID string) error {
	queries := syncdb.New(tx)
	if err := queries.CreateAccountSequence(ctx, accountID); err != nil {
		return fmt.Errorf("postgres: create account sequence: %w", err)
	}
	if err := seed.SeedAccountPartTypes(ctx, queries, accountID, time.Now().UTC()); err != nil {
		return fmt.Errorf("postgres: seed account part types: %w", err)
	}
	return nil
}

func (s *AccountStore) CreateAccount(ctx context.Context, account domain.Account) error {
	tx, err := s.db.BeginTxx(ctx, nil)
	if err != nil {
		return fmt.Errorf("postgres: begin create account: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	queries := accountdb.New(tx)

	if err := queries.InsertAccount(ctx, accountdb.InsertAccountParams{
		ID:            account.ID,
		Email:         account.Email,
		Name:          nullableString(account.Name),
		Timezone:      account.Timezone,
		EmailVerified: account.EmailVerified,
		PasswordHash:  account.PasswordHash,
	}); err != nil {
		if isUniqueViolation(err, "accounts_email_unique") {
			return app_user.ErrAccountExists
		}
		return fmt.Errorf("postgres: insert account: %w", err)
	}

	if err := startAccountSync(ctx, tx, account.ID); err != nil {
		return err
	}

	if err := tx.Commit(); err != nil {
		return fmt.Errorf("postgres: commit create account: %w", err)
	}

	return nil
}

func (s *AccountStore) AccountByEmail(ctx context.Context, email string) (*domain.Account, error) {
	row, err := s.queries.AccountByEmail(ctx, email)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, app_user.ErrAccountNotFound
		}
		return nil, fmt.Errorf("postgres: find account by email: %w", err)
	}

	account := domain.Account{
		ID:            row.ID,
		Email:         row.Email,
		Timezone:      row.Timezone,
		EmailVerified: row.EmailVerified,
		PasswordHash:  row.PasswordHash,
		AuthVersion:   row.AuthVersion,
	}
	if row.Name.Valid {
		value := row.Name.String
		account.Name = &value
	}

	return &account, nil
}

func (s *AccountStore) AccountByID(ctx context.Context, id string) (*domain.Account, error) {
	row, err := s.queries.AccountByID(ctx, id)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, app_user.ErrAccountNotFound
		}
		return nil, fmt.Errorf("postgres: find account by id: %w", err)
	}

	account := domain.Account{
		ID:            row.ID,
		Email:         row.Email,
		Timezone:      row.Timezone,
		EmailVerified: row.EmailVerified,
		PasswordHash:  row.PasswordHash,
		AuthVersion:   row.AuthVersion,
	}
	if row.Name.Valid {
		value := row.Name.String
		account.Name = &value
	}

	return &account, nil
}

func (s *AccountStore) SetEmailVerified(ctx context.Context, accountID string) error {
	if err := s.queries.SetEmailVerified(ctx, accountID); err != nil {
		return fmt.Errorf("postgres: set email verified: %w", err)
	}
	return nil
}

func (s *AccountStore) UpdateAccountTimezone(ctx context.Context, accountID, timezone string) (*domain.Account, error) {
	row, err := s.queries.UpdateAccountTimezone(ctx, accountdb.UpdateAccountTimezoneParams{ID: accountID, Timezone: timezone})
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, app_user.ErrAccountNotFound
		}
		return nil, fmt.Errorf("postgres: update account timezone: %w", err)
	}

	account := domain.Account{
		ID:            row.ID,
		Email:         row.Email,
		Timezone:      row.Timezone,
		EmailVerified: row.EmailVerified,
		PasswordHash:  row.PasswordHash,
		AuthVersion:   row.AuthVersion,
	}
	if row.Name.Valid {
		value := row.Name.String
		account.Name = &value
	}

	return &account, nil
}

// SetPassword atomically changes credentials and revokes sessions. The version
// predicate serializes concurrent resets without allowing a stale token to win.
func (s *AccountStore) SetPassword(ctx context.Context, accountID string, passwordHash []byte, expectedAuthVersion int64) error {
	rows, err := s.queries.SetPassword(ctx, accountdb.SetPasswordParams{ID: accountID, PasswordHash: passwordHash, AuthVersion: expectedAuthVersion})
	if err != nil {
		return fmt.Errorf("postgres: set password: %w", err)
	}
	if rows != 1 {
		return app_user.ErrAuthVersionChanged
	}
	return nil
}

func nullableString(value *string) sql.NullString {
	if value == nil {
		return sql.NullString{}
	}
	return sql.NullString{String: *value, Valid: true}
}

// isUniqueViolation reports whether err is a PostgreSQL unique_violation
// (SQLSTATE 23505), optionally scoped to a specific constraint name.
func isUniqueViolation(err error, constraint string) bool {
	var pgErr *pgconn.PgError
	if !errors.As(err, &pgErr) || pgErr.Code != pgUniqueViolation {
		return false
	}
	return constraint == "" || pgErr.ConstraintName == constraint
}
