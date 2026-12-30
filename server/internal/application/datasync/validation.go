package datasync

import "github.com/quoctann/vehicle-care/server/internal/domain"

func validateMutation(mutation domain.Mutation) (domain.MutationErrorCode, string) {
	if !isUUID(mutation.MutationID) || !isUUID(mutation.EntityID) || mutation.Payload == nil {
		return domain.MutationErrorValidation, "Mutation identifiers must be UUIDs and payload is required."
	}
	entityType := mutation.EntityType
	if !entityType.IsSupported() || (mutation.Operation != domain.OperationCreate && mutation.Operation != domain.OperationUpdate) {
		return domain.MutationErrorValidation, "Mutation entity_type or operation is invalid."
	}
	if !entityType.IsMutable() && mutation.Operation != domain.OperationCreate {
		return domain.MutationErrorValidation, "Append-only entities only support create."
	}
	rule, known := payloadRules[entityType]
	if !known {
		return domain.MutationErrorValidation, "Mutation entity_type or operation is invalid."
	}
	if !rule.accepts(mutation.Payload) {
		return domain.MutationErrorValidation, rule.message
	}
	// "code" doubling as the row's own id keeps UNIQUE(account_id, code)
	// collision-free for custom rows without an extra query: a fresh
	// client-generated UUID cannot collide with another account-local code.
	// Seeded rows (code like "engine_oil", id a random uuid) are only ever
	// updated, so the rule must not apply to updates.
	if entityType == domain.EntityPartType && mutation.Operation == domain.OperationCreate && mutation.Payload["code"] != mutation.EntityID {
		return domain.MutationErrorValidation, "part_type code must equal its id for custom entries."
	}
	return "", ""
}
