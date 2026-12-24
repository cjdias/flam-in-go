package queues

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"go.uber.org/dig"
	gormsqlite "gorm.io/driver/sqlite"
	"gorm.io/gorm"

	"github.com/cjdias/flam-in-go/pkg/flam"
	"github.com/cjdias/flam-in-go/pkg/flam/config"
	"github.com/cjdias/flam-in-go/pkg/flam/container"
	flamdatabase "github.com/cjdias/flam-in-go/pkg/flam/database"
	dbstandard "github.com/cjdias/flam-in-go/pkg/flam/database/configs/standard"
	"github.com/cjdias/flam-in-go/pkg/flam/database/dialects/sqlite"
	"github.com/cjdias/flam-in-go/pkg/flam/factory"
	"github.com/cjdias/flam-in-go/pkg/flam/jobs"
	"github.com/cjdias/flam-in-go/pkg/flam/jobs/queues"
	"github.com/cjdias/flam-in-go/pkg/flam/jobs/queues/database"
	"github.com/cjdias/flam-in-go/tests/flam/testutil"
)

// assertCause fails the test unless err wraps the sentinel and holds the
// context.
func assertCause(t *testing.T, err error, sentinel error, ctx map[string]any) {
	t.Helper()
	var e *flam.Error
	if !errors.Is(err, sentinel) || !errors.As(err, &e) {
		t.Fatalf("error = %v, want it to wrap %v", err, sentinel)
	}
	testutil.Context(t, e, ctx)
}

func Test_Creator(t *testing.T) {
	t.Run("should refuse the invalid fields", func(t *testing.T) {
		for _, tc := range []struct {
			name  string
			field string
			value any
		}{
			{"empty connection", database.ConfigFieldConnection, ""},
			{"empty process", database.ConfigFieldProcess, ""},
			{"non-string topic", database.ConfigFieldTopic, 1},
			{"zero poll", database.ConfigFieldPoll, "0s"},
			{"zero concurrency", database.ConfigFieldConcurrency, 0},
			{"negative lease", database.ConfigFieldLease, "-1s"},
			{"unparsable backoff", database.ConfigFieldBackoff, "x"},
			{"max backoff under the backoff", database.ConfigFieldMaxBackoff, "1ms"},
			{"zero max attempts", database.ConfigFieldMaxAttempts, 0},
			{"negative retention", database.ConfigFieldRetention, "-1s"},
			{"zero cleanup", database.ConfigFieldCleanup, "0s"},
			{"non-duration stop timeout", database.ConfigFieldStopTimeout, true},
			{"unknown locking", database.ConfigFieldLocking, "other"},
			{"non-boolean migrate", database.ConfigFieldMigrate, "yes"},
			{"non-string broker", database.ConfigFieldBroker, 1},
		} {
			t.Run(tc.name, func(t *testing.T) {
				e := newEnv(t, options{queue: container.Bag{tc.field: tc.value}})
				_, err := e.queues(t).Get("main")
				assertCause(t, errors.Unwrap(err), database.ErrInvalidField, map[string]any{"id": "main", "field": tc.field})
			})
		}
	})

	t.Run("should take the missing fields from their defaults", func(t *testing.T) {
		e := newEnv(t, options{queue: container.Bag{}, values: map[string]any{database.DefaultMaxAttemptsConfigPath: 7}})
		id := enqueue(t, e.queue(t), "kind", nil)
		testutil.Equal(t, "MaxAttempts", e.row(t, id).MaxAttempts, 7)
	})

	t.Run("should allow five attempts unless configured", func(t *testing.T) {
		e := newEnv(t, options{queue: container.Bag{}})
		id := enqueue(t, e.queue(t), "kind", nil)
		testutil.Equal(t, "MaxAttempts", e.row(t, id).MaxAttempts, 5)
	})

	t.Run("should refuse a nil handler", func(t *testing.T) {
		e := newEnv(t, options{queue: container.Bag{}, handlers: []flam.IJobHandler{nil}})
		_, err := e.queues(t).Get("main")
		testutil.Error(t, errors.Unwrap(err), jobs.ErrNilHandler, "unable to create job queue: nil job handler",
			map[string]any{"id": "main"})
	})

	t.Run("should refuse two handlers of a kind", func(t *testing.T) {
		h := &handler{kind: "kind"}
		e := newEnv(t, options{queue: container.Bag{}, handlers: []flam.IJobHandler{h, h}})
		_, err := e.queues(t).Get("main")
		testutil.Error(t, errors.Unwrap(err), jobs.ErrDuplicateKind,
			"unable to create job queue: duplicate job handler kind", map[string]any{"id": "main", "kind": "kind"})
	})

	t.Run("should fail with an unknown connection", func(t *testing.T) {
		e := newEnv(t, options{queue: container.Bag{database.ConfigFieldConnection: "missing"}})
		_, err := e.queues(t).Get("main")
		if !errors.Is(err, factory.ErrUnknownID) {
			t.Fatalf("Get() = %v, want ErrUnknownID", err)
		}
		assertCause(t, errors.Unwrap(err), database.ErrConnection, map[string]any{"id": "main", "connection": "missing"})
	})

	t.Run("should fail without the database bundle", func(t *testing.T) {
		e := newEnv(t, options{queue: container.Bag{}, bundles: []flam.IBundle{config.NewBundle(), jobs.NewBundle(), queues.NewBundle()}})
		_, err := e.queues(t).Get("main")
		testutil.Error(t, errors.Unwrap(err), database.ErrConnection, "unable to create job queue: unable to get job queue connection: "+
			"no database connection factory, register the database bundle", map[string]any{"id": "main", "connection": "main"})
	})

	t.Run("should fail with an unknown broker", func(t *testing.T) {
		e := newEnv(t, options{queue: container.Bag{database.ConfigFieldBroker: "missing"}})
		_, err := e.queues(t).Get("main")
		if !errors.Is(err, factory.ErrUnknownID) {
			t.Fatalf("Get() = %v, want ErrUnknownID", err)
		}
		assertCause(t, errors.Unwrap(err), database.ErrBroker, map[string]any{"id": "main", "broker": "missing"})
	})

	t.Run("should fail without the broker bundle", func(t *testing.T) {
		e := newEnv(t, options{queue: container.Bag{database.ConfigFieldBroker: "events"}, bundles: []flam.IBundle{
			config.NewBundle(), flamdatabase.NewBundle(), dbstandard.NewBundle(), sqlite.NewBundle(), jobs.NewBundle(), queues.NewBundle(),
		}})
		_, err := e.queues(t).Get("main")
		testutil.Error(t, errors.Unwrap(err), database.ErrBroker, "unable to create job queue: unable to get job queue wakeup broker: "+
			"no broker factory, register the broker bundle", map[string]any{"id": "main", "broker": "events"})
	})

	t.Run("should fail when the table cannot be migrated", func(t *testing.T) {
		e := newEnv(t, options{queue: container.Bag{}})
		testutil.NoError(t, e.conn.Exec("CREATE VIEW flam_jobs AS SELECT 1 AS id").Error)
		_, err := e.queues(t).Get("main")
		assertCause(t, errors.Unwrap(err), database.ErrMigrate, map[string]any{"id": "main", "connection": "main"})
	})

	t.Run("should not migrate the table when told not to", func(t *testing.T) {
		e := newEnv(t, options{queue: container.Bag{database.ConfigFieldMigrate: false}})
		_, err := e.queue(t).Enqueue(context.Background(), "kind", nil)
		assertCause(t, err, jobs.ErrEnqueue, map[string]any{"id": "main", "kind": "kind"})
	})
}

func Test_Creator_Locking(t *testing.T) {
	t.Run("should claim with skip locked automatically on the servers supporting it", func(t *testing.T) {
		for _, tc := range []struct {
			name    string
			dialect string
			version string // answered to SELECT VERSION(), which fails when ""
			want    bool
		}{
			{"postgres", "postgres", "", true},
			{"mysql 8.0.36", "mysql", "8.0.36", true},
			{"mysql 8.0.1", "mysql", "8.0.1", true},
			{"mysql 8.0.0", "mysql", "8.0.0", false},
			{"mysql 5.7", "mysql", "5.7.44-log", false},
			{"mysql 9", "mysql", "9.1.0", true},
			{"mariadb 10.5", "mysql", "10.5.23-MariaDB", false},
			{"mariadb 10.6", "mysql", "10.6.12-MariaDB-1:10.6.12+maria~ubu2004", true},
			{"mariadb 11", "mysql", "11.4.2-MariaDB-log", true},
			{"mariadb of the replication prefix", "mysql", "5.5.5-10.11.6-MariaDB", true},
			{"unparsable mysql version", "mysql", "unknown", false},
			{"unreadable mysql version", "mysql", "", false},
			{"sqlite", "sqlite", "", false},
		} {
			t.Run(tc.name, func(t *testing.T) {
				h, ch := recorder("mail", nil)
				e := newNamedEnv(t, tc.dialect, h)
				if tc.version != "" {
					err := e.conn.Gorm().Callback().Row().Before("gorm:row").Register("version", func(db *gorm.DB) {
						if strings.Contains(db.Statement.SQL.String(), "VERSION()") {
							db.Statement.SQL.Reset()
							db.Statement.SQL.WriteString("SELECT '" + tc.version + "'")
						}
					})
					testutil.NoError(t, err)
				}
				var locked atomic.Bool
				inject(t, e.conn, "query", "locking", func(db *gorm.DB) {
					if _, ok := db.Statement.Clauses["FOR"]; ok {
						locked.Store(true)
					}
				})
				q := e.queue(t)
				done := run(t, q.Worker())
				id := enqueue(t, q, "mail", nil)
				testutil.Equal(t, "id", receive(t, ch).id, id)
				eventually(t, "done", e.state(t, id, database.StateDone))
				stop(t, q.Worker(), done)
				testutil.Equal(t, "locked", locked.Load(), tc.want)
			})
		}
	})
}

// namedDriver is the driver of the dialects of namedCreator.
const namedDriver = "test.named"

// namedDialector is the SQLite dialector answering the name of another
// dialect, so that a queue takes its connection for one of that dialect.
type namedDialector struct {
	gorm.Dialector

	name string
}

func (d namedDialector) Name() string {
	return d.name
}

// namedCreator is the flam.IDatabaseDialectCreator of the namedDialector
// of the SQLite file of its "path" field, answering the name of its "name"
// field.
type namedCreator struct{}

func (namedCreator) Accept(bag flam.IBag) bool {
	return bag.String(factory.ConfigFieldDriver) == namedDriver
}

func (namedCreator) Create(bag flam.IBag) (flam.IDatabaseDialect, error) {
	dsn := bag.String("path") + "?_busy_timeout=10000&_journal_mode=WAL"
	name := bag.String("name")
	return flamdatabase.NewDialect(bag.String(factory.ConfigFieldId), func() gorm.Dialector {
		return namedDialector{Dialector: gormsqlite.Open(dsn), name: name}
	})
}

// newNamedEnv returns the env of the queue "main" of the handler, whose
// connection answers the name of the dialect.
func newNamedEnv(t *testing.T, dialect string, h flam.IJobHandler) *env {
	t.Helper()
	return newEnv(t, options{
		queue:    container.Bag{},
		handlers: []flam.IJobHandler{h},
		values: map[string]any{
			flamdatabase.DialectConfigPath + ".main": container.Bag{
				factory.ConfigFieldDriver: namedDriver,
				"path":                    filepath.Join(t.TempDir(), "app.db"),
				"name":                    dialect,
			},
		},
		setups: []func(a *testutil.App){func(a *testutil.App) {
			testutil.NoError(t, a.Provide(func() flam.IDatabaseDialectCreator { return namedCreator{} },
				dig.Group(flamdatabase.DialectCreatorGroup)))
		}},
	})
}
