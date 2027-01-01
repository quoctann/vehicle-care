package postgres

import (
	"context"
	"fmt"

	"github.com/quoctann/vehicle-care/server/internal/adapters/postgres/sqlcgen/syncdb"
	"github.com/quoctann/vehicle-care/server/internal/application/datasync"
	"github.com/quoctann/vehicle-care/server/internal/domain"
)

type fuelLogSnapshot struct{ datasync.FuelLogPayload }

var fuelLogHandler = entityHandler{
	decode: decodeAs(datasync.DecodeFuelLog, func(p datasync.FuelLogPayload) entitySnapshot { return fuelLogSnapshot{p} }),
	canonical: func(ctx context.Context, m *mutationTx) ([]byte, error) {
		return m.queries.CanonicalFuelLogPayload(ctx, syncdb.CanonicalFuelLogPayloadParams{AccountID: m.accountID, ID: m.mutation.EntityID})
	},
	lock: func(ctx context.Context, m *mutationTx) error {
		_, err := m.queries.LockFuelLogForUpdate(ctx, syncdb.LockFuelLogForUpdateParams{AccountID: m.accountID, ID: m.mutation.EntityID})
		return err
	},
}

func (s fuelLogSnapshot) checkReferences(ctx context.Context, m *mutationTx) (*rejection, error) {
	if refused, err := m.checkVehicle(ctx, s.VehicleID); refused != nil || err != nil {
		return refused, err
	}
	if s.OdometerLogID == nil {
		return nil, nil
	}
	exists, err := m.queries.OdometerLogByVehicleID(ctx, syncdb.OdometerLogByVehicleIDParams{
		AccountID: m.accountID,
		ID:        *s.OdometerLogID,
		VehicleID: s.VehicleID,
	})
	if err != nil {
		return nil, fmt.Errorf("check fuel odometer vehicle: %w", err)
	}
	if !exists {
		return &rejection{domain.MutationErrorValidation, "Odometer reading does not belong to this vehicle."}, nil
	}
	return nil, nil
}

func (s fuelLogSnapshot) write(ctx context.Context, m *mutationTx, version rowVersion) (*rejection, error) {
	if err := m.queries.UpsertFuelLog(ctx, syncdb.UpsertFuelLogParams{
		AccountID:      m.accountID,
		ID:             m.mutation.EntityID,
		VehicleID:      s.VehicleID,
		RecordedAt:     s.RecordedAt,
		Liters:         nullNumericString(s.Liters),
		Cost:           nullNumericString(s.Cost),
		Note:           nullString(s.Note),
		OdometerLogID:  s.OdometerLogID,
		IsFullTank:     s.IsFullTank,
		DeletedAt:      nullTime(s.DeletedAt),
		ServerSeq:      version.seq,
		ServerSyncedAt: version.syncedAt,
	}); err != nil {
		return nil, fmt.Errorf("upsert fuel_log: %w", err)
	}
	return nil, nil
}
