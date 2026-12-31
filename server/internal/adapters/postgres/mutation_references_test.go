package postgres_test

import (
	"context"
	"maps"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/quoctann/vehicle-care/server/internal/domain"
)

// Locks which references each entity checks and what clients are told. Every
// rejection must leave the feed and the sequence untouched.
func TestMutationReferenceChecks(t *testing.T) {
	t.Parallel()
	store, _ := newTestStore(t)
	ctx := context.Background()
	account, other := newAccount(t, store), newAccount(t, store)
	vehicle, otherVehicle := createVehicle(t, store, account, deviceOne), createVehicle(t, store, other, deviceOne)
	partType, otherPartType := seedPartTypes(t, store, account)["engine_oil"], seedPartTypes(t, store, other)["engine_oil"]
	at := time.Now().UTC().Format(time.RFC3339)

	apply := func(entityType domain.EntityType, operation domain.MutationOperation, id string, payload map[string]any) *domain.MutationResult {
		return store.ApplyMutation(ctx, account, deviceOne, domain.Mutation{
			MutationID: uuid.NewString(), EntityType: entityType, Operation: operation, EntityID: id, Payload: payload,
		}, time.Now())
	}

	valid := map[domain.EntityType]map[string]any{
		domain.EntityReminderConfig: {"vehicle_id": vehicle, "part_type_id": partType, "interval_km": float64(1000), "enabled": true},
		domain.EntityOdometerLog:    {"vehicle_id": vehicle, "odometer_km": float64(10), "recorded_at": at, "source": "manual"},
		domain.EntityFuelLog:        {"vehicle_id": vehicle, "recorded_at": at, "is_full_tank": false},
		domain.EntityServiceLog:     {"vehicle_id": vehicle, "part_type_id": partType, "serviced_at": at},
	}
	const (
		vehicleMessage  = "Vehicle does not belong to this account."
		partTypeMessage = "Part type does not belong to this account."
		odometerMessage = "Odometer reading does not belong to this vehicle."
		scopeMessage    = "An active reminder already exists for this vehicle and part type."
	)

	before, err := store.Pull(ctx, account, 0, 1, nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, test := range []struct {
		name       string
		entityType domain.EntityType
		operation  domain.MutationOperation
		changes    map[string]any
		code       domain.MutationErrorCode
		message    string
	}{
		{"reminder on another account's vehicle", domain.EntityReminderConfig, domain.OperationCreate, map[string]any{"vehicle_id": otherVehicle}, domain.MutationErrorOwnership, vehicleMessage},
		{"reminder on another account's part type", domain.EntityReminderConfig, domain.OperationCreate, map[string]any{"part_type_id": otherPartType}, domain.MutationErrorOwnership, partTypeMessage},
		{"odometer on another account's vehicle", domain.EntityOdometerLog, domain.OperationCreate, map[string]any{"vehicle_id": otherVehicle}, domain.MutationErrorOwnership, vehicleMessage},
		{"fuel on another account's vehicle", domain.EntityFuelLog, domain.OperationCreate, map[string]any{"vehicle_id": otherVehicle}, domain.MutationErrorOwnership, vehicleMessage},
		{"fuel with an unknown reading", domain.EntityFuelLog, domain.OperationCreate, map[string]any{"odometer_log_id": uuid.NewString()}, domain.MutationErrorValidation, odometerMessage},
		{"service on another account's vehicle", domain.EntityServiceLog, domain.OperationCreate, map[string]any{"vehicle_id": otherVehicle}, domain.MutationErrorOwnership, vehicleMessage},
		{"service on another account's part type", domain.EntityServiceLog, domain.OperationCreate, map[string]any{"part_type_id": otherPartType}, domain.MutationErrorOwnership, partTypeMessage},
		// The vehicle is reported first when both references are foreign.
		{"service with two foreign references", domain.EntityServiceLog, domain.OperationCreate, map[string]any{"vehicle_id": otherVehicle, "part_type_id": otherPartType}, domain.MutationErrorOwnership, vehicleMessage},
	} {
		payload := maps.Clone(valid[test.entityType])
		maps.Copy(payload, test.changes)
		result := apply(test.entityType, test.operation, uuid.NewString(), payload)
		if result.Status != domain.StatusRejected || result.ErrorCode != test.code || result.ErrorMessage != test.message ||
			result.ServerSeq != nil || result.Retryable == nil || *result.Retryable {
			t.Errorf("%s: %#v", test.name, result)
		}
	}
	part := map[string]any{"code": "engine_oil", "name": "Mine now", "display_order": float64(1), "active": true}
	if result := apply(domain.EntityPartType, domain.OperationUpdate, otherPartType, part); result.ErrorCode != domain.MutationErrorOwnership || result.ErrorMessage != partTypeMessage {
		t.Errorf("update of another account's part type: %#v", result)
	}

	after, err := store.Pull(ctx, account, before.UntilSeq, 10, nil)
	if err != nil || len(after.Changes) != 0 || after.UntilSeq != before.UntilSeq {
		t.Fatalf("rejections changed the feed: %#v err=%v", after, err)
	}

	// The same payloads apply once their references are valid, without a gap.
	next := before.UntilSeq
	for _, entityType := range []domain.EntityType{domain.EntityReminderConfig, domain.EntityOdometerLog, domain.EntityFuelLog, domain.EntityServiceLog} {
		next++
		if result := apply(entityType, domain.OperationCreate, uuid.NewString(), valid[entityType]); result.Status != domain.StatusApplied || *result.ServerSeq != next {
			t.Fatalf("valid %s: %#v want seq %d", entityType, result, next)
		}
	}

	if result := apply(domain.EntityReminderConfig, domain.OperationCreate, uuid.NewString(), valid[domain.EntityReminderConfig]); result.ErrorCode != domain.MutationErrorValidation || result.ErrorMessage != scopeMessage {
		t.Errorf("second active reminder: %#v", result)
	}
	tombstone := maps.Clone(valid[domain.EntityReminderConfig])
	tombstone["deleted_at"] = at
	if result := apply(domain.EntityReminderConfig, domain.OperationCreate, uuid.NewString(), tombstone); result.Status != domain.StatusApplied || *result.ServerSeq != next+1 {
		t.Errorf("a deleted reminder must not claim the scope: %#v", result)
	}
}
