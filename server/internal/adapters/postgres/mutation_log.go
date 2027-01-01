package postgres

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5/pgconn"
	"go.uber.org/zap"

	"github.com/quoctann/vehicle-care/server/internal/application/datasync"
	"github.com/quoctann/vehicle-care/server/internal/domain"
)

// logMutationFailure records why a mutation could not be stored. The client
// only receives a generic result inside a 200 response. Raw errors and payloads
// stay out of the record because they can carry user data.
func (s *SyncStore) logMutationFailure(ctx context.Context, mutation domain.Mutation, status domain.MutationStatus, err error) {
	fields := []zap.Field{
		zap.String("code", "sync_mutation_failed"),
		zap.String("mutation_id", mutation.MutationID),
		zap.String("entity_type", string(mutation.EntityType)),
		zap.String("status", string(status)),
	}

	write := s.logger.TraceError
	var pgErr *pgconn.PgError
	switch {
	case errors.As(err, &pgErr):
		fields = append(fields,
			zap.String("sqlstate", pgErr.Code),
			zap.String("table", pgErr.TableName),
			zap.String("constraint", pgErr.ConstraintName),
		)
	case errors.Is(err, datasync.ErrInvalidPayload):
		fields = append(fields, zap.String("reason", "invalid_payload"))
	case errors.Is(err, context.Canceled):
		// The client went away; nothing is wrong with the storage.
		write = s.logger.TraceWarn
		fields = append(fields, zap.String("reason", "canceled"))
	case errors.Is(err, context.DeadlineExceeded):
		fields = append(fields, zap.String("reason", "timeout"))
	default:
		fields = append(fields, zap.String("reason", "unavailable"))
	}
	write(ctx, "sync mutation failed", fields...)
}
