package postgres_test

import (
	"context"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/quoctann/vehicle-care/server/internal/domain"
)

// A client that lost a response retries the same envelope. Whatever happened the
// first time, the answer must match, or its outbox would stay blocked or resend.
func TestRetryReplaysTheStoredAcknowledgment(t *testing.T) {
	t.Parallel()
	store, _ := newTestStore(t)
	ctx := context.Background()
	accountID := newAccount(t, store)
	now := time.Now()
	mutation := func(entityType domain.EntityType, payload map[string]any) domain.Mutation {
		return domain.Mutation{
			MutationID: uuid.NewString(), EntityType: entityType, Operation: domain.OperationCreate,
			EntityID: uuid.NewString(), Payload: payload,
		}
	}

	refused := mutation(domain.EntityOdometerLog, map[string]any{
		"vehicle_id": uuid.NewString(), "odometer_km": float64(1), "recorded_at": now.UTC().Format(time.RFC3339), "source": "manual",
	})
	first := store.ApplyMutation(ctx, accountID, deviceOne, refused, now)
	if first.Status != domain.StatusRejected || first.ErrorCode != domain.MutationErrorOwnership {
		t.Fatalf("first answer: %#v", first)
	}
	if again := store.ApplyMutation(ctx, accountID, deviceOne, refused, now.Add(time.Hour)); !reflect.DeepEqual(again, first) {
		t.Fatalf("replayed rejection differs: %#v want %#v", again, first)
	}

	applied := mutation(domain.EntityVehicle, map[string]any{"name": "Wave"})
	first = store.ApplyMutation(ctx, accountID, deviceOne, applied, now)
	again := store.ApplyMutation(ctx, accountID, deviceOne, applied, now.Add(time.Hour))
	if first.Status != domain.StatusApplied || again.Status != domain.StatusDuplicate || *again.ServerSeq != *first.ServerSeq ||
		!again.ServerSyncedAt.Equal(*first.ServerSyncedAt) || again.Retryable != nil || again.ErrorCode != "" || again.ErrorMessage != "" {
		t.Fatalf("replayed success: %#v first %#v", again, first)
	}

	// A constraint violation rolls everything back, so nothing is stored, yet
	// the answer is the same because the data is.
	invalid := mutation(domain.EntityVehicle, map[string]any{"name": strings.Repeat("x", 600)})
	first = store.ApplyMutation(ctx, accountID, deviceOne, invalid, now)
	if first.Status != domain.StatusRejected || first.ErrorCode != domain.MutationErrorValidation ||
		first.ErrorMessage != "Mutation violates a database constraint." || first.Retryable == nil || *first.Retryable {
		t.Fatalf("constraint violation: %#v", first)
	}
	if again := store.ApplyMutation(ctx, accountID, deviceOne, invalid, now); !reflect.DeepEqual(again, first) {
		t.Fatalf("repeated violation differs: %#v want %#v", again, first)
	}

	_ = store.Close()
	down := store.ApplyMutation(ctx, accountID, deviceOne, applied, now)
	if down.Status != domain.StatusRetryableError || down.ErrorCode != domain.MutationErrorInternal ||
		down.ErrorMessage != "Temporary storage failure. Please retry." || down.Retryable == nil || !*down.Retryable {
		t.Fatalf("unreachable database: %#v", down)
	}
}
