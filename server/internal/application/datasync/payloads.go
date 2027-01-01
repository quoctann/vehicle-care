package datasync

import (
	"math"
	"time"

	"github.com/google/uuid"

	"github.com/quoctann/vehicle-care/server/internal/domain"
)

// Limits shared by several payloads. PostgreSQL constraints repeat them as the
// last line of defence; the client may be stricter.
const (
	maxLabelBytes = 500
	maxTextBytes  = 2000
	maxKilometers = 99999999.99
	maxCost       = 99999999.99
	maxLiters     = 9999.99
)

// The payload types are the full snapshots of the sync contract. Decode
// functions only establish types and presence; valid applies the value rules.

type VehiclePayload struct {
	Name         string
	PlateNumber  *string
	ArchivedAt   *time.Time
	DeletedAt    *time.Time
	DueSoonRatio *float64
}

func DecodeVehicle(payload map[string]any) (VehiclePayload, error) {
	r := &payloadReader{payload: payload}
	return VehiclePayload{
		Name:         required(r, "name", asText),
		PlateNumber:  optional(r, "plate_number", asText),
		ArchivedAt:   optional(r, "archived_at", asTime),
		DeletedAt:    optional(r, "deleted_at", asTime),
		DueSoonRatio: optional(r, "due_soon_ratio", asNumber),
	}, r.err
}

func (p VehiclePayload) valid() bool {
	return isLabel(p.Name) && isText(p.PlateNumber) &&
		// 0 would mean "always due"; above 1 the interval has already passed.
		(p.DueSoonRatio == nil || (*p.DueSoonRatio > 0 && *p.DueSoonRatio <= 1))
}

type ReminderConfigPayload struct {
	VehicleID          string
	PartTypeID         string
	IntervalKm         *float64
	IntervalDays       *int32
	BaselineOdometerKm *float64
	BaselineDate       *time.Time
	Enabled            bool
	DeletedAt          *time.Time
}

func DecodeReminderConfig(payload map[string]any) (ReminderConfigPayload, error) {
	r := &payloadReader{payload: payload}
	return ReminderConfigPayload{
		VehicleID:          required(r, "vehicle_id", asText),
		PartTypeID:         required(r, "part_type_id", asText),
		IntervalKm:         optional(r, "interval_km", asNumber),
		IntervalDays:       optional(r, "interval_days", asInt32),
		BaselineOdometerKm: optional(r, "baseline_odometer_km", asNumber),
		BaselineDate:       optional(r, "baseline_date", asDate),
		Enabled:            required(r, "enabled", asBool),
		DeletedAt:          optional(r, "deleted_at", asTime),
	}, r.err
}

func (p ReminderConfigPayload) valid() bool {
	return isUUID(p.VehicleID) && isUUID(p.PartTypeID) &&
		(p.IntervalKm != nil || p.IntervalDays != nil) &&
		isPositiveUpTo(p.IntervalKm, maxKilometers) &&
		(p.IntervalDays == nil || *p.IntervalDays >= 1) &&
		isUpTo(p.BaselineOdometerKm, maxKilometers)
}

// ClaimsScope reports whether this reminder is the one allowed per vehicle and
// part type. A disabled reminder still is; a deleted one is not.
func (p ReminderConfigPayload) ClaimsScope() bool { return p.DeletedAt == nil }

type OdometerLogPayload struct {
	VehicleID  string
	OdometerKm float64
	RecordedAt time.Time
	Source     string
	Note       *string
}

func DecodeOdometerLog(payload map[string]any) (OdometerLogPayload, error) {
	r := &payloadReader{payload: payload}
	return OdometerLogPayload{
		VehicleID:  required(r, "vehicle_id", asText),
		OdometerKm: required(r, "odometer_km", asNumber),
		RecordedAt: required(r, "recorded_at", asTime),
		Source:     required(r, "source", asText),
		Note:       optional(r, "note", asText),
	}, r.err
}

func (p OdometerLogPayload) valid() bool {
	return isUUID(p.VehicleID) && isUpTo(&p.OdometerKm, maxKilometers) &&
		(p.Source == "manual" || p.Source == "fuel") && isText(p.Note)
}

type FuelLogPayload struct {
	VehicleID     string
	RecordedAt    time.Time
	Liters        *float64
	Cost          *float64
	Note          *string
	OdometerLogID *string
	IsFullTank    bool
	DeletedAt     *time.Time
}

func DecodeFuelLog(payload map[string]any) (FuelLogPayload, error) {
	r := &payloadReader{payload: payload}
	r.retired("cost_vnd", "shop")
	return FuelLogPayload{
		VehicleID:     required(r, "vehicle_id", asText),
		RecordedAt:    required(r, "recorded_at", asTime),
		Liters:        optional(r, "liters", asNumber),
		Cost:          optional(r, "cost", asNumber),
		Note:          optional(r, "note", asText),
		OdometerLogID: optional(r, "odometer_log_id", asText),
		IsFullTank:    required(r, "is_full_tank", asBool),
		DeletedAt:     optional(r, "deleted_at", asTime),
	}, r.err
}

func (p FuelLogPayload) valid() bool {
	return isUUID(p.VehicleID) && isPositiveUpTo(p.Liters, maxLiters) && isCost(p.Cost) &&
		isText(p.Note) && (p.OdometerLogID == nil || isUUID(*p.OdometerLogID))
}

type ServiceLogPayload struct {
	VehicleID          string
	PartTypeID         string
	ServicedAt         time.Time
	OdometerKmSnapshot *float64
	Cost               *float64
	Note               *string
	DeletedAt          *time.Time
}

func DecodeServiceLog(payload map[string]any) (ServiceLogPayload, error) {
	r := &payloadReader{payload: payload}
	r.retired("cost_vnd")
	return ServiceLogPayload{
		VehicleID:          required(r, "vehicle_id", asText),
		PartTypeID:         required(r, "part_type_id", asText),
		ServicedAt:         required(r, "serviced_at", asTime),
		OdometerKmSnapshot: optional(r, "odometer_km_snapshot", asNumber),
		Cost:               optional(r, "cost", asNumber),
		Note:               optional(r, "note", asText),
		DeletedAt:          optional(r, "deleted_at", asTime),
	}, r.err
}

func (p ServiceLogPayload) valid() bool {
	return isUUID(p.VehicleID) && isUUID(p.PartTypeID) &&
		isUpTo(p.OdometerKmSnapshot, maxKilometers) && isCost(p.Cost) && isText(p.Note)
}

type PartTypePayload struct {
	Code         string
	Name         string
	DisplayOrder int32
	Active       bool
}

func DecodePartType(payload map[string]any) (PartTypePayload, error) {
	r := &payloadReader{payload: payload}
	r.retired("name_vi", "seed_version")
	return PartTypePayload{
		Code:         required(r, "code", asText),
		Name:         required(r, "name", asText),
		DisplayOrder: required(r, "display_order", asInt32),
		Active:       required(r, "active", asBool),
	}, r.err
}

func (p PartTypePayload) valid() bool {
	return isLabel(p.Code) && isLabel(p.Name) && p.DisplayOrder >= 0
}

// payloadRule pairs an entity's validation with the message clients receive.
type payloadRule struct {
	message string
	accepts func(payload map[string]any) bool
}

func rule[P interface{ valid() bool }](message string, decode func(map[string]any) (P, error)) payloadRule {
	return payloadRule{message: message, accepts: func(payload map[string]any) bool {
		decoded, err := decode(payload)
		return err == nil && decoded.valid()
	}}
}

var payloadRules = map[domain.EntityType]payloadRule{
	domain.EntityVehicle:        rule("Vehicle payload is invalid.", DecodeVehicle),
	domain.EntityReminderConfig: rule("Reminder config payload is invalid.", DecodeReminderConfig),
	domain.EntityOdometerLog:    rule("Odometer log payload is invalid.", DecodeOdometerLog),
	domain.EntityFuelLog:        rule("Fuel log payload is invalid.", DecodeFuelLog),
	domain.EntityServiceLog:     rule("Service log payload is invalid.", DecodeServiceLog),
	domain.EntityPartType:       rule("Part type payload is invalid.", DecodePartType),
}

func isUUID(value string) bool { _, err := uuid.Parse(value); return err == nil }

func isLabel(value string) bool { return value != "" && len(value) <= maxLabelBytes }

func isText(value *string) bool { return value == nil || len(*value) <= maxTextBytes }

func isUpTo(value *float64, max float64) bool {
	return value == nil || (*value >= 0 && *value <= max)
}

func isPositiveUpTo(value *float64, max float64) bool {
	return value == nil || (*value > 0 && *value <= max)
}

func isCost(value *float64) bool {
	return isUpTo(value, maxCost) && (value == nil || *value == math.Round(*value*100)/100)
}
