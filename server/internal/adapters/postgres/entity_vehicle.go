package postgres

import (
	"context"
	"fmt"

	"github.com/quoctann/vehicle-care/server/internal/adapters/postgres/sqlcgen/syncdb"
	"github.com/quoctann/vehicle-care/server/internal/application/datasync"
	"github.com/quoctann/vehicle-care/server/internal/domain"
)

type vehicleSnapshot struct{ datasync.VehiclePayload }

var vehicleHandler = entityHandler{
	decode: decodeAs(datasync.DecodeVehicle, func(p datasync.VehiclePayload) entitySnapshot { return vehicleSnapshot{p} }),
	canonical: func(ctx context.Context, m *mutationTx) ([]byte, error) {
		return m.queries.CanonicalVehiclePayload(ctx, syncdb.CanonicalVehiclePayloadParams{AccountID: m.accountID, ID: m.mutation.EntityID})
	},
	lock: func(ctx context.Context, m *mutationTx) error {
		_, err := m.queries.LockVehicleForUpdate(ctx, syncdb.LockVehicleForUpdateParams{AccountID: m.accountID, ID: m.mutation.EntityID})
		return err
	},
}

func (s vehicleSnapshot) checkReferences(ctx context.Context, m *mutationTx) (*domain.Rejection, error) {
	return nil, nil // a vehicle references nothing but its account
}

func (s vehicleSnapshot) write(ctx context.Context, m *mutationTx, version rowVersion) (*domain.Rejection, error) {
	if err := m.queries.UpsertVehicle(ctx, syncdb.UpsertVehicleParams{
		AccountID:      m.accountID,
		ID:             m.mutation.EntityID,
		Name:           s.Name,
		PlateNumber:    nullString(s.PlateNumber),
		ArchivedAt:     nullTime(s.ArchivedAt),
		DeletedAt:      nullTime(s.DeletedAt),
		DueSoonRatio:   nullNumericString(s.DueSoonRatio),
		ServerSeq:      version.seq,
		ServerSyncedAt: version.syncedAt,
	}); err != nil {
		return nil, fmt.Errorf("upsert vehicle: %w", err)
	}
	return nil, nil
}
