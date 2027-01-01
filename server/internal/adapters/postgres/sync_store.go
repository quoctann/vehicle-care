package postgres

import (
	"github.com/jmoiron/sqlx"
	"log/slog"

	"github.com/quoctann/vehicle-care/server/internal/adapters/postgres/sqlcgen/syncdb"
	"github.com/quoctann/vehicle-care/server/internal/application/datasync"
)

// SyncStore keeps the synced entities, the changefeed and mutation ACKs.
type SyncStore struct {
	db      *sqlx.DB
	queries *syncdb.Queries
	logger  *slog.Logger
}

var _ datasync.IPorts = (*SyncStore)(nil)

// NewSyncStore needs a logger because the sync protocol reports storage
// failures to clients only as a generic result.
func NewSyncStore(db *DB, logger *slog.Logger) *SyncStore {
	return &SyncStore{db: db.pool, queries: syncdb.New(db.pool), logger: logger}
}
