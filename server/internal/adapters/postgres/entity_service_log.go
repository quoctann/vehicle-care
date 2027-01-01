package postgres

import (
	"context"
	"fmt"

	"github.com/quoctann/vehicle-care/server/internal/adapters/postgres/sqlcgen/syncdb"
	"github.com/quoctann/vehicle-care/server/internal/application/datasync"
	"github.com/quoctann/vehicle-care/server/internal/domain"
)

type serviceLogSnapshot struct{ datasync.ServiceLogPayload }

var serviceLogHandler = entityHandler{
	decode: decodeAs(datasync.DecodeServiceLog, func(p datasync.ServiceLogPayload) entitySnapshot { return serviceLogSnapshot{p} }),
	canonical: func(ctx context.Context, m *mutationTx) ([]byte, error) {
		return m.queries.CanonicalServiceLogPayload(ctx, syncdb.CanonicalServiceLogPayloadParams{AccountID: m.accountID, ID: m.mutation.EntityID})
	},
	lock: func(ctx context.Context, m *mutationTx) error {
		_, err := m.queries.LockServiceLogForUpdate(ctx, syncdb.LockServiceLogForUpdateParams{AccountID: m.accountID, ID: m.mutation.EntityID})
		return err
	},
}

func (s serviceLogSnapshot) checkReferences(ctx context.Context, m *mutationTx) (*domain.Rejection, error) {
	return m.checkVehicleAndPartType(ctx, s.VehicleID, s.PartTypeID)
}

func (s serviceLogSnapshot) write(ctx context.Context, m *mutationTx, version rowVersion) (*domain.Rejection, error) {
	if err := m.queries.UpsertServiceLog(ctx, syncdb.UpsertServiceLogParams{
		AccountID:          m.accountID,
		ID:                 m.mutation.EntityID,
		VehicleID:          s.VehicleID,
		PartTypeID:         s.PartTypeID,
		ServicedAt:         s.ServicedAt,
		OdometerKmSnapshot: nullNumericString(s.OdometerKmSnapshot),
		Cost:               nullNumericString(s.Cost),
		Note:               nullString(s.Note),
		DeletedAt:          nullTime(s.DeletedAt),
		ServerSeq:          version.seq,
		ServerSyncedAt:     version.syncedAt,
	}); err != nil {
		return nil, fmt.Errorf("upsert service_log: %w", err)
	}
	return nil, nil
}
