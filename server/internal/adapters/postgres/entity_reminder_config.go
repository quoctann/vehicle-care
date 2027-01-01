package postgres

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"github.com/quoctann/vehicle-care/server/internal/adapters/postgres/sqlcgen/syncdb"
	"github.com/quoctann/vehicle-care/server/internal/application/datasync"
	"github.com/quoctann/vehicle-care/server/internal/domain"
)

type reminderConfigSnapshot struct{ datasync.ReminderConfigPayload }

var reminderConfigHandler = entityHandler{
	decode: decodeAs(datasync.DecodeReminderConfig, func(p datasync.ReminderConfigPayload) entitySnapshot { return reminderConfigSnapshot{p} }),
	canonical: func(ctx context.Context, m *mutationTx) ([]byte, error) {
		return m.queries.CanonicalReminderConfigPayload(ctx, syncdb.CanonicalReminderConfigPayloadParams{AccountID: m.accountID, ID: m.mutation.EntityID})
	},
	lock: func(ctx context.Context, m *mutationTx) error {
		_, err := m.queries.LockReminderConfigForUpdate(ctx, syncdb.LockReminderConfigForUpdateParams{AccountID: m.accountID, ID: m.mutation.EntityID})
		return err
	},
	mayReject: true,
}

var reminderScopeTaken = &rejection{domain.MutationErrorValidation, "An active reminder already exists for this vehicle and part type."}

func (s reminderConfigSnapshot) checkReferences(ctx context.Context, m *mutationTx) (*rejection, error) {
	if refused, err := m.checkVehicleAndPartType(ctx, s.VehicleID, s.PartTypeID); refused != nil || err != nil {
		return refused, err
	}
	if s.DeletedAt != nil {
		return nil, nil // a tombstone does not occupy the scope
	}
	_, err := m.queries.FindActiveReminderConflict(ctx, syncdb.FindActiveReminderConflictParams{
		ID:         m.mutation.EntityID,
		AccountID:  m.accountID,
		PartTypeID: s.PartTypeID,
		VehicleID:  s.VehicleID,
	})
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("find active reminder conflict: %w", err)
	}
	return reminderScopeTaken, nil
}

func (s reminderConfigSnapshot) write(ctx context.Context, m *mutationTx, version rowVersion) (*rejection, error) {
	err := m.queries.UpsertReminderConfig(ctx, syncdb.UpsertReminderConfigParams{
		AccountID:          m.accountID,
		ID:                 m.mutation.EntityID,
		VehicleID:          s.VehicleID,
		PartTypeID:         s.PartTypeID,
		IntervalKm:         nullNumericString(s.IntervalKm),
		IntervalDays:       nullInt32(s.IntervalDays),
		BaselineOdometerKm: nullNumericString(s.BaselineOdometerKm),
		BaselineDate:       nullTime(s.BaselineDate),
		Enabled:            s.Enabled,
		DeletedAt:          nullTime(s.DeletedAt),
		ServerSeq:          version.seq,
		ServerSyncedAt:     version.syncedAt,
	})
	// A writer that bypassed the account lock can still take the scope first.
	if isUniqueViolation(err, "reminder_configs_active_scope_uidx") {
		return reminderScopeTaken, nil
	}
	if err != nil {
		return nil, fmt.Errorf("upsert reminder_config: %w", err)
	}
	return nil, nil
}
