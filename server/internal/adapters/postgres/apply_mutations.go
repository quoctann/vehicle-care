package postgres

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jmoiron/sqlx"

	"github.com/quoctann/vehicle-care/server/internal/adapters/postgres/sqlcgen/syncdb"
	"github.com/quoctann/vehicle-care/server/internal/application/datasync"
	"github.com/quoctann/vehicle-care/server/internal/domain"
	conv "github.com/quoctann/vehicle-care/server/pkg/conversion"
)

func (s *SyncStore) ApplyMutation(ctx context.Context, accountID string, deviceID string, mutation domain.Mutation, now time.Time) *domain.MutationResult {
	result, err := s.applyOneMutation(ctx, accountID, deviceID, mutation, now)
	if err != nil {
		if isTerminalMutationErr(err) {
			s.logMutationFailure(ctx, mutation, domain.StatusRejected, err)
			return &domain.MutationResult{
				MutationID:   mutation.MutationID,
				Status:       domain.StatusRejected,
				ErrorCode:    domain.MutationErrorValidation,
				ErrorMessage: "Mutation violates a database constraint.",
				Retryable:    conv.ToPointer(false),
			}
		}

		s.logMutationFailure(ctx, mutation, domain.StatusRetryableError, err)
		return retryableResult(mutation.MutationID, "Temporary storage failure. Please retry.")
	}

	return result
}

func isTerminalMutationErr(err error) bool {
	// Normally rejected by the service; retrying the same envelope cannot help.
	if errors.Is(err, datasync.ErrInvalidPayload) {
		return true
	}

	var pgErr *pgconn.PgError
	if !errors.As(err, &pgErr) {
		return false
	}

	// An idempotency-key collision is never evidence of an invalid payload.
	// The account lock prevents this race for normal callers; retry if another
	// writer bypassed that protocol so the next lookup returns its saved ACK.
	if pgErr.Code == "23505" && pgErr.ConstraintName == "processed_mutations_pkey" {
		return false
	}
	return len(pgErr.Code) >= 2 && pgErr.Code[:2] == "23"
}

// mutationTx carries one mutation through its transaction.
type mutationTx struct {
	tx        *sqlx.Tx
	queries   *syncdb.Queries
	accountID string
	deviceID  string
	mutation  domain.Mutation
	handler   entityHandler
}

func (s *SyncStore) applyOneMutation(ctx context.Context, accountID string, deviceID string, mutation domain.Mutation, now time.Time) (*domain.MutationResult, error) {
	handler, supported := entityHandlers[mutation.EntityType]
	if !supported {
		return rejectedResult(mutation.MutationID, domain.MutationErrorValidation, "Unsupported entity type."), nil
	}

	tx, err := s.db.BeginTxx(ctx, &sql.TxOptions{Isolation: sql.LevelReadCommitted})
	if err != nil {
		return nil, fmt.Errorf("begin: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	m := &mutationTx{tx: tx, queries: syncdb.New(tx), accountID: accountID, deviceID: deviceID, mutation: mutation, handler: handler}

	// Step 1: lock the sequence for apply mutations between devices
	if _, err := m.queries.LockAccountSequenceForUpdate(ctx, accountID); err != nil {
		return nil, fmt.Errorf("lock account sequence: %w", err)
	}

	// Step 2: find ACK processed for this device request, prevent duplicate
	// writes by returning the prior result
	processed, err := m.findProcessedResult(ctx)
	if err != nil {
		return nil, err
	}
	if processed != nil {
		return processed, tx.Commit()
	}

	// Step 3: decode the complete snapshot, then check ownership and
	// current-state rules, reject if violated
	appendOnly := handler.findApplied != nil
	if !appendOnly {
		if m.mutation.Payload, err = m.completePayload(ctx); err != nil {
			return nil, err
		}
	}
	snapshot, err := handler.decode(m.mutation.Payload)
	if err != nil {
		return nil, err
	}
	refused, err := snapshot.checkReferences(ctx, m)
	if err != nil {
		return nil, err
	}
	if refused != nil {
		return m.commitRejection(ctx, refused)
	}

	// Step 4: apply the mutation, record the ACK, and commit. PostgreSQL
	// timestamptz stores microseconds; return that same precision in the first
	// ACK so a duplicate read from processed_mutations is identical.
	syncedAt := now.UTC().Truncate(time.Microsecond)
	if appendOnly {
		return m.applyAppendOnly(ctx, snapshot, syncedAt)
	}
	return m.applyMutable(ctx, snapshot, syncedAt)
}

func (m *mutationTx) findProcessedResult(ctx context.Context) (*domain.MutationResult, error) {
	processed, err := m.queries.FindProcessedMutationForUpdate(ctx,
		syncdb.FindProcessedMutationForUpdateParams{
			AccountID:  m.accountID,
			DeviceID:   m.deviceID,
			MutationID: m.mutation.MutationID,
		},
	)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, nil
		}
		return nil, fmt.Errorf("find processed mutation: %w", err)
	}

	result := &domain.MutationResult{MutationID: m.mutation.MutationID, Status: domain.MutationStatus(processed.Status)}
	if result.Status == domain.StatusApplied {
		result.Status = domain.StatusDuplicate
	}
	if processed.ServerSeq.Valid {
		seq := processed.ServerSeq.Int64
		result.ServerSeq = &seq
	}
	if processed.ServerSyncedAt.Valid {
		receivedAt := processed.ServerSyncedAt.Time
		result.ServerSyncedAt = &receivedAt
	}
	if processed.ErrorCode.Valid {
		result.ErrorCode = domain.MutationErrorCode(processed.ErrorCode.String)
	}
	if processed.ErrorMessage.Valid {
		result.ErrorMessage = processed.ErrorMessage.String
	}
	if processed.Retryable.Valid {
		retryable := processed.Retryable.Bool
		result.Retryable = &retryable
	}

	return result, nil
}

// commitRejection stores the refusal as this mutation's ACK, so a retry gets the
// same answer.
func (m *mutationTx) commitRejection(ctx context.Context, refused *rejection) (*domain.MutationResult, error) {
	result := rejectedResult(m.mutation.MutationID, refused.code, refused.message)
	if err := m.recordResult(ctx, result); err != nil {
		return nil, fmt.Errorf("record rejected mutation: %w", err)
	}
	return result, m.tx.Commit()
}

// applyMutable keeps the sequence, row write, feed and ACK in one transaction.
func (m *mutationTx) applyMutable(ctx context.Context, snapshot entitySnapshot, syncedAt time.Time) (*domain.MutationResult, error) {
	if err := m.handler.lock(ctx, m); err != nil && !errors.Is(err, sql.ErrNoRows) {
		return nil, fmt.Errorf("lock current %s: %w", m.mutation.EntityType, err)
	}
	// Writes that can reject after allocating a sequence must restore it before
	// recording the rejection. The entire write is still in one transaction.
	if m.handler.mayReject {
		if err := m.exec(ctx, "SAVEPOINT mutation_write"); err != nil {
			return nil, err
		}
	}

	seq, err := m.queries.NextAccountSequence(ctx, m.accountID)
	if err != nil {
		return nil, fmt.Errorf("allocate server_seq: %w", err)
	}
	version := rowVersion{seq: seq, syncedAt: syncedAt}
	refused, err := snapshot.write(ctx, m, version)
	if err != nil {
		return nil, err
	}
	if refused != nil {
		if err := m.exec(ctx, "ROLLBACK TO SAVEPOINT mutation_write"); err != nil {
			return nil, err
		}
		return m.commitRejection(ctx, refused)
	}
	if m.handler.mayReject {
		if err := m.exec(ctx, "RELEASE SAVEPOINT mutation_write"); err != nil {
			return nil, err
		}
	}

	return m.commitApplied(ctx, version)
}

// applyAppendOnly treats an ID that already exists as a duplicate and returns
// its original version.
func (m *mutationTx) applyAppendOnly(ctx context.Context, snapshot entitySnapshot, syncedAt time.Time) (*domain.MutationResult, error) {
	existing, err := m.handler.findApplied(ctx, m)
	if err == nil {
		result := m.acknowledge(domain.StatusDuplicate, existing)
		if err := m.recordResult(ctx, result); err != nil {
			return nil, fmt.Errorf("record duplicate %s: %w", m.mutation.EntityType, err)
		}
		return result, m.tx.Commit()
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return nil, fmt.Errorf("find current %s: %w", m.mutation.EntityType, err)
	}

	seq, err := m.queries.NextAccountSequence(ctx, m.accountID)
	if err != nil {
		return nil, fmt.Errorf("allocate server_seq: %w", err)
	}
	version := rowVersion{seq: seq, syncedAt: syncedAt}
	refused, err := snapshot.write(ctx, m, version)
	if err != nil {
		return nil, err
	}
	if refused != nil {
		// Rolling back everything keeps the sequence gapless.
		return nil, fmt.Errorf("append-only %s cannot reject a write", m.mutation.EntityType)
	}
	return m.commitApplied(ctx, version)
}

// commitApplied appends the change_feed row from the persisted snapshot, records
// the processed_mutation acknowledgment, and commits.
func (m *mutationTx) commitApplied(ctx context.Context, version rowVersion) (*domain.MutationResult, error) {
	canonical, err := m.canonicalPayload(ctx)
	if err != nil {
		return nil, err
	}
	changePayload, err := conv.Marshal(canonical)
	if err != nil {
		return nil, err
	}

	if err := m.queries.InsertChange(ctx, syncdb.InsertChangeParams{
		AccountID:      m.accountID,
		ServerSeq:      version.seq,
		EntityType:     string(m.mutation.EntityType),
		EntityID:       m.mutation.EntityID,
		Operation:      string(m.mutation.Operation),
		Payload:        changePayload,
		ServerSyncedAt: version.syncedAt,
	}); err != nil {
		return nil, fmt.Errorf("insert change_feed row: %w", err)
	}

	result := m.acknowledge(domain.StatusApplied, version)
	if err := m.recordResult(ctx, result); err != nil {
		return nil, fmt.Errorf("record processed mutation: %w", err)
	}
	if err := m.tx.Commit(); err != nil {
		return nil, fmt.Errorf("commit: %w", err)
	}
	return result, nil
}

func (m *mutationTx) exec(ctx context.Context, statement string) error {
	if _, err := m.tx.ExecContext(ctx, statement); err != nil {
		return fmt.Errorf("%s: %w", strings.ToLower(statement), err)
	}
	return nil
}

func (m *mutationTx) acknowledge(status domain.MutationStatus, version rowVersion) *domain.MutationResult {
	return &domain.MutationResult{
		MutationID:     m.mutation.MutationID,
		Status:         status,
		ServerSeq:      &version.seq,
		ServerSyncedAt: &version.syncedAt,
	}
}

func rejectedResult(mutationID string, code domain.MutationErrorCode, message string) *domain.MutationResult {
	return &domain.MutationResult{
		MutationID:   mutationID,
		Status:       domain.StatusRejected,
		ErrorCode:    code,
		ErrorMessage: message,
		Retryable:    conv.ToPointer(false),
	}
}

func retryableResult(mutationID, message string) *domain.MutationResult {
	return &domain.MutationResult{
		MutationID:   mutationID,
		Status:       domain.StatusRetryableError,
		ErrorCode:    domain.MutationErrorInternal,
		ErrorMessage: message,
		Retryable:    conv.ToPointer(true),
	}
}

// recordResult stores the ACK that retries of this mutation will receive.
func (m *mutationTx) recordResult(ctx context.Context, result *domain.MutationResult) error {
	params := syncdb.InsertProcessedMutationParams{
		AccountID:  m.accountID,
		DeviceID:   m.deviceID,
		MutationID: m.mutation.MutationID,
		EntityType: string(m.mutation.EntityType),
		EntityID:   m.mutation.EntityID,
		Status:     string(result.Status),
	}

	if result.ServerSeq != nil {
		params.ServerSeq = sql.NullInt64{Int64: *result.ServerSeq, Valid: true}
	}
	if result.ServerSyncedAt != nil {
		params.ServerSyncedAt = sql.NullTime{Time: *result.ServerSyncedAt, Valid: true}
	}
	if result.ErrorCode != "" {
		params.ErrorCode = sql.NullString{String: string(result.ErrorCode), Valid: true}
	}
	if result.ErrorMessage != "" {
		params.ErrorMessage = sql.NullString{String: result.ErrorMessage, Valid: true}
	}
	if result.Retryable != nil {
		params.Retryable = sql.NullBool{Bool: *result.Retryable, Valid: true}
	}

	return m.queries.InsertProcessedMutation(ctx, params)
}
