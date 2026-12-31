package datasync

import (
	"errors"
	"fmt"
	"math"
	"time"
)

// ErrInvalidPayload marks a payload that can never be stored as sent. Its text
// names the field but never the value.
var ErrInvalidPayload = errors.New("invalid payload")

// payloadReader converts the untyped JSON of one snapshot into typed fields. It
// remembers the first field with a missing or mistyped value, so a decoder can
// read every field in one expression and check err once. For optional fields a
// missing key and null both read as nil.
type payloadReader struct {
	payload map[string]any
	err     error
}

func (r *payloadReader) fail(key string) {
	if r.err == nil {
		r.err = fmt.Errorf("%w: field %q", ErrInvalidPayload, key)
	}
}

// retired rejects keys of earlier formats, whose value would be lost silently.
func (r *payloadReader) retired(keys ...string) {
	for _, key := range keys {
		if _, exists := r.payload[key]; exists {
			r.fail(key)
		}
	}
}

// optional reads a field that may be missing or null.
func optional[T any](r *payloadReader, key string, convert func(any) (T, bool)) *T {
	raw := r.payload[key]
	if raw == nil {
		return nil
	}
	value, ok := convert(raw)
	if !ok {
		r.fail(key)
		return nil
	}
	return &value
}

// required reads a field that must have a value.
func required[T any](r *payloadReader, key string, convert func(any) (T, bool)) T {
	value := optional(r, key, convert)
	if value == nil {
		r.fail(key)
		var zero T
		return zero
	}
	return *value
}

func asText(raw any) (string, bool) {
	value, ok := raw.(string)
	return value, ok
}

func asBool(raw any) (bool, bool) {
	value, ok := raw.(bool)
	return value, ok
}

func asNumber(raw any) (float64, bool) {
	value, ok := raw.(float64)
	return value, ok && !math.IsNaN(value) && !math.IsInf(value, 0)
}

func asInt32(raw any) (int32, bool) {
	value, ok := asNumber(raw)
	if !ok || math.Trunc(value) != value || value < math.MinInt32 || value > math.MaxInt32 {
		return 0, false
	}
	return int32(value), true
}

func asTime(raw any) (time.Time, bool) { return parseTime(raw, time.RFC3339) }

func asDate(raw any) (time.Time, bool) { return parseTime(raw, time.DateOnly) }

func parseTime(raw any, layout string) (time.Time, bool) {
	text, ok := raw.(string)
	if !ok {
		return time.Time{}, false
	}
	value, err := time.Parse(layout, text)
	return value, err == nil
}
