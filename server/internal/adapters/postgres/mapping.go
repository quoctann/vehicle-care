package postgres

import (
	"database/sql"
	"strconv"
	"time"
)

// These helpers convert optional payload fields to nullable SQL parameters.

func nullString(value *string) sql.NullString {
	if value == nil {
		return sql.NullString{}
	}
	return sql.NullString{String: *value, Valid: true}
}

func nullInt32(value *int32) sql.NullInt32 {
	if value == nil {
		return sql.NullInt32{}
	}
	return sql.NullInt32{Int32: *value, Valid: true}
}

func nullTime(value *time.Time) sql.NullTime {
	if value == nil {
		return sql.NullTime{}
	}
	return sql.NullTime{Time: *value, Valid: true}
}

// numericString formats a float64 the way a numeric(p,s) column parameter must
// be sent as text over the wire; PostgreSQL applies the column's own scale when
// storing it.
func numericString(value float64) string {
	return strconv.FormatFloat(value, 'f', -1, 64)
}

func nullNumericString(value *float64) sql.NullString {
	if value == nil {
		return sql.NullString{}
	}
	return sql.NullString{String: numericString(*value), Valid: true}
}
