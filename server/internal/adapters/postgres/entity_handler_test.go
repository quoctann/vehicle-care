package postgres

import (
	"testing"

	"github.com/quoctann/vehicle-care/server/internal/domain"
)

func TestEveryEntityHasACompleteHandler(t *testing.T) {
	for _, entityType := range []domain.EntityType{
		domain.EntityVehicle, domain.EntityReminderConfig, domain.EntityOdometerLog,
		domain.EntityFuelLog, domain.EntityServiceLog, domain.EntityPartType,
	} {
		handler, ok := entityHandlers[entityType]
		if !ok || handler.decode == nil || handler.canonical == nil {
			t.Errorf("%s: incomplete handler", entityType)
		}
		if mutable := handler.lock != nil; mutable != entityType.IsMutable() || mutable == (handler.findApplied != nil) {
			t.Errorf("%s: a handler needs lock when mutable and findApplied when append-only", entityType)
		}
	}
	for entityType := range entityHandlers {
		if !entityType.IsSupported() {
			t.Errorf("%s: handled but not supported by the domain", entityType)
		}
	}
}
