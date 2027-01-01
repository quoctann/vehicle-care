package postgres

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"maps"
	"time"

	"github.com/quoctann/vehicle-care/server/internal/adapters/postgres/sqlcgen/syncdb"
	"github.com/quoctann/vehicle-care/server/internal/domain"
	conv "github.com/quoctann/vehicle-care/server/pkg/conversion"
)

// entityHandler holds the SQL of one synced entity. Supporting a new entity
// means adding its file and one line in entityHandlers. The transaction, dedupe,
// sequence, feed and ACK are shared and stay in apply_mutations.go.
type entityHandler struct {
	// decode turns a validated payload into the entity's typed snapshot.
	decode func(payload map[string]any) (entitySnapshot, error)
	// canonical reads the stored row as the payload other devices receive.
	canonical func(ctx context.Context, m *mutationTx) ([]byte, error)

	// lock takes the row lock of a mutable entity; sql.ErrNoRows means it does
	// not exist yet. The account sequence lock already serializes cooperating
	// writers; this makes the current snapshot explicit in the transaction.
	lock func(ctx context.Context, m *mutationTx) error
	// mayReject marks snapshots whose write can reject after a sequence was
	// allocated, which needs a savepoint to give the sequence back.
	mayReject bool

	// findApplied is set instead of lock for append-only entities. It returns
	// the version already stored under this ID, or sql.ErrNoRows.
	findApplied func(ctx context.Context, m *mutationTx) (rowVersion, error)
}

// entitySnapshot is one decoded payload together with its entity's SQL.
type entitySnapshot interface {
	// checkReferences applies the rules that depend on other rows. It runs after
	// deduplication, inside the write transaction: moving these reads to the
	// application layer would expose the decision to concurrent changes.
	checkReferences(ctx context.Context, m *mutationTx) (*rejection, error)
	// write stores the snapshot; the caller owns the transaction, feed and ACK.
	write(ctx context.Context, m *mutationTx, version rowVersion) (*rejection, error)
}

// rowVersion is the server metadata stored with every synced row.
type rowVersion struct {
	seq      int64
	syncedAt time.Time
}

// rejection is a business refusal, as opposed to a storage error.
type rejection struct {
	code    domain.MutationErrorCode
	message string
}

var entityHandlers = map[domain.EntityType]entityHandler{
	domain.EntityVehicle:        vehicleHandler,
	domain.EntityReminderConfig: reminderConfigHandler,
	domain.EntityOdometerLog:    odometerLogHandler,
	domain.EntityFuelLog:        fuelLogHandler,
	domain.EntityServiceLog:     serviceLogHandler,
	domain.EntityPartType:       partTypeHandler,
}

// decodeAs adapts a payload decoder to the snapshot type that adds the SQL.
func decodeAs[P any](decode func(map[string]any) (P, error), snapshot func(P) entitySnapshot) func(map[string]any) (entitySnapshot, error) {
	return func(payload map[string]any) (entitySnapshot, error) {
		decoded, err := decode(payload)
		if err != nil {
			return nil, err
		}
		return snapshot(decoded), nil
	}
}

func (m *mutationTx) canonicalPayload(ctx context.Context) (map[string]any, error) {
	data, err := m.handler.canonical(ctx, m)
	if err != nil {
		return nil, fmt.Errorf("read canonical %s payload: %w", m.mutation.EntityType, err)
	}
	payload, err := conv.Unmarshal(data)
	if err != nil {
		return nil, fmt.Errorf("decode canonical %s payload: %w", m.mutation.EntityType, err)
	}
	return payload, nil
}

// completePayload fills a snapshot from the stored row. A client older than a
// field omits its key, which must not erase the value; an explicit null still
// clears it. The account sequence lock keeps the row current until the write.
// The incoming payload is not modified.
func (m *mutationTx) completePayload(ctx context.Context) (map[string]any, error) {
	stored, err := m.canonicalPayload(ctx)
	if errors.Is(err, sql.ErrNoRows) {
		return m.mutation.Payload, nil
	}
	if err != nil {
		return nil, err
	}
	maps.Copy(stored, m.mutation.Payload)
	return stored, nil
}

func (m *mutationTx) checkVehicle(ctx context.Context, vehicleID string) (*rejection, error) {
	exists, err := m.queries.VehicleExists(ctx, syncdb.VehicleExistsParams{AccountID: m.accountID, ID: vehicleID})
	if err != nil {
		return nil, fmt.Errorf("check vehicle ownership: %w", err)
	}
	if !exists {
		return &rejection{domain.MutationErrorOwnership, "Vehicle does not belong to this account."}, nil
	}
	return nil, nil
}

// checkPartType accepts inactive part types: they remain valid references for
// records created offline.
func (m *mutationTx) checkPartType(ctx context.Context, partTypeID string) (*rejection, error) {
	exists, err := m.queries.PartTypeExists(ctx, syncdb.PartTypeExistsParams{AccountID: m.accountID, ID: partTypeID})
	if err != nil {
		return nil, fmt.Errorf("check part type ownership: %w", err)
	}
	if !exists {
		return &rejection{domain.MutationErrorOwnership, "Part type does not belong to this account."}, nil
	}
	return nil, nil
}

// checkVehicleAndPartType reports a foreign vehicle before a foreign part type.
func (m *mutationTx) checkVehicleAndPartType(ctx context.Context, vehicleID, partTypeID string) (*rejection, error) {
	if refused, err := m.checkVehicle(ctx, vehicleID); refused != nil || err != nil {
		return refused, err
	}
	return m.checkPartType(ctx, partTypeID)
}
