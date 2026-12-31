package postgres_test

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/quoctann/vehicle-care/server/internal/domain"
)

// A client older than a field sends full snapshots without its key. That must
// not erase the value a newer client stored, while an explicit null still does.
func TestUpdateKeepsStoredValueForMissingKeys(t *testing.T) {
	t.Parallel()
	store, _ := newTestStore(t)
	ctx := context.Background()
	accountID := newAccount(t, store)
	vehicleID := uuid.NewString()

	apply := func(entityType domain.EntityType, operation domain.MutationOperation, id string, payload map[string]any) map[string]any {
		t.Helper()
		size := len(payload)
		result := store.ApplyMutation(ctx, accountID, deviceOne, domain.Mutation{
			MutationID: uuid.NewString(), EntityType: entityType, Operation: operation, EntityID: id, Payload: payload,
		}, time.Now())
		if result.Status != domain.StatusApplied {
			t.Fatalf("%s %s: %#v", operation, entityType, result)
		}
		if len(payload) != size {
			t.Fatalf("the caller's payload was modified: %v", payload)
		}
		page, err := store.Pull(ctx, accountID, *result.ServerSeq-1, 1, nil)
		if err != nil || len(page.Changes) != 1 {
			t.Fatalf("read feed: page=%#v err=%v", page, err)
		}
		return page.Changes[0].Payload
	}

	apply(domain.EntityVehicle, domain.OperationCreate, vehicleID, map[string]any{
		"name": "New client", "plate_number": "59A1", "archived_at": nil, "deleted_at": nil, "due_soon_ratio": 0.5,
	})

	t.Run("missing key keeps the value", func(t *testing.T) {
		got := apply(domain.EntityVehicle, domain.OperationUpdate, vehicleID, map[string]any{
			"name": "Old client", "plate_number": "59A2", "archived_at": nil, "deleted_at": nil,
		})
		if got["name"] != "Old client" || got["plate_number"] != "59A2" || got["due_soon_ratio"] != 0.5 {
			t.Fatalf("unexpected snapshot: %v", got)
		}
	})

	t.Run("explicit null clears the value", func(t *testing.T) {
		got := apply(domain.EntityVehicle, domain.OperationUpdate, vehicleID, map[string]any{
			"name": "New client", "plate_number": nil, "archived_at": nil, "deleted_at": nil, "due_soon_ratio": nil,
		})
		if got["plate_number"] != nil || got["due_soon_ratio"] != nil {
			t.Fatalf("null did not clear: %v", got)
		}
	})

	t.Run("dates, numbers and references survive a round trip", func(t *testing.T) {
		partTypeID := seedPartTypes(t, store, accountID)["engine_oil"]
		reminderID := uuid.NewString()
		apply(domain.EntityReminderConfig, domain.OperationCreate, reminderID, map[string]any{
			"vehicle_id": vehicleID, "part_type_id": partTypeID, "interval_km": 1500.5, "interval_days": float64(90),
			"baseline_odometer_km": 10.25, "baseline_date": "2026-01-02", "enabled": true, "deleted_at": nil,
		})
		got := apply(domain.EntityReminderConfig, domain.OperationUpdate, reminderID, map[string]any{
			"vehicle_id": vehicleID, "part_type_id": partTypeID, "interval_km": float64(2000), "enabled": false,
		})
		if got["interval_km"] != float64(2000) || got["enabled"] != false || got["interval_days"] != float64(90) ||
			got["baseline_odometer_km"] != 10.25 || got["baseline_date"] != "2026-01-02" {
			t.Fatalf("unexpected reminder snapshot: %v", got)
		}
	})

	t.Run("missing deleted_at does not revive a tombstone", func(t *testing.T) {
		partTypeID := seedPartTypes(t, store, accountID)["battery"]
		payload := func(extra map[string]any) map[string]any {
			base := map[string]any{"vehicle_id": vehicleID, "part_type_id": partTypeID, "interval_km": float64(1000), "enabled": true}
			for key, value := range extra {
				base[key] = value
			}
			return base
		}
		deleted := uuid.NewString()
		apply(domain.EntityReminderConfig, domain.OperationCreate, deleted, payload(map[string]any{"deleted_at": "2026-02-03T04:05:06.123456Z"}))
		apply(domain.EntityReminderConfig, domain.OperationCreate, uuid.NewString(), payload(nil))

		// Reviving it would also collide with the active reminder above.
		got := apply(domain.EntityReminderConfig, domain.OperationUpdate, deleted, payload(nil))
		if got["deleted_at"] == nil {
			t.Fatalf("tombstone was revived: %v", got)
		}
		stored, err := time.Parse(time.RFC3339, got["deleted_at"].(string))
		if err != nil || !stored.Equal(time.Date(2026, 2, 3, 4, 5, 6, 123456000, time.UTC)) {
			t.Fatalf("tombstone time changed: %v err=%v", got["deleted_at"], err)
		}
	})
}
