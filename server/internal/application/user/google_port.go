package user

import (
	"context"
	"errors"
	"time"

	"github.com/quoctann/vehicle-care/server/internal/domain"
)

var (
	ErrGoogleEmailExists     = errors.New("email_exists")
	ErrGoogleIdentityLinked  = errors.New("identity_linked")
	ErrGoogleAlreadyLinked   = errors.New("already_linked")
	ErrGoogleInvalidIdentity = errors.New("invalid_identity")
)

const GoogleStateTTL = 10 * time.Minute

type GoogleState struct {
	AuthVersion int64
	Nonce       string
	Verifier    string
	Browser     string
	Purpose     string
	AccountID   string
	SessionID   string
}

type GoogleClaims struct {
	Subject      string
	Email        string
	Name         string
	EmailTrusted bool
}

type IGoogleProvider interface {
	AuthorizationURL(state, nonce, verifier string) string
	Verify(context.Context, string, string, string) (GoogleClaims, error)
}

// IGoogleIdentityStore links Google subjects to accounts.
type IGoogleIdentityStore interface {
	GoogleAccount(ctx context.Context, subject, email, name string, verified bool) (*domain.Account, error)
	LinkGoogle(ctx context.Context, accountID, subject string, expectedAuthVersion int64) error
	GoogleLinked(ctx context.Context, accountID string) (bool, error)
}

// IGoogleStateStore keeps short-lived, single-use authorization transactions.
type IGoogleStateStore interface {
	SaveGoogleState(ctx context.Context, key string, state GoogleState, ttl time.Duration) error
	TakeGoogleState(ctx context.Context, key string) (GoogleState, bool, error)
}
