package database

import (
	"database/sql"
	"time"
)

// NullBool returns the nullable bool of the value.
func NullBool(
	value bool,
) sql.NullBool {
	return sql.NullBool{Bool: value, Valid: true}
}

// NullInt16 returns the nullable int16 of the value.
func NullInt16(
	value int16,
) sql.NullInt16 {
	return sql.NullInt16{Int16: value, Valid: true}
}

// NullInt32 returns the nullable int32 of the value.
func NullInt32(
	value int32,
) sql.NullInt32 {
	return sql.NullInt32{Int32: value, Valid: true}
}

// NullInt64 returns the nullable int64 of the value.
func NullInt64(
	value int64,
) sql.NullInt64 {
	return sql.NullInt64{Int64: value, Valid: true}
}

// NullFloat64 returns the nullable float64 of the value.
func NullFloat64(
	value float64,
) sql.NullFloat64 {
	return sql.NullFloat64{Float64: value, Valid: true}
}

// NullString returns the nullable string of the value.
func NullString(
	value string,
) sql.NullString {
	return sql.NullString{String: value, Valid: true}
}

// NullTime returns the nullable time of the value.
func NullTime(
	value time.Time,
) sql.NullTime {
	return sql.NullTime{Time: value, Valid: true}
}
