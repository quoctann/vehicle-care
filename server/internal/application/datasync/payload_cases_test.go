package datasync

import (
	"encoding/json"
	"os"
	"testing"

	"github.com/google/uuid"

	"github.com/quoctann/vehicle-care/server/internal/domain"
)

type payloadCase struct {
	EntityType domain.EntityType `json:"entity_type"`
	Name       string            `json:"name"`
	Valid      bool              `json:"valid"`
	Payload    map[string]any    `json:"payload"`
}

// loadPayloadCases reads the cases the client tests also run.
func loadPayloadCases(t *testing.T) []payloadCase {
	t.Helper()
	data, err := os.ReadFile("../../../../testdata/sync-payload-cases.json")
	if err != nil {
		t.Fatal(err)
	}
	var file struct {
		Cases []payloadCase `json:"cases"`
	}
	if err := json.Unmarshal(data, &file); err != nil {
		t.Fatal(err)
	}
	if len(file.Cases) == 0 {
		t.Fatal("no shared payload cases")
	}
	return file.Cases
}

func TestSharedPayloadCases(t *testing.T) {
	messages := map[domain.EntityType]string{
		domain.EntityVehicle:        "Vehicle payload is invalid.",
		domain.EntityReminderConfig: "Reminder config payload is invalid.",
		domain.EntityOdometerLog:    "Odometer log payload is invalid.",
		domain.EntityFuelLog:        "Fuel log payload is invalid.",
		domain.EntityServiceLog:     "Service log payload is invalid.",
		domain.EntityPartType:       "Part type payload is invalid.",
	}
	for _, test := range loadPayloadCases(t) {
		t.Run(string(test.EntityType)+"/"+test.Name, func(t *testing.T) {
			operation := domain.OperationUpdate
			if !test.EntityType.IsMutable() {
				operation = domain.OperationCreate
			}
			code, message := validateMutation(domain.Mutation{
				MutationID: uuid.NewString(), EntityID: uuid.NewString(),
				EntityType: test.EntityType, Operation: operation, Payload: test.Payload,
			})
			if test.Valid && (code != "" || message != "") {
				t.Fatalf("rejected a valid payload: %s %s", code, message)
			}
			if !test.Valid && (code != domain.MutationErrorValidation || message != messages[test.EntityType]) {
				t.Fatalf("code=%q message=%q", code, message)
			}
		})
	}
}
