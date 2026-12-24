package stores

import (
	"errors"
	"strings"
	"testing"
	"time"

	"gorm.io/gorm"

	"github.com/cjdias/flam-in-go/pkg/flam"
	"github.com/cjdias/flam-in-go/pkg/flam/container"
	"github.com/cjdias/flam-in-go/pkg/flam/factory"
	"github.com/cjdias/flam-in-go/pkg/flam/ratelimit"
	"github.com/cjdias/flam-in-go/pkg/flam/ratelimit/stores/database"
	"github.com/cjdias/flam-in-go/tests/flam/testutil"
)

// rows returns the rows of the table, by id.
func rows(t *testing.T, conn flam.IDatabaseConnection) map[string]int64 {
	t.Helper()
	var all []database.Row
	testutil.NoError(t, conn.Find(&all).Error)
	byID := map[string]int64{}
	for _, row := range all {
		byID[row.ID] = row.FullAt
	}
	return byID
}

func Test_Database(t *testing.T) {
	t.Run("should declare the driver, fields, paths and table", func(t *testing.T) {
		testutil.Equal(t, "Driver", database.Driver, "flam.ratelimit.stores.driver.database")
		testutil.Equal(t, "Table", database.Table, "flam_rate_limits")
		testutil.Equal(t, "TableName()", database.Row{}.TableName(), "flam_rate_limits")
		testutil.Equal(t, "ConfigFieldConnection", database.ConfigFieldConnection, "connection")
		testutil.Equal(t, "ConfigFieldMigrate", database.ConfigFieldMigrate, "migrate")
		testutil.Equal(t, "ConfigFieldCleanup", database.ConfigFieldCleanup, "cleanup")
		testutil.Equal(t, "DefaultConnectionConfigPath", database.DefaultConnectionConfigPath, "flam.ratelimit.defaults.stores.database.connection")
		testutil.Equal(t, "DefaultMigrateConfigPath", database.DefaultMigrateConfigPath, "flam.ratelimit.defaults.stores.database.migrate")
		testutil.Equal(t, "DefaultCleanupConfigPath", database.DefaultCleanupConfigPath, "flam.ratelimit.defaults.stores.database.cleanup")
		testutil.Equal(t, "ErrorFieldField", database.ErrorFieldField, "field")
		testutil.Equal(t, "ErrorFieldConnection", database.ErrorFieldConnection, "connection")
		for _, c := range []struct {
			sentinel error
			text     string
		}{
			{database.ErrInvalidField, "invalid database rate limit store field"},
			{database.ErrConnection, "unable to get database rate limit store connection"},
			{database.ErrClock, "unable to get database rate limit store clock"},
			{database.ErrMigrate, "unable to migrate rate limit table"},
		} {
			t.Run(c.text, func(t *testing.T) {
				testutil.Equal(t, "sentinel", c.sentinel.Error(), c.text)
			})
		}
	})

	t.Run("should hold the buckets in the rows of the table", func(t *testing.T) {
		h := newHarness(t, database.Driver, nil)
		limit := flam.RateLimit{Rate: 0.5, Burst: 3}
		assertTakes(t, h.first, limit, allowed("a"), allowed("a"), allowed("b"))
		testutil.Equal(t, "rows", rows(t, h.conn), map[string]int64{
			"a": now.Add(4 * time.Second).UnixMicro(),
			"b": now.Add(2 * time.Second).UnixMicro(),
		})
	})

	t.Run("should hold the keys too long for the id column under their hash", func(t *testing.T) {
		h := newHarness(t, database.Driver, nil)
		limit := flam.RateLimit{Rate: 1, Burst: 1}
		long := strings.Repeat("k", 192)
		hashed := "sha256:" + strings.Repeat("0", 64)
		assertTakes(t, h.first, limit, allowed(long), limited(long, time.Second), allowed(long[:191]), allowed(hashed), limited(hashed, time.Second))

		ids := rows(t, h.conn)
		testutil.Equal(t, "rows", len(ids), 3)
		if _, ok := ids[long[:191]]; !ok {
			t.Fatalf("rows = %v, want the key of 191 bytes as it is", ids)
		}
		for id := range ids {
			if len(id) > 191 || id == hashed {
				t.Fatalf("rows = %v, want no id over 191 bytes nor one taken as a hash", ids)
			}
		}
	})

	t.Run("should round the interval up to the microsecond", func(t *testing.T) {
		h := newHarness(t, database.Driver, nil)
		assertTakes(t, h.first, flam.RateLimit{Rate: 3, Burst: 2}, allowed("a"), allowed("a"), limited("a", 333334*time.Microsecond))
		testutil.Equal(t, "rows", rows(t, h.conn), map[string]int64{"a": now.Add(666668 * time.Microsecond).UnixMicro()})
	})

	t.Run("should delete the rows of the buckets full again once per cleanup interval", func(t *testing.T) {
		h := newHarness(t, database.Driver, container.Bag{database.ConfigFieldCleanup: "10s"})
		limit := flam.RateLimit{Rate: 1, Burst: 1}
		assertTakes(t, h.first, limit, allowed("a"), allowed("b"))
		h.clock.Advance(5 * time.Second)
		assertTakes(t, h.first, limit, allowed("c"))
		testutil.Equal(t, "kept", len(rows(t, h.conn)), 3)

		h.clock.Advance(5 * time.Second)
		assertTakes(t, h.first, limit, allowed("d"))
		testutil.Equal(t, "rows", rows(t, h.conn), map[string]int64{"d": now.Add(11 * time.Second).UnixMicro()})
	})

	t.Run("should take again a row full again before its cleanup", func(t *testing.T) {
		h := newHarness(t, database.Driver, container.Bag{database.ConfigFieldCleanup: "1h"})
		limit := flam.RateLimit{Rate: 1, Burst: 2}
		assertTakes(t, h.first, limit, allowed("a"), allowed("a"))
		h.clock.Advance(time.Minute)
		assertTakes(t, h.first, limit, allowed("a"), allowed("a"), limited("a", time.Second))
	})

	t.Run("should fail when the row of the key cannot be read or written", func(t *testing.T) {
		boom := errors.New("boom")
		for _, tc := range []struct {
			name     string
			register func(db *gorm.DB) error
			cause    string
		}{
			{
				"read failing",
				func(db *gorm.DB) error {
					return db.Callback().Query().Before("gorm:query").Register("fail", func(db *gorm.DB) { _ = db.AddError(boom) })
				},
				"boom",
			},
			{
				"insert failing",
				func(db *gorm.DB) error {
					return db.Callback().Create().Before("gorm:create").Register("fail", func(db *gorm.DB) { _ = db.AddError(boom) })
				},
				"boom",
			},
			{
				"insert never taking the row",
				func(db *gorm.DB) error {
					return db.Callback().Create().Replace("gorm:create", func(*gorm.DB) {})
				},
				"rate limit bucket changed by concurrent takes",
			},
		} {
			t.Run("should fail with the "+tc.name, func(t *testing.T) {
				h := newHarness(t, database.Driver, nil)
				testutil.NoError(t, tc.register(h.conn.Gorm()))

				_, _, err := h.first.Take(t.Context(), "a", flam.RateLimit{Rate: 1, Burst: 1})
				testutil.Error(t, err, ratelimit.ErrStorage,
					"unable to take rate limit token: rate limit storage failure: "+tc.cause,
					map[string]any{ratelimit.ErrorFieldID: "first", ratelimit.ErrorFieldKey: "a"})
			})
		}
	})

	t.Run("should fail when the row of the key keeps changing", func(t *testing.T) {
		h := newHarness(t, database.Driver, nil)
		limit := flam.RateLimit{Rate: 1, Burst: 2}
		assertTakes(t, h.first, limit, allowed("a"))
		// the token left is never taken, as by concurrent takes
		testutil.NoError(t, h.conn.Gorm().Callback().Update().Replace("gorm:update", func(*gorm.DB) {}))

		_, _, err := h.first.Take(t.Context(), "a", limit)
		testutil.Error(t, err, ratelimit.ErrStorage,
			"unable to take rate limit token: rate limit storage failure: rate limit bucket changed by concurrent takes",
			map[string]any{ratelimit.ErrorFieldID: "first", ratelimit.ErrorFieldKey: "a"})
		testutil.Equal(t, "rows", rows(t, h.conn), map[string]int64{"a": now.Add(time.Second).UnixMicro()})
	})

	t.Run("should create the store of the defaults", func(t *testing.T) {
		s, err := newStore(t, container.Bag{factory.ConfigFieldDriver: database.Driver}, map[string]any{
			database.DefaultConnectionConfigPath: "main",
		}, testutil.NewClock(now), backends{database: true})
		testutil.NoError(t, err)
		testutil.Equal(t, "Id()", s.Id(), "main")
		assertTakes(t, s, flam.RateLimit{Rate: 1, Burst: 1}, allowed("a"), limited("a", time.Second))
	})

	t.Run("should leave the table to the application when not migrating", func(t *testing.T) {
		app := newApp(t, map[string]any{ratelimit.StoreConfigPath + ".main": container.Bag{
			factory.ConfigFieldDriver:      database.Driver,
			database.ConfigFieldConnection: "main",
			database.ConfigFieldMigrate:    false,
		}}, testutil.NewClock(now), backends{database: true})
		testutil.NoError(t, app.Invoke(func(stores flam.IRateLimitStoreFactory, conns flam.IDatabaseConnectionFactory) error {
			s, err := stores.Get("main")
			testutil.NoError(t, err)
			conn, err := conns.Get("main")
			testutil.NoError(t, err)
			testutil.Equal(t, "HasTable()", conn.Migrator().HasTable(database.Table), false)
			if _, _, err := s.Take(t.Context(), "a", flam.RateLimit{Rate: 1, Burst: 1}); !errors.Is(err, ratelimit.ErrStorage) {
				t.Fatalf("Take() = %v, want ratelimit.ErrStorage", err)
			}

			testutil.NoError(t, database.Migrate(conn.Gorm()))
			testutil.Equal(t, "HasTable()", conn.Migrator().HasTable(database.Table), true)
			assertTakes(t, s, flam.RateLimit{Rate: 1, Burst: 1}, allowed("a"), limited("a", time.Second))
			return nil
		}))
	})

	t.Run("should create and drop the table with its migration", func(t *testing.T) {
		app := newApp(t, nil, testutil.NewClock(now), backends{database: true})
		testutil.NoError(t, app.Invoke(func(conns flam.IDatabaseConnectionFactory) error {
			conn, err := conns.Get("main")
			testutil.NoError(t, err)
			m := database.NewMigration("20261216000000", "ratelimit", "previous")
			testutil.Equal(t, "Id()", m.Id(), "20261216000000")
			testutil.Equal(t, "Description()", m.Description(), "create the flam_rate_limits table")
			testutil.NoError(t, m.Up(conn))
			testutil.Equal(t, "HasTable()", conn.Migrator().HasTable(database.Table), true)
			testutil.NoError(t, m.Down(conn))
			testutil.Equal(t, "HasTable()", conn.Migrator().HasTable(database.Table), false)
			return nil
		}))
	})

	t.Run("should fail to migrate a closed database", func(t *testing.T) {
		app := newApp(t, nil, testutil.NewClock(now), backends{database: true})
		testutil.NoError(t, app.Invoke(func(conns flam.IDatabaseConnectionFactory) error {
			conn, err := conns.Get("main")
			testutil.NoError(t, err)
			sqlDB, err := conn.DB()
			testutil.NoError(t, err)
			testutil.NoError(t, sqlDB.Close())
			err = database.Migrate(conn.Gorm())
			if !errors.Is(err, database.ErrMigrate) {
				t.Fatalf("Migrate() = %v, want database.ErrMigrate", err)
			}
			return nil
		}))
	})

	t.Run("should fail to create the store over a closed database", func(t *testing.T) {
		app := newApp(t, map[string]any{ratelimit.StoreConfigPath + ".main": container.Bag{
			factory.ConfigFieldDriver:      database.Driver,
			database.ConfigFieldConnection: "main",
		}}, testutil.NewClock(now), backends{database: true})
		testutil.NoError(t, app.Invoke(func(stores flam.IRateLimitStoreFactory, conns flam.IDatabaseConnectionFactory) error {
			conn, err := conns.Get("main")
			testutil.NoError(t, err)
			sqlDB, err := conn.DB()
			testutil.NoError(t, err)
			testutil.NoError(t, sqlDB.Close())
			_, err = stores.Get("main")
			if !errors.Is(err, database.ErrMigrate) {
				t.Fatalf("Get() = %v, want database.ErrMigrate", err)
			}
			var e *flam.Error
			errors.As(errors.Unwrap(err), &e)
			testutil.Context(t, e, map[string]any{ratelimit.ErrorFieldID: "main", database.ErrorFieldConnection: "main"})
			return nil
		}))
	})

	t.Run("should fail on an invalid field", func(t *testing.T) {
		for _, tc := range []struct {
			name   string
			fields container.Bag
			field  string
		}{
			{"connection missing", container.Bag{}, database.ConfigFieldConnection},
			{"connection type", container.Bag{database.ConfigFieldConnection: 1}, database.ConfigFieldConnection},
			{"migrate type", container.Bag{database.ConfigFieldConnection: "main", database.ConfigFieldMigrate: "yes"}, database.ConfigFieldMigrate},
			{"cleanup type", container.Bag{database.ConfigFieldConnection: "main", database.ConfigFieldCleanup: true}, database.ConfigFieldCleanup},
			{"cleanup zero", container.Bag{database.ConfigFieldConnection: "main", database.ConfigFieldCleanup: "0s"}, database.ConfigFieldCleanup},
		} {
			t.Run(tc.name, func(t *testing.T) {
				tc.fields[factory.ConfigFieldDriver] = database.Driver
				_, err := newStore(t, tc.fields, nil, testutil.NewClock(now), backends{database: true})
				testutil.Error(t, errors.Unwrap(err), database.ErrInvalidField,
					"unable to create database rate limit store: invalid database rate limit store field",
					map[string]any{ratelimit.ErrorFieldID: "main", database.ErrorFieldField: tc.field})
			})
		}
	})

	t.Run("should fail without clock", func(t *testing.T) {
		_, err := newStore(t, container.Bag{factory.ConfigFieldDriver: database.Driver, database.ConfigFieldConnection: "main"}, nil, nil, backends{database: true})
		testutil.Error(t, errors.Unwrap(err), database.ErrClock,
			"unable to create database rate limit store: unable to get database rate limit store clock",
			map[string]any{ratelimit.ErrorFieldID: "main"})
	})

	t.Run("should fail on an unknown connection", func(t *testing.T) {
		_, err := newStore(t, container.Bag{factory.ConfigFieldDriver: database.Driver, database.ConfigFieldConnection: "other"}, nil, testutil.NewClock(now), backends{database: true})
		if !errors.Is(err, database.ErrConnection) || !errors.Is(err, factory.ErrUnknownID) {
			t.Fatalf("Get() = %v, want database.ErrConnection and factory.ErrUnknownID", err)
		}
		var e *flam.Error
		errors.As(errors.Unwrap(err), &e)
		testutil.Context(t, e, map[string]any{ratelimit.ErrorFieldID: "main", database.ErrorFieldConnection: "other"})
	})

	t.Run("should fail without connection factory", func(t *testing.T) {
		_, err := newStore(t, container.Bag{factory.ConfigFieldDriver: database.Driver, database.ConfigFieldConnection: "main"}, nil, testutil.NewClock(now), backends{})
		if !errors.Is(err, database.ErrConnection) {
			t.Fatalf("Get() = %v, want database.ErrConnection", err)
		}
		testutil.Equal(t, "cause", errors.Unwrap(err).Error(),
			"unable to create database rate limit store: unable to get database rate limit store connection: no database connection factory, register the database bundle")
	})
}
