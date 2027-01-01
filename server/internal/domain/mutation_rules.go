package domain

import "maps"

// The rules of one mutation that need no storage. A store applies them inside
// its transaction: exactly-once application also needs the entity, sequence,
// change and acknowledgment to commit together, which only the store can do.

// Rejection is a final business refusal, as opposed to a storage failure.
// Clients receive its code and message, and block the mutation until the user
// acts.
type Rejection struct {
	Code    MutationErrorCode
	Message string
}

var (
	RejectUnsupportedEntity = Rejection{MutationErrorValidation, "Unsupported entity type."}
	RejectForeignVehicle    = Rejection{MutationErrorOwnership, "Vehicle does not belong to this account."}
	RejectForeignPartType   = Rejection{MutationErrorOwnership, "Part type does not belong to this account."}
	// RejectForeignReading covers another vehicle's reading and an unknown one.
	RejectForeignReading     = Rejection{MutationErrorValidation, "Odometer reading does not belong to this vehicle."}
	RejectReminderScopeTaken = Rejection{MutationErrorValidation, "An active reminder already exists for this vehicle and part type."}
)

// Rejected is the acknowledgment of a refused mutation.
func (m Mutation) Rejected(reason Rejection) MutationResult {
	retryable := false
	return MutationResult{
		MutationID: m.MutationID, Status: StatusRejected,
		ErrorCode: reason.Code, ErrorMessage: reason.Message, Retryable: &retryable,
	}
}

// TemporarilyFailed asks the client to send the same mutation again. It must
// not be stored as an acknowledgment.
func (m Mutation) TemporarilyFailed() MutationResult {
	retryable := true
	return MutationResult{
		MutationID: m.MutationID, Status: StatusRetryableError,
		ErrorCode: MutationErrorInternal, ErrorMessage: "Temporary storage failure. Please retry.", Retryable: &retryable,
	}
}

// Replayed is the answer to a retry of a mutation that already has an
// acknowledgment: the original one, with applied reported as duplicate.
func (r MutationResult) Replayed() MutationResult {
	if r.Status == StatusApplied {
		r.Status = StatusDuplicate
	}
	return r
}

// CompleteSnapshot fills an update from the stored payload. A client older than
// a field omits its key, which must not erase the value; an explicit null still
// clears it. Neither argument is modified.
func CompleteSnapshot(stored, incoming map[string]any) map[string]any {
	complete := make(map[string]any, len(stored)+len(incoming))
	maps.Copy(complete, stored)
	maps.Copy(complete, incoming)
	return complete
}
