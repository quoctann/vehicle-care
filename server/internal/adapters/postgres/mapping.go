package postgres

import (
	"context"
	"database/sql"
	"fmt"
	"strconv"
	"time"

	"github.com/quoctann/vehicle-care/server/internal/adapters/postgres/sqlcgen"
	"github.com/quoctann/vehicle-care/server/internal/application/datasync"
	"github.com/quoctann/vehicle-care/server/internal/domain"
	conv "github.com/quoctann/vehicle-care/server/pkg/conversion"
)

func nullString(value *string) sql.NullString {
	if value == nil {
		return sql.NullString{}
	}
	return sql.NullString{String: *value, Valid: true}
}

func nullInt32(value *int32) sql.NullInt32 {
	if value == nil {
		return sql.NullInt32{}
	}
	return sql.NullInt32{Int32: *value, Valid: true}
}

func nullTime(value *time.Time) sql.NullTime {
	if value == nil {
		return sql.NullTime{}
	}
	return sql.NullTime{Time: *value, Valid: true}
}

// numericString formats a float64 the way a numeric(p,s) column parameter must
// be sent as text over the wire; PostgreSQL applies the column's own scale when
// storing it.
func numericString(value float64) string {
	return strconv.FormatFloat(value, 'f', -1, 64)
}

func nullNumericString(value *float64) sql.NullString {
	if value == nil {
		return sql.NullString{}
	}
	return sql.NullString{String: numericString(*value), Valid: true}
}

func upsertVehicleParams(accountID, entityID string, payload datasync.VehiclePayload, seq int64, receivedAt time.Time) sqlcgen.UpsertVehicleParams {
	return sqlcgen.UpsertVehicleParams{
		AccountID:      accountID,
		ID:             entityID,
		Name:           payload.Name,
		PlateNumber:    nullString(payload.PlateNumber),
		ArchivedAt:     nullTime(payload.ArchivedAt),
		DeletedAt:      nullTime(payload.DeletedAt),
		DueSoonRatio:   nullNumericString(payload.DueSoonRatio),
		ServerSeq:      seq,
		ServerSyncedAt: receivedAt,
	}
}

// upsertPartTypeParams: custom creates require code == entityID; seeded updates
// retain their template code. The changefeed uses the canonical persisted snapshot.
func upsertPartTypeParams(accountID, entityID string, payload datasync.PartTypePayload, seq int64, receivedAt time.Time) sqlcgen.UpsertPartTypeParams {
	return sqlcgen.UpsertPartTypeParams{
		ID:             entityID,
		AccountID:      accountID,
		Code:           payload.Code,
		Name:           payload.Name,
		DisplayOrder:   payload.DisplayOrder,
		Active:         payload.Active,
		ServerSeq:      seq,
		ServerSyncedAt: receivedAt,
	}
}

func upsertReminderConfigParams(accountID, entityID string, payload datasync.ReminderConfigPayload, seq int64, receivedAt time.Time) sqlcgen.UpsertReminderConfigParams {
	return sqlcgen.UpsertReminderConfigParams{
		AccountID:          accountID,
		ID:                 entityID,
		VehicleID:          payload.VehicleID,
		PartTypeID:         payload.PartTypeID,
		IntervalKm:         nullNumericString(payload.IntervalKm),
		IntervalDays:       nullInt32(payload.IntervalDays),
		BaselineOdometerKm: nullNumericString(payload.BaselineOdometerKm),
		BaselineDate:       nullTime(payload.BaselineDate),
		Enabled:            payload.Enabled,
		DeletedAt:          nullTime(payload.DeletedAt),
		ServerSeq:          seq,
		ServerSyncedAt:     receivedAt,
	}
}

func insertOdometerLogParams(accountID, entityID string, payload datasync.OdometerLogPayload, seq int64, receivedAt time.Time) sqlcgen.InsertOdometerLogParams {
	return sqlcgen.InsertOdometerLogParams{
		AccountID:      accountID,
		ID:             entityID,
		VehicleID:      payload.VehicleID,
		OdometerKm:     numericString(payload.OdometerKm),
		RecordedAt:     payload.RecordedAt,
		Source:         payload.Source,
		Note:           nullString(payload.Note),
		ServerSeq:      seq,
		ServerSyncedAt: receivedAt,
	}
}

func upsertFuelLogParams(accountID, entityID string, payload datasync.FuelLogPayload, seq int64, receivedAt time.Time) sqlcgen.UpsertFuelLogParams {
	return sqlcgen.UpsertFuelLogParams{
		AccountID:      accountID,
		ID:             entityID,
		VehicleID:      payload.VehicleID,
		RecordedAt:     payload.RecordedAt,
		Liters:         nullNumericString(payload.Liters),
		Cost:           nullNumericString(payload.Cost),
		Note:           nullString(payload.Note),
		OdometerLogID:  payload.OdometerLogID,
		IsFullTank:     payload.IsFullTank,
		DeletedAt:      nullTime(payload.DeletedAt),
		ServerSeq:      seq,
		ServerSyncedAt: receivedAt,
	}
}

func upsertServiceLogParams(accountID, entityID string, payload datasync.ServiceLogPayload, seq int64, receivedAt time.Time) sqlcgen.UpsertServiceLogParams {
	return sqlcgen.UpsertServiceLogParams{
		AccountID:          accountID,
		ID:                 entityID,
		VehicleID:          payload.VehicleID,
		PartTypeID:         payload.PartTypeID,
		ServicedAt:         payload.ServicedAt,
		OdometerKmSnapshot: nullNumericString(payload.OdometerKmSnapshot),
		Cost:               nullNumericString(payload.Cost),
		Note:               nullString(payload.Note),
		DeletedAt:          nullTime(payload.DeletedAt),
		ServerSeq:          seq,
		ServerSyncedAt:     receivedAt,
	}
}

func canonicalPayload(ctx context.Context, queries *sqlcgen.Queries, accountID string, entityType domain.EntityType, entityID string) (map[string]any, error) {
	var (
		data []byte
		err  error
	)

	switch entityType {
	case domain.EntityVehicle:
		data, err = queries.CanonicalVehiclePayload(ctx, sqlcgen.CanonicalVehiclePayloadParams{AccountID: accountID, ID: entityID})

	case domain.EntityReminderConfig:
		data, err = queries.CanonicalReminderConfigPayload(ctx, sqlcgen.CanonicalReminderConfigPayloadParams{AccountID: accountID, ID: entityID})

	case domain.EntityOdometerLog:
		data, err = queries.CanonicalOdometerLogPayload(ctx, sqlcgen.CanonicalOdometerLogPayloadParams{AccountID: accountID, ID: entityID})

	case domain.EntityFuelLog:
		data, err = queries.CanonicalFuelLogPayload(ctx, sqlcgen.CanonicalFuelLogPayloadParams{AccountID: accountID, ID: entityID})

	case domain.EntityServiceLog:
		data, err = queries.CanonicalServiceLogPayload(ctx, sqlcgen.CanonicalServiceLogPayloadParams{AccountID: accountID, ID: entityID})

	case domain.EntityPartType:
		data, err = queries.CanonicalPartTypePayload(ctx, sqlcgen.CanonicalPartTypePayloadParams{AccountID: accountID, ID: entityID})

	default:
		return nil, fmt.Errorf("postgres: canonical payload for unsupported entity type %q", entityType)
	}

	if err != nil {
		return nil, fmt.Errorf("postgres: read canonical %s payload: %w", entityType, err)
	}

	payload, err := conv.Unmarshal(data)
	if err != nil {
		return nil, fmt.Errorf("postgres: decode payload: %w", err)
	}
	return payload, nil
}
