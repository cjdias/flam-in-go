package relays

import (
	"errors"
	"strings"
	"testing"

	"github.com/cjdias/flam-in-go/pkg/flam"
	"github.com/cjdias/flam-in-go/pkg/flam/config"
	"github.com/cjdias/flam-in-go/pkg/flam/container"
	flamdatabase "github.com/cjdias/flam-in-go/pkg/flam/database"
	dbstandard "github.com/cjdias/flam-in-go/pkg/flam/database/configs/standard"
	"github.com/cjdias/flam-in-go/pkg/flam/database/dialects/sqlite"
	"github.com/cjdias/flam-in-go/pkg/flam/factory"
	"github.com/cjdias/flam-in-go/pkg/flam/outbox"
	"github.com/cjdias/flam-in-go/pkg/flam/outbox/relays"
	"github.com/cjdias/flam-in-go/pkg/flam/outbox/relays/database"
	"github.com/cjdias/flam-in-go/tests/flam/testutil"
)

// assertCause fails the test unless err wraps the sentinel, and the
// deepest *flam.Error of its chain wrapping the sentinel holds the
// context.
func assertCause(t *testing.T, err error, sentinel error, ctx map[string]any) {
	t.Helper()
	var found *flam.Error
	for cur := err; cur != nil; cur = errors.Unwrap(cur) {
		var e *flam.Error
		if !errors.As(cur, &e) || !errors.Is(e, sentinel) {
			break
		}
		found, cur = e, e
	}
	if found == nil {
		t.Fatalf("error = %v, want it to wrap %v", err, sentinel)
	}
	testutil.Context(t, found, ctx)
}

func Test_Creator(t *testing.T) {
	t.Run("should provide the configured relays", func(t *testing.T) {
		e := newEnv(t, options{values: map[string]any{
			outbox.RelayConfigPath + ".b": container.Bag{factory.ConfigFieldDriver: database.Driver},
			outbox.RelayConfigPath + ".a": container.Bag{factory.ConfigFieldDriver: database.Driver, database.ConfigFieldProcess: "custom"},
		}})
		got, err := processes(e.app)
		testutil.NoError(t, err)
		ids := map[string]bool{}
		for _, p := range got {
			ids[p.Id()] = true
		}
		testutil.Equal(t, "ids", ids, map[string]bool{"custom": true, "outbox-b": true})
		testutil.Equal(t, "HasTable()", e.conn.Migrator().HasTable(database.Table), true)
	})

	t.Run("should refuse the invalid fields", func(t *testing.T) {
		for _, tc := range []struct {
			name  string
			field string
			value any
		}{
			{"empty connection", database.ConfigFieldConnection, ""},
			{"empty broker", database.ConfigFieldBroker, ""},
			{"non-string process", database.ConfigFieldProcess, 1},
			{"zero poll", database.ConfigFieldPoll, "0s"},
			{"zero batch", database.ConfigFieldBatch, 0},
			{"unparsable lease", database.ConfigFieldLease, "x"},
			{"negative backoff", database.ConfigFieldBackoff, "-1s"},
			{"max backoff under the backoff", database.ConfigFieldMaxBackoff, "1ms"},
			{"non-boolean delete", database.ConfigFieldDelete, "yes"},
			{"negative retention", database.ConfigFieldRetention, "-1s"},
			{"zero cleanup", database.ConfigFieldCleanup, "0s"},
			{"non-boolean migrate", database.ConfigFieldMigrate, 1},
			{"negative stop timeout", database.ConfigFieldStopTimeout, "-1s"},
		} {
			t.Run(tc.name, func(t *testing.T) {
				e := newEnv(t, options{relay: container.Bag{tc.field: tc.value}})
				_, err := processes(e.app)
				assertCause(t, err, database.ErrInvalidField, map[string]any{"id": "main", "field": tc.field})
				if !strings.HasSuffix(err.Error(), "unable to create outbox relay: invalid database outbox relay field") {
					t.Errorf("error = %v", err)
				}
			})
		}
	})

	t.Run("should fail with an unknown connection or broker", func(t *testing.T) {
		e := newEnv(t, options{relay: container.Bag{database.ConfigFieldConnection: "missing"}})
		_, err := processes(e.app)
		if !errors.Is(err, factory.ErrUnknownID) {
			t.Fatalf("error = %v, want ErrUnknownID", err)
		}
		assertCause(t, err, database.ErrConnection, map[string]any{"id": "main", "connection": "missing"})

		e = newEnv(t, options{relay: container.Bag{database.ConfigFieldBroker: "missing"}})
		_, err = processes(e.app)
		if !errors.Is(err, factory.ErrUnknownID) {
			t.Fatalf("error = %v, want ErrUnknownID", err)
		}
		assertCause(t, err, outbox.ErrBroker, map[string]any{"id": "main", "broker": "missing"})
	})

	t.Run("should fail without the database bundle", func(t *testing.T) {
		e := newEnv(t, options{relay: container.Bag{}, bundles: []flam.IBundle{config.NewBundle(), outbox.NewBundle(), relays.NewBundle()}})
		_, err := processes(e.app)
		assertCause(t, err, database.ErrConnection, map[string]any{"id": "main", "connection": "main"})
		if !strings.Contains(err.Error(), "no database connection factory, register the database bundle") {
			t.Errorf("error = %v", err)
		}
	})

	t.Run("should fail without the broker bundle", func(t *testing.T) {
		e := newEnv(t, options{relay: container.Bag{}, bundles: []flam.IBundle{
			config.NewBundle(), flamdatabase.NewBundle(), dbstandard.NewBundle(), sqlite.NewBundle(), outbox.NewBundle(), relays.NewBundle(),
		}})
		_, err := processes(e.app)
		assertCause(t, err, outbox.ErrBroker, map[string]any{"id": "main", "broker": "fake"})
		if !strings.Contains(err.Error(), "no broker factory, register the broker bundle") {
			t.Errorf("error = %v", err)
		}
	})

	t.Run("should fail when the table cannot be migrated", func(t *testing.T) {
		e := newEnv(t, options{relay: container.Bag{}})
		testutil.NoError(t, e.conn.Exec("CREATE VIEW flam_outbox AS SELECT 1 AS id").Error)
		_, err := processes(e.app)
		assertCause(t, err, database.ErrMigrate, map[string]any{"id": "main", "connection": "main"})
	})

	t.Run("should not migrate the table when told not to", func(t *testing.T) {
		e := newEnv(t, options{relay: container.Bag{database.ConfigFieldMigrate: false}})
		_, err := processes(e.app)
		testutil.NoError(t, err)
		testutil.Equal(t, "HasTable()", e.conn.Migrator().HasTable(database.Table), false)
	})
}
