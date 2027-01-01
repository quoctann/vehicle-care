package postgres

import (
	"context"
	"fmt"

	"github.com/quoctann/vehicle-care/server/internal/adapters/postgres/sqlcgen/syncdb"
	"github.com/quoctann/vehicle-care/server/internal/application/datasync"
	"github.com/quoctann/vehicle-care/server/internal/domain"
)

type partTypeSnapshot struct{ datasync.PartTypePayload }

var partTypeHandler = entityHandler{
	decode: decodeAs(datasync.DecodePartType, func(p datasync.PartTypePayload) entitySnapshot { return partTypeSnapshot{p} }),
	canonical: func(ctx context.Context, m *mutationTx) ([]byte, error) {
		return m.queries.CanonicalPartTypePayload(ctx, syncdb.CanonicalPartTypePayloadParams{AccountID: m.accountID, ID: m.mutation.EntityID})
	},
	lock: func(ctx context.Context, m *mutationTx) error {
		_, err := m.queries.LockPartTypeForUpdate(ctx, syncdb.LockPartTypeForUpdateParams{AccountID: m.accountID, ID: m.mutation.EntityID})
		return err
	},
	mayReject: true,
}

func (s partTypeSnapshot) checkReferences(ctx context.Context, m *mutationTx) (*domain.Rejection, error) {
	if m.mutation.Operation != domain.OperationUpdate {
		return nil, nil
	}
	return m.checkPartType(ctx, m.mutation.EntityID)
}

func (s partTypeSnapshot) write(ctx context.Context, m *mutationTx, version rowVersion) (*domain.Rejection, error) {
	// Custom creates require code == entityID; seeded updates keep their template
	// code. IDs are unique across accounts, so another account's row is not updated.
	rows, err := m.queries.UpsertPartType(ctx, syncdb.UpsertPartTypeParams{
		ID:             m.mutation.EntityID,
		AccountID:      m.accountID,
		Code:           s.Code,
		Name:           s.Name,
		DisplayOrder:   s.DisplayOrder,
		Active:         s.Active,
		ServerSeq:      version.seq,
		ServerSyncedAt: version.syncedAt,
	})
	if err != nil {
		return nil, fmt.Errorf("upsert part_type: %w", err)
	}
	if rows != 1 {
		return &domain.RejectForeignPartType, nil
	}
	return nil, nil
}
