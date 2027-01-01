package postgres

import (
	"context"
	"fmt"

	"github.com/quoctann/vehicle-care/server/internal/adapters/postgres/sqlcgen/syncdb"
	"github.com/quoctann/vehicle-care/server/internal/application/datasync"
	"github.com/quoctann/vehicle-care/server/internal/domain"
)

type odometerLogSnapshot struct{ datasync.OdometerLogPayload }

// odometerLogHandler is append-only: editing or deleting a reading would shift
// the baselines of derived reminders, so a second mutation for the same ID is
// always a duplicate, never a conflict.
var odometerLogHandler = entityHandler{
	decode: decodeAs(datasync.DecodeOdometerLog, func(p datasync.OdometerLogPayload) entitySnapshot { return odometerLogSnapshot{p} }),
	canonical: func(ctx context.Context, m *mutationTx) ([]byte, error) {
		return m.queries.CanonicalOdometerLogPayload(ctx, syncdb.CanonicalOdometerLogPayloadParams{AccountID: m.accountID, ID: m.mutation.EntityID})
	},
	findApplied: func(ctx context.Context, m *mutationTx) (rowVersion, error) {
		row, err := m.queries.FindOdometerLog(ctx, syncdb.FindOdometerLogParams{AccountID: m.accountID, ID: m.mutation.EntityID})
		return rowVersion{seq: row.ServerSeq, syncedAt: row.ServerSyncedAt}, err
	},
}

func (s odometerLogSnapshot) checkReferences(ctx context.Context, m *mutationTx) (*domain.Rejection, error) {
	return m.checkVehicle(ctx, s.VehicleID)
}

func (s odometerLogSnapshot) write(ctx context.Context, m *mutationTx, version rowVersion) (*domain.Rejection, error) {
	if err := m.queries.InsertOdometerLog(ctx, syncdb.InsertOdometerLogParams{
		AccountID:      m.accountID,
		ID:             m.mutation.EntityID,
		VehicleID:      s.VehicleID,
		OdometerKm:     numericString(s.OdometerKm),
		RecordedAt:     s.RecordedAt,
		Source:         s.Source,
		Note:           nullString(s.Note),
		ServerSeq:      version.seq,
		ServerSyncedAt: version.syncedAt,
	}); err != nil {
		return nil, fmt.Errorf("insert odometer_log: %w", err)
	}
	return nil, nil
}
