package postgres

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"maps"
	"time"

	"github.com/quoctann/vehicle-care/server/internal/adapters/postgres/sqlcgen"
	"github.com/quoctann/vehicle-care/server/internal/application/datasync"
	"github.com/quoctann/vehicle-care/server/internal/domain"
)

// The account sequence lock already serializes cooperating writers. These
// per-row locks also make the current snapshot explicit inside the transaction.
func lockCurrentSnapshot(ctx context.Context, queries *sqlcgen.Queries, accountID string, mutation domain.Mutation) error {
	var err error
	switch mutation.EntityType {
	case domain.EntityVehicle:
		_, err = queries.LockVehicleForUpdate(ctx, sqlcgen.LockVehicleForUpdateParams{AccountID: accountID, ID: mutation.EntityID})
	case domain.EntityReminderConfig:
		_, err = queries.LockReminderConfigForUpdate(ctx, sqlcgen.LockReminderConfigForUpdateParams{AccountID: accountID, ID: mutation.EntityID})
	case domain.EntityFuelLog:
		_, err = queries.LockFuelLogForUpdate(ctx, sqlcgen.LockFuelLogForUpdateParams{AccountID: accountID, ID: mutation.EntityID})
	case domain.EntityServiceLog:
		_, err = queries.LockServiceLogForUpdate(ctx, sqlcgen.LockServiceLogForUpdateParams{AccountID: accountID, ID: mutation.EntityID})
	case domain.EntityPartType:
		_, err = queries.LockPartTypeForUpdate(ctx, sqlcgen.LockPartTypeForUpdateParams{AccountID: accountID, ID: mutation.EntityID})
	default:
		return fmt.Errorf("unsupported mutable entity type %q", mutation.EntityType)
	}
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return fmt.Errorf("lock current %s: %w", mutation.EntityType, err)
	}
	return nil
}

// fillMissingKeys completes a snapshot from the stored row. A client older than
// a field omits its key, which must not erase the value; an explicit null still
// clears it. The account sequence lock keeps the row current until the write.
// The incoming payload is not modified.
func fillMissingKeys(ctx context.Context, queries *sqlcgen.Queries, accountID string, mutation domain.Mutation) (map[string]any, error) {
	merged, err := canonicalPayload(ctx, queries, accountID, mutation.EntityType, mutation.EntityID)
	if errors.Is(err, sql.ErrNoRows) {
		return mutation.Payload, nil
	}
	if err != nil {
		return nil, err
	}
	maps.Copy(merged, mutation.Payload)
	return merged, nil
}

// writeMutableSnapshot only writes the entity; its caller owns the transaction,
// change feed and processed-mutation ACK.
func writeMutableSnapshot(ctx context.Context, queries *sqlcgen.Queries, accountID string, mutation domain.Mutation, seq int64, receivedAt time.Time) (*domain.MutationResult, error) {
	var err error
	switch mutation.EntityType {
	case domain.EntityReminderConfig:
		return nil, writeReminderSnapshot(ctx, queries, accountID, mutation, seq, receivedAt)

	case domain.EntityPartType:
		return writePartTypeSnapshot(ctx, queries, accountID, mutation, seq, receivedAt)

	case domain.EntityVehicle:
		payload, decodeErr := datasync.DecodeVehicle(mutation.Payload)
		if decodeErr != nil {
			return nil, decodeErr
		}
		err = queries.UpsertVehicle(ctx, upsertVehicleParams(accountID, mutation.EntityID, payload, seq, receivedAt))

	case domain.EntityFuelLog:
		payload, decodeErr := datasync.DecodeFuelLog(mutation.Payload)
		if decodeErr != nil {
			return nil, decodeErr
		}
		err = queries.UpsertFuelLog(ctx, upsertFuelLogParams(accountID, mutation.EntityID, payload, seq, receivedAt))

	case domain.EntityServiceLog:
		payload, decodeErr := datasync.DecodeServiceLog(mutation.Payload)
		if decodeErr != nil {
			return nil, decodeErr
		}
		err = queries.UpsertServiceLog(ctx, upsertServiceLogParams(accountID, mutation.EntityID, payload, seq, receivedAt))

	default:
		return nil, fmt.Errorf("unsupported mutable entity type %q", mutation.EntityType)
	}

	if err != nil {
		return nil, fmt.Errorf("upsert %s: %w", mutation.EntityType, err)
	}

	return nil, nil
}

func writeReminderSnapshot(ctx context.Context, queries *sqlcgen.Queries, accountID string, mutation domain.Mutation, seq int64, receivedAt time.Time) error {
	payload, err := datasync.DecodeReminderConfig(mutation.Payload)
	if err != nil {
		return err
	}
	if err := queries.UpsertReminderConfig(ctx, upsertReminderConfigParams(accountID, mutation.EntityID, payload, seq, receivedAt)); err != nil {
		return fmt.Errorf("upsert reminder_config: %w", err)
	}
	return nil
}

func writePartTypeSnapshot(ctx context.Context, queries *sqlcgen.Queries, accountID string, mutation domain.Mutation, seq int64, receivedAt time.Time) (*domain.MutationResult, error) {
	payload, err := datasync.DecodePartType(mutation.Payload)
	if err != nil {
		return nil, err
	}
	rowsAffected, err := queries.UpsertPartType(ctx, upsertPartTypeParams(accountID, mutation.EntityID, payload, seq, receivedAt))
	if err != nil {
		return nil, fmt.Errorf("upsert part_type: %w", err)
	}
	if rowsAffected != 1 {
		return rejectedResult(mutation.MutationID, domain.MutationErrorOwnership, "Part type does not belong to this account."), nil
	}
	return nil, nil
}
