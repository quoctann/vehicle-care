package redis

import (
	"context"
	"fmt"

	goredis "github.com/redis/go-redis/v9"

	"github.com/quoctann/vehicle-care/server/internal/application/user"
)

// Store is the Redis-backed implementation of the session, token and Google
// state ports, and of the rate limiters.
type Store struct {
	client *goredis.Client
}

// NewStore wraps an already-connected Redis client.
func NewStore(client *goredis.Client) *Store {
	client.AddHook(tracingHook{})
	return &Store{client: client}
}

// Ping verifies connectivity to the backing Redis server.
func (s *Store) Ping(ctx context.Context) error {
	if err := s.client.Ping(ctx).Err(); err != nil {
		return fmt.Errorf("redis: ping: %w", err)
	}
	return nil
}

var (
	_ user.ISessionStore     = (*Store)(nil)
	_ user.ITokenStore       = (*Store)(nil)
	_ user.IGoogleStateStore = (*Store)(nil)
	_ user.IMailLimiter      = (*Store)(nil)
)
