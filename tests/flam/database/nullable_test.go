package database

import (
	"database/sql"
	"testing"
	"time"

	"github.com/cjdias/flam-in-go/pkg/flam/database"
	"github.com/cjdias/flam-in-go/tests/flam/testutil"
)

func Test_Nullable(t *testing.T) {
	now := time.Date(2026, 12, 2, 10, 30, 0, 0, time.UTC)

	t.Run("should answer the valid value, zero values included", func(t *testing.T) {
		for _, tc := range []struct {
			name string
			got  any
			want any
		}{
			{"NullBool(true)", database.NullBool(true), sql.NullBool{Bool: true, Valid: true}},
			{"NullBool(false)", database.NullBool(false), sql.NullBool{Bool: false, Valid: true}},
			{"NullInt16(-7)", database.NullInt16(-7), sql.NullInt16{Int16: -7, Valid: true}},
			{"NullInt16(0)", database.NullInt16(0), sql.NullInt16{Valid: true}},
			{"NullInt32(42)", database.NullInt32(42), sql.NullInt32{Int32: 42, Valid: true}},
			{"NullInt32(0)", database.NullInt32(0), sql.NullInt32{Valid: true}},
			{"NullInt64(1<<40)", database.NullInt64(1 << 40), sql.NullInt64{Int64: 1 << 40, Valid: true}},
			{"NullInt64(0)", database.NullInt64(0), sql.NullInt64{Valid: true}},
			{"NullFloat64(1.5)", database.NullFloat64(1.5), sql.NullFloat64{Float64: 1.5, Valid: true}},
			{"NullFloat64(0)", database.NullFloat64(0), sql.NullFloat64{Valid: true}},
			{"NullString(john)", database.NullString("john"), sql.NullString{String: "john", Valid: true}},
			{"NullString()", database.NullString(""), sql.NullString{Valid: true}},
			{"NullTime(now)", database.NullTime(now), sql.NullTime{Time: now, Valid: true}},
			{"NullTime(zero time)", database.NullTime(time.Time{}), sql.NullTime{Valid: true}},
		} {
			t.Run(tc.name, func(t *testing.T) {
				testutil.Equal(t, "value", tc.got, tc.want)
			})
		}
	})
}

func Test_Nullable_Query(t *testing.T) {
	type row struct {
		ID    uint
		Flag  sql.NullBool
		Small sql.NullInt16
		Mid   sql.NullInt32
		Big   sql.NullInt64
		Ratio sql.NullFloat64
		Name  sql.NullString
		At    sql.NullTime
	}

	db := openDB(t)
	testutil.NoError(t, db.AutoMigrate(&row{}))
	at := time.Date(2026, 12, 2, 10, 30, 0, 0, time.UTC)
	set := row{
		Flag:  database.NullBool(false),
		Small: database.NullInt16(0),
		Mid:   database.NullInt32(0),
		Big:   database.NullInt64(0),
		Ratio: database.NullFloat64(0),
		Name:  database.NullString(""),
		At:    database.NullTime(at),
	}
	testutil.NoError(t, db.Create(&set).Error)
	unset := row{}
	testutil.NoError(t, db.Create(&unset).Error)

	t.Run("should store the zero values, not null", func(t *testing.T) {
		var count int64
		testutil.NoError(t, db.Model(&row{}).
			Where("flag IS NOT NULL AND small IS NOT NULL AND mid IS NOT NULL AND big IS NOT NULL").
			Where("ratio IS NOT NULL AND name IS NOT NULL AND at IS NOT NULL").
			Count(&count).Error)
		testutil.Equal(t, "count", count, int64(1))

		var got row
		testutil.NoError(t, db.First(&got, set.ID).Error)
		got.At.Time = got.At.Time.UTC()
		testutil.Equal(t, "row", got, set)
	})

	t.Run("should store the unset values as null", func(t *testing.T) {
		var got row
		testutil.NoError(t, db.First(&got, unset.ID).Error)
		testutil.Equal(t, "row", got, row{ID: unset.ID})
	})
}
