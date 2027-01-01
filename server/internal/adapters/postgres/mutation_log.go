package postgres

import (
	"context"
	"errors"
	"log/slog"

	"github.com/jackc/pgx/v5/pgconn"

	"github.com/quoctann/vehicle-care/server/internal/application/datasync"
	"github.com/quoctann/vehicle-care/server/internal/domain"
)

// logMutationFailure records why a mutation could not be stored. The client
// only receives a generic result inside a 200 response. Raw errors and payloads
// stay out of the record because they can carry user data.
func (s *SyncStore) logMutationFailure(ctx context.Context, mutation domain.Mutation, status domain.MutationStatus, err error) {
	fields := []slog.Attr{
		slog.String("code", "sync_mutation_failed"),
		slog.String("mutation_id", mutation.MutationID),
		slog.String("entity_type", string(mutation.EntityType)),
		slog.String("status", string(status)),
	}

	level := slog.LevelError
	var pgErr *pgconn.PgError
	switch {
	case errors.As(err, &pgErr):
		fields = append(fields,
			slog.String("sqlstate", pgErr.Code),
			slog.String("table", pgErr.TableName),
			slog.String("constraint", pgErr.ConstraintName),
		)
	case errors.Is(err, datasync.ErrInvalidPayload):
		fields = append(fields, slog.String("reason", "invalid_payload"))
	case errors.Is(err, context.Canceled):
		// The client went away; nothing is wrong with the storage.
		level = slog.LevelWarn
		fields = append(fields, slog.String("reason", "canceled"))
	case errors.Is(err, context.DeadlineExceeded):
		fields = append(fields, slog.String("reason", "timeout"))
	default:
		fields = append(fields, slog.String("reason", "unavailable"))
	}
	s.logger.LogAttrs(ctx, level, "sync mutation failed", fields...)
}
