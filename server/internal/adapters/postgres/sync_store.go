package postgres

import (
	"github.com/jmoiron/sqlx"

	"github.com/quoctann/vehicle-care/server/internal/adapters/postgres/sqlcgen/syncdb"
	"github.com/quoctann/vehicle-care/server/internal/application/datasync"
	"github.com/quoctann/vehicle-care/server/internal/platform/logging"
)

// SyncStore keeps the synced entities, the changefeed and mutation ACKs.
type SyncStore struct {
	db      *sqlx.DB
	queries *syncdb.Queries
	logger  *logging.Logger
}

var _ datasync.IPorts = (*SyncStore)(nil)

// NewSyncStore needs a logger because the sync protocol reports storage
// failures to clients only as a generic result.
func NewSyncStore(db *DB, logger *logging.Logger) *SyncStore {
	return &SyncStore{db: db.pool, queries: syncdb.New(db.pool), logger: logger}
}
