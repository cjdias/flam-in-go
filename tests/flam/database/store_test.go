package database

import (
	"context"
	"database/sql"
	"errors"
	"path/filepath"
	"testing"
	"time"

	gormsqlite "gorm.io/driver/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"

	"github.com/cjdias/flam-in-go/pkg/flam"
	"github.com/cjdias/flam-in-go/pkg/flam/database"
	"github.com/cjdias/flam-in-go/tests/flam/testutil"
)

// storeNow is the time of the clock of the stores of the tests.
var storeNow = time.Date(2026, 12, 2, 10, 30, 0, 0, time.UTC)

// newStore returns the store over the connection of the id over a new
// SQLite database, along with its publisher.
func newStore(t *testing.T, id string) (flam.IDatabaseStore, *recordPublisher) {
	t.Helper()
	publisher := &recordPublisher{}
	s, err := database.NewStore(newConnectionOf(t, id), testutil.NewClock(storeNow), publisher)
	testutil.NoError(t, err)
	return s, publisher
}

// storeNames returns the names of the items of the store, read in the context.
func storeNames(t *testing.T, s flam.IDatabaseStore, ctx context.Context) []string {
	t.Helper()
	var items []item
	testutil.NoError(t, s.DB(ctx).Order("id").Find(&items).Error)
	got := []string{}
	for _, i := range items {
		got = append(got, i.Name)
	}
	return got
}

// create stores the item of the name in the store, in the context.
func create(t *testing.T, s flam.IDatabaseStore, ctx context.Context, name string) {
	t.Helper()
	testutil.NoError(t, s.DB(ctx).Create(&item{Name: name}).Error)
}

func Test_NewStore(t *testing.T) {
	t.Run("should fail with a nil connection", func(t *testing.T) {
		for _, tc := range []struct {
			name string
			conn flam.IDatabaseConnection
		}{
			{name: "nil", conn: nil},
			{name: "typed nil", conn: (*nilConnection)(nil)},
		} {
			t.Run(tc.name, func(t *testing.T) {
				s, err := database.NewStore(tc.conn, testutil.NewClock(storeNow), nil)
				testutil.Equal(t, "store", s, flam.IDatabaseStore(nil))
				testutil.Error(t, err, database.ErrNilConnection, "unable to create database store: nil database connection",
					map[string]any{database.ErrorFieldID: ""})
			})
		}
	})

	t.Run("should fail with a nil clock", func(t *testing.T) {
		for _, tc := range []struct {
			name  string
			clock flam.IClock
		}{
			{name: "nil", clock: nil},
			{name: "typed nil", clock: (*testutil.Clock)(nil)},
		} {
			t.Run(tc.name, func(t *testing.T) {
				s, err := database.NewStore(newConnectionOf(t, "main"), tc.clock, nil)
				testutil.Equal(t, "store", s, flam.IDatabaseStore(nil))
				testutil.Error(t, err, database.ErrNilClock, "unable to create database store: nil clock",
					map[string]any{database.ErrorFieldID: "main"})
			})
		}
	})

	t.Run("should answer its connection and the time of its clock", func(t *testing.T) {
		conn := newConnectionOf(t, "main")
		clock := testutil.NewClock(storeNow)
		s, err := database.NewStore(conn, clock, nil)
		testutil.NoError(t, err)

		testutil.Equal(t, "Connection()", s.Connection() == conn, true)
		testutil.Equal(t, "Now()", s.Now(), storeNow)
		clock.Advance(time.Hour)
		testutil.Equal(t, "Now() later", s.Now(), storeNow.Add(time.Hour))
	})
}

func Test_Store_DB(t *testing.T) {
	t.Run("should time the statements by the clock", func(t *testing.T) {
		s, _ := newStore(t, "main")
		i := item{Name: "a"}
		testutil.NoError(t, s.DB(context.Background()).Create(&i).Error)

		testutil.Equal(t, "CreatedAt", i.CreatedAt, storeNow)
		testutil.Equal(t, "UpdatedAt", i.UpdatedAt, storeNow)
	})

	t.Run("should publish the events with the publisher of the store", func(t *testing.T) {
		s, publisher := newStore(t, "main")
		create(t, s, context.Background(), "a")

		testutil.Equal(t, "published", len(publisher.channels) > 0, true)
	})

	t.Run("should publish the events with the publisher of the connection of the context", func(t *testing.T) {
		s, publisher := newStore(t, "main")
		own := &recordPublisher{}
		ctx := database.WithContext(context.Background(), s.Connection().WithPublisher(own))
		create(t, s, ctx, "a")

		testutil.Equal(t, "store published", len(publisher.channels), 0)
		testutil.Equal(t, "connection published", len(own.channels) > 0, true)
	})

	t.Run("should publish no event without a publisher", func(t *testing.T) {
		for _, tc := range []struct {
			name      string
			publisher flam.IPubSub[string, flam.RecordEvent]
		}{
			{name: "nil", publisher: nil},
			{name: "typed nil", publisher: (*recordPublisher)(nil)},
		} {
			t.Run(tc.name, func(t *testing.T) {
				s, err := database.NewStore(newConnectionOf(t, "main"), testutil.NewClock(storeNow), tc.publisher)
				testutil.NoError(t, err)
				testutil.NotPanics(t, "create", func() { create(t, s, context.Background(), "a") })
			})
		}
	})

	t.Run("should run the statements with the context", func(t *testing.T) {
		s, _ := newStore(t, "main")
		ctx, cancel := context.WithCancel(context.Background())
		cancel()

		err := s.DB(ctx).Create(&item{Name: "a"}).Error
		testutil.Equal(t, "canceled", errors.Is(err, context.Canceled), true)
	})

	t.Run("should run on the connection of its own id alone", func(t *testing.T) {
		s, _ := newStore(t, "main")
		ctx := database.WithContext(context.Background(), newConnectionOf(t, "audit"))
		create(t, s, ctx, "a")

		testutil.Equal(t, "names", storeNames(t, s, context.Background()), []string{"a"})
	})
}

func Test_Store_Transaction(t *testing.T) {
	failure := errors.New("failure")

	t.Run("should commit when the function succeeds", func(t *testing.T) {
		s, _ := newStore(t, "main")
		err := s.Transaction(context.Background(), func(ctx context.Context) error {
			create(t, s, ctx, "a")
			return nil
		})

		testutil.NoError(t, err)
		testutil.Equal(t, "names", storeNames(t, s, context.Background()), []string{"a"})
	})

	t.Run("should roll back when the function fails", func(t *testing.T) {
		s, _ := newStore(t, "main")
		err := s.Transaction(context.Background(), func(ctx context.Context) error {
			create(t, s, ctx, "a")
			return failure
		})

		testutil.Equal(t, "error", err, failure)
		testutil.Equal(t, "names", storeNames(t, s, context.Background()), []string{})
	})

	t.Run("should roll back when the function panics", func(t *testing.T) {
		s, _ := newStore(t, "main")
		testutil.Panics(t, "Transaction()", func() {
			_ = s.Transaction(context.Background(), func(ctx context.Context) error {
				create(t, s, ctx, "a")
				panic("boom")
			})
		})

		testutil.Equal(t, "names", storeNames(t, s, context.Background()), []string{})
	})

	t.Run("should give the function the context carrying the transaction", func(t *testing.T) {
		s, _ := newStore(t, "main")
		testutil.Equal(t, "outside", s.IsTransaction(context.Background()), false)
		testutil.NoError(t, s.Transaction(context.Background(), func(ctx context.Context) error {
			testutil.Equal(t, "inside", s.IsTransaction(ctx), true)
			conn, ok := database.FromContext(ctx, "main")
			testutil.Equal(t, "carried", ok, true)
			testutil.Equal(t, "id", conn.Id(), "main")
			return nil
		}))
	})

	t.Run("should keep the values of the context", func(t *testing.T) {
		type key struct{}
		s, _ := newStore(t, "main")
		testutil.NoError(t, s.Transaction(context.WithValue(context.Background(), key{}, "value"), func(ctx context.Context) error {
			testutil.Equal(t, "Value()", ctx.Value(key{}), any("value"))
			return nil
		}))
	})

	t.Run("should roll back the savepoint of a failing nested transaction alone", func(t *testing.T) {
		s, _ := newStore(t, "main")
		testutil.NoError(t, s.Transaction(context.Background(), func(ctx context.Context) error {
			create(t, s, ctx, "outer")
			err := s.Transaction(ctx, func(ctx context.Context) error {
				create(t, s, ctx, "inner")
				return failure
			})
			testutil.Equal(t, "inner error", err, failure)
			testutil.Equal(t, "names inside", storeNames(t, s, ctx), []string{"outer"})
			return nil
		}))

		testutil.Equal(t, "names", storeNames(t, s, context.Background()), []string{"outer"})
	})

	t.Run("should roll back a committed nested transaction with its outer one", func(t *testing.T) {
		s, _ := newStore(t, "main")
		err := s.Transaction(context.Background(), func(ctx context.Context) error {
			testutil.NoError(t, s.Transaction(ctx, func(ctx context.Context) error {
				create(t, s, ctx, "inner")
				return nil
			}))
			return failure
		})

		testutil.Equal(t, "error", err, failure)
		testutil.Equal(t, "names", storeNames(t, s, context.Background()), []string{})
	})

	t.Run("should join the transaction with every store of the connection id", func(t *testing.T) {
		s, _ := newStore(t, "main")
		other, err := database.NewStore(s.Connection(), testutil.NewClock(storeNow), nil)
		testutil.NoError(t, err)

		err = s.Transaction(context.Background(), func(ctx context.Context) error {
			create(t, other, ctx, "a")
			testutil.Equal(t, "other inside", other.IsTransaction(ctx), true)
			return failure
		})

		testutil.Equal(t, "error", err, failure)
		testutil.Equal(t, "names", storeNames(t, s, context.Background()), []string{})
	})

	t.Run("should leave the stores of other connection ids out of the transaction", func(t *testing.T) {
		main, _ := newStore(t, "main")
		audit, _ := newStore(t, "audit")

		err := main.Transaction(context.Background(), func(ctx context.Context) error {
			testutil.Equal(t, "audit inside", audit.IsTransaction(ctx), false)
			create(t, main, ctx, "main")
			create(t, audit, ctx, "audit")
			return failure
		})

		testutil.Equal(t, "error", err, failure)
		testutil.Equal(t, "main", storeNames(t, main, context.Background()), []string{})
		testutil.Equal(t, "audit", storeNames(t, audit, context.Background()), []string{"audit"})
	})

	t.Run("should keep the transaction of a connection id through one of another", func(t *testing.T) {
		main, _ := newStore(t, "main")
		audit, _ := newStore(t, "audit")

		err := main.Transaction(context.Background(), func(ctx context.Context) error {
			return audit.Transaction(ctx, func(ctx context.Context) error {
				testutil.Equal(t, "main inside", main.IsTransaction(ctx), true)
				testutil.Equal(t, "audit inside", audit.IsTransaction(ctx), true)
				create(t, main, ctx, "main")
				create(t, audit, ctx, "audit")
				return failure
			})
		})

		testutil.Equal(t, "error", err, failure)
		testutil.Equal(t, "main", storeNames(t, main, context.Background()), []string{})
		testutil.Equal(t, "audit", storeNames(t, audit, context.Background()), []string{})
	})

	t.Run("should leave the transaction with a detached context", func(t *testing.T) {
		s, _ := newStore(t, "main")
		testutil.NoError(t, s.Transaction(context.Background(), func(ctx context.Context) error {
			testutil.Equal(t, "detached", s.IsTransaction(database.DetachContext(ctx)), false)
			return nil
		}))
	})
}

func Test_Store_IsTransaction(t *testing.T) {
	t.Run("should tell no transaction for a connection carried outside one", func(t *testing.T) {
		s, _ := newStore(t, "main")
		ctx := database.WithContext(context.Background(), s.Connection().WithPublisher(&recordPublisher{}))

		testutil.Equal(t, "IsTransaction()", s.IsTransaction(ctx), false)
	})

	t.Run("should tell a transaction for one opened elsewhere", func(t *testing.T) {
		s, _ := newStore(t, "main")
		testutil.NoError(t, s.Connection().Transaction(func(tx *gorm.DB) error {
			ctx := database.WithContext(context.Background(), s.Connection().WithConnection(tx))
			testutil.Equal(t, "IsTransaction()", s.IsTransaction(ctx), true)
			return nil
		}))
	})
}

func Test_Store_Snapshot(t *testing.T) {
	failure := errors.New("failure")

	t.Run("should run the function in a plain transaction on SQLite", func(t *testing.T) {
		s, pool := newNamedStore(t, "sqlite")
		err := s.Snapshot(context.Background(), func(ctx context.Context) error {
			testutil.Equal(t, "inside", s.IsTransaction(ctx), true)
			create(t, s, ctx, "a")
			return failure
		})

		testutil.Equal(t, "error", err, failure)
		testutil.Equal(t, "options", pool.options, []*sql.TxOptions{nil})
		testutil.Equal(t, "names", storeNames(t, s, context.Background()), []string{})
	})

	t.Run("should run the function in a read only repeatable read transaction", func(t *testing.T) {
		for _, dialect := range []string{"postgres", "mysql"} {
			s, pool := newNamedStore(t, dialect)
			testutil.NoError(t, s.Snapshot(context.Background(), func(ctx context.Context) error {
				testutil.Equal(t, dialect+" inside", s.IsTransaction(ctx), true)
				return nil
			}))

			testutil.Equal(t, dialect+" options", pool.options,
				[]*sql.TxOptions{{Isolation: sql.LevelRepeatableRead, ReadOnly: true}})
		}
	})

	t.Run("should run in a savepoint of the transaction of the context", func(t *testing.T) {
		s, pool := newNamedStore(t, "postgres")
		testutil.NoError(t, s.Transaction(context.Background(), func(ctx context.Context) error {
			create(t, s, ctx, "a")
			return s.Snapshot(ctx, func(ctx context.Context) error {
				testutil.Equal(t, "seen", storeNames(t, s, ctx), []string{"a"})
				return nil
			})
		}))

		testutil.Equal(t, "options", pool.options, []*sql.TxOptions{nil})
	})
}

// nilConnection is a flam.IDatabaseConnection for its typed nil.
type nilConnection struct {
	flam.IDatabaseConnection
}

// namedDialector is the SQLite dialector answering the name of another
// dialect, so that a store takes its connection for one of that dialect.
type namedDialector struct {
	gorm.Dialector

	name string
}

func (d namedDialector) Name() string {
	return d.name
}

func (d namedDialector) SavePoint(tx *gorm.DB, name string) error {
	return d.Dialector.(gorm.SavePointerDialectorInterface).SavePoint(tx, name)
}

func (d namedDialector) RollbackTo(tx *gorm.DB, name string) error {
	return d.Dialector.(gorm.SavePointerDialectorInterface).RollbackTo(tx, name)
}

// recordPool is the pool of a gorm database recording the options of the
// transactions it begins.
type recordPool struct {
	*sql.DB

	options []*sql.TxOptions
}

func (p *recordPool) BeginTx(ctx context.Context, options *sql.TxOptions) (*sql.Tx, error) {
	p.options = append(p.options, options)
	return p.DB.BeginTx(ctx, nil)
}

// newNamedStore returns the store over a new SQLite database of a
// dialector of the name, along with the pool recording its transactions.
func newNamedStore(t *testing.T, name string) (flam.IDatabaseStore, *recordPool) {
	t.Helper()
	dialector := namedDialector{Dialector: gormsqlite.Open(filepath.Join(t.TempDir(), "test.db")), name: name}
	db, err := gorm.Open(dialector, &gorm.Config{Logger: logger.Discard})
	testutil.NoError(t, err)
	testutil.NoError(t, db.AutoMigrate(&item{}))
	pool := &recordPool{DB: db.ConnPool.(*sql.DB)}
	t.Cleanup(func() { _ = pool.Close() })
	db.ConnPool = pool
	db.Statement.ConnPool = pool

	conn, err := database.NewConnection("main", db)
	testutil.NoError(t, err)
	s, err := database.NewStore(conn, testutil.NewClock(storeNow), nil)
	testutil.NoError(t, err)
	return s, pool
}
