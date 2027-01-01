package domain

import (
	"reflect"
	"testing"
	"time"
)

func TestReplayedKeepsTheOriginalAnswer(t *testing.T) {
	seq, at := int64(7), time.Unix(1, 0)
	applied := MutationResult{MutationID: "m", Status: StatusApplied, ServerSeq: &seq, ServerSyncedAt: &at}
	if got := applied.Replayed(); got.Status != StatusDuplicate || *got.ServerSeq != 7 || !got.ServerSyncedAt.Equal(at) {
		t.Errorf("applied: %#v", got)
	}
	if applied.Status != StatusApplied {
		t.Error("the stored answer was modified")
	}
	rejected := Mutation{MutationID: "m"}.Rejected(RejectForeignVehicle)
	if got := rejected.Replayed(); !reflect.DeepEqual(got, rejected) {
		t.Errorf("a rejection must be replayed unchanged: %#v", got)
	}
}

func TestOnlyTemporaryFailuresAreRetryable(t *testing.T) {
	mutation := Mutation{MutationID: "m"}
	if got := mutation.Rejected(RejectReminderScopeTaken); got.Status != StatusRejected || got.MutationID != "m" ||
		got.ErrorCode != MutationErrorValidation || got.ErrorMessage != RejectReminderScopeTaken.Message || *got.Retryable {
		t.Errorf("rejected: %#v", got)
	}
	if got := mutation.TemporarilyFailed(); got.Status != StatusRetryableError || got.MutationID != "m" ||
		got.ErrorCode != MutationErrorInternal || !*got.Retryable {
		t.Errorf("temporary: %#v", got)
	}
}

func TestCompleteSnapshot(t *testing.T) {
	stored := map[string]any{"name": "old", "plate_number": "59A1", "due_soon_ratio": 0.5}
	incoming := map[string]any{"name": "new", "plate_number": nil}
	want := map[string]any{"name": "new", "plate_number": nil, "due_soon_ratio": 0.5}
	if got := CompleteSnapshot(stored, incoming); !reflect.DeepEqual(got, want) {
		t.Errorf("got %v want %v", got, want)
	}
	if len(incoming) != 2 || stored["name"] != "old" {
		t.Error("an argument was modified")
	}
	if got := CompleteSnapshot(nil, incoming); !reflect.DeepEqual(got, incoming) {
		t.Errorf("first write: %v", got)
	}
}
