package postgres_test

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"go.uber.org/zap"
	"go.uber.org/zap/zaptest/observer"

	"github.com/quoctann/vehicle-care/server/internal/adapters/postgres"
	"github.com/quoctann/vehicle-care/server/internal/adapters/postgres/pgtest"
	"github.com/quoctann/vehicle-care/server/internal/domain"
	"github.com/quoctann/vehicle-care/server/internal/platform/logging"
)

// The HTTP status stays 200 for a failed mutation, so this record is the only
// place its cause shows up. It must identify the failure without the payload.
func TestApplyMutationLogsStorageFailures(t *testing.T) {
	t.Parallel()
	core, logs := observer.New(zap.DebugLevel)
	store, err := postgres.New(context.Background(), pgtest.StartDSN(t), logging.FromZap(zap.New(core)))
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	t.Cleanup(func() { _ = store.Close() })
	accountID := newAccount(t, store)
	ctx := logging.WithRequestID(context.Background(), "req_test")

	const secret = "SENTINEL_PRIVATE_NAME"
	mutation := domain.Mutation{
		MutationID: uuid.NewString(), EntityType: "vehicle", Operation: "create", EntityID: uuid.NewString(),
		Payload: map[string]any{"name": secret},
	}
	if result := store.ApplyMutation(ctx, accountID, deviceOne, mutation, time.Now()); result.Status != domain.StatusApplied {
		t.Fatalf("valid mutation: %#v", result)
	}
	if logs.Len() != 0 {
		t.Fatalf("a successful mutation must not be logged: %v", logs.TakeAll())
	}

	assertRecord := func(mutation domain.Mutation, want map[string]any) {
		t.Helper()
		entries := logs.TakeAll()
		if len(entries) != 1 || entries[0].Level != zap.ErrorLevel {
			t.Fatalf("want one error record, got %v", entries)
		}
		fields := entries[0].ContextMap()
		want["request_id"] = "req_test"
		want["mutation_id"] = mutation.MutationID
		want["entity_type"] = "vehicle"
		for key, value := range want {
			if fields[key] != value {
				t.Errorf("%s=%v want %v", key, fields[key], value)
			}
		}
		if text := fmt.Sprint(entries[0].Message, fields); strings.Contains(text, secret) || strings.Contains(text, accountID) {
			t.Errorf("record leaked private data: %s", text)
		}
	}

	// The service rejects this length first; the constraint is the last line.
	mutation.MutationID, mutation.EntityID = uuid.NewString(), uuid.NewString()
	mutation.Payload = map[string]any{"name": secret + strings.Repeat("x", 600)}
	if result := store.ApplyMutation(ctx, accountID, deviceOne, mutation, time.Now()); result.Status != domain.StatusRejected {
		t.Fatalf("constraint violation: %#v", result)
	}
	assertRecord(mutation, map[string]any{"code": "sync_mutation_failed", "status": "rejected", "sqlstate": "23514", "table": "vehicles"})

	mutation.MutationID = uuid.NewString()
	mutation.Payload = map[string]any{"name": secret, "due_soon_ratio": secret}
	if result := store.ApplyMutation(ctx, accountID, deviceOne, mutation, time.Now()); result.Status != domain.StatusRejected {
		t.Fatalf("undecodable payload: %#v", result)
	}
	assertRecord(mutation, map[string]any{"code": "sync_mutation_failed", "status": "rejected", "reason": "invalid_payload"})

	mutation.MutationID = uuid.NewString()
	_ = store.Close()
	if result := store.ApplyMutation(ctx, accountID, deviceOne, mutation, time.Now()); result.Status != domain.StatusRetryableError {
		t.Fatalf("closed pool: %#v", result)
	}
	assertRecord(mutation, map[string]any{"code": "sync_mutation_failed", "status": "retryable_error", "reason": "unavailable"})
}
