package migration

import (
	"database/sql"
	"errors"
	"fmt"
	"hash/fnv"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/mattn/go-sqlite3"
	gormsqlite "gorm.io/driver/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
	"gorm.io/plugin/dbresolver"

	"github.com/cjdias/flam-in-go/pkg/flam"
	"github.com/cjdias/flam-in-go/pkg/flam/database"
	"github.com/cjdias/flam-in-go/pkg/flam/migration"
	"github.com/cjdias/flam-in-go/tests/flam/testutil"
)

// lockDrivers counts the SQLite drivers registered by newLockConnection,
// each of a name of its own.
var lockDrivers atomic.Int64

// locks are the advisory lock functions of a SQLite driver, standing for
// those of PostgreSQL and MySQL: they record their calls and hold a lock
// per key, blocking until it is released, unless told to fail.
type locks struct {
	mu      sync.Mutex
	calls   []string
	held    map[string]chan struct{}
	fail    error // fails the lock functions
	refuse  bool  // makes GET_LOCK return 0, as once its timeout elapses
	null    bool  // makes GET_LOCK return NULL, as on an error
	release error // fails the unlock functions
}

// take records the call and takes the lock of the key.
func (l *locks) take(call string, key string) error {
	l.mu.Lock()
	l.calls = append(l.calls, call)
	if l.fail != nil {
		l.mu.Unlock()
		return l.fail
	}
	if l.held == nil {
		l.held = map[string]chan struct{}{}
	}
	ch, ok := l.held[key]
	if !ok {
		ch = make(chan struct{}, 1)
		l.held[key] = ch
	}
	l.mu.Unlock()
	ch <- struct{}{}
	return nil
}

// give records the call and releases the lock of the key.
func (l *locks) give(call string, key string) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.calls = append(l.calls, call)
	if l.release != nil {
		return l.release
	}
	<-l.held[key]
	return nil
}

// recorded returns the calls.
func (l *locks) recorded() []string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return append([]string(nil), l.calls...)
}

// namedDialector is the SQLite dialector answering the name of another
// dialect, so that a migrator takes its connection for one of that
// dialect.
type namedDialector struct {
	gorm.Dialector

	name string
}

func (d namedDialector) Name() string {
	return d.name
}

// newLockConnection returns the connection "main", over a new SQLite file
// opened with a driver of the lock functions, whose dialector answers the
// name, closed at the end of the test.
func newLockConnection(t *testing.T, name string, l *locks) flam.IDatabaseConnection {
	t.Helper()
	driverName := fmt.Sprintf("sqlite3_flam_migration_lock_%d", lockDrivers.Add(1))
	sql.Register(driverName, &sqlite3.SQLiteDriver{ConnectHook: func(c *sqlite3.SQLiteConn) error {
		for fn, impl := range map[string]any{
			"pg_advisory_lock": func(key int64) (int64, error) {
				return 0, l.take(fmt.Sprintf("pg_advisory_lock(%d)", key), fmt.Sprint(key))
			},
			"pg_advisory_unlock": func(key int64) (int64, error) {
				return 1, l.give(fmt.Sprintf("pg_advisory_unlock(%d)", key), fmt.Sprint(key))
			},
			"get_lock": func(key string, timeout int64) (any, error) {
				if l.refuse || l.null {
					l.mu.Lock()
					l.calls = append(l.calls, fmt.Sprintf("GET_LOCK(%s, %d)", key, timeout))
					l.mu.Unlock()
					if l.null {
						return nil, nil
					}
					return int64(0), nil
				}
				return int64(1), l.take(fmt.Sprintf("GET_LOCK(%s, %d)", key, timeout), key)
			},
			"release_lock": func(key string) (int64, error) {
				return 1, l.give(fmt.Sprintf("RELEASE_LOCK(%s)", key), key)
			},
		} {
			if err := c.RegisterFunc(fn, impl, false); err != nil {
				return err
			}
		}
		return nil
	}})

	dsn := filepath.Join(t.TempDir(), "test.db") + "?_busy_timeout=10000&_journal_mode=WAL"
	dialector := namedDialector{Dialector: gormsqlite.New(gormsqlite.Config{DriverName: driverName, DSN: dsn}), name: name}
	db, err := gorm.Open(dialector, &gorm.Config{Logger: logger.Discard})
	testutil.NoError(t, err)
	conn, err := database.NewConnection("main", db)
	testutil.NoError(t, err)
	t.Cleanup(func() {
		if pool, err := db.DB(); err == nil {
			_ = pool.Close()
		}
	})
	return conn
}

// fileConnection returns the connection "main" over the SQLite file of
// the connection string, closed at the end of the test.
func fileConnection(t *testing.T, dsn string) flam.IDatabaseConnection {
	t.Helper()
	db, err := gorm.Open(gormsqlite.Open(dsn), &gorm.Config{Logger: logger.Discard})
	testutil.NoError(t, err)
	conn, err := database.NewConnection("main", db)
	testutil.NoError(t, err)
	t.Cleanup(func() {
		if pool, err := db.DB(); err == nil {
			_ = pool.Close()
		}
	})
	return conn
}

// lockKey returns the key of the advisory lock of the group.
func lockKey(group string) uint64 {
	h := fnv.New64a()
	_, _ = h.Write([]byte("flam.migration." + group))
	return h.Sum64()
}

// poolConnection is a connection whose pool cannot be taken.
type poolConnection struct {
	flam.IDatabaseConnection

	err error
}

func (c *poolConnection) DB() (*sql.DB, error) {
	return nil, c.err
}

// replicaConnection returns the connection "main" over the SQLite file of
// the path, reading from a read replica over another, empty, file, as one
// lagging behind it.
func replicaConnection(t *testing.T, path string) flam.IDatabaseConnection {
	t.Helper()
	db, err := gorm.Open(gormsqlite.Open(path), &gorm.Config{Logger: logger.Discard})
	testutil.NoError(t, err)
	replica := filepath.Join(t.TempDir(), "replica.db")
	testutil.NoError(t, db.Use(dbresolver.Register(dbresolver.Config{Replicas: []gorm.Dialector{gormsqlite.Open(replica)}})))
	conn, err := database.NewConnection("main", db)
	testutil.NoError(t, err)
	t.Cleanup(func() { _ = conn.(interface{ Close() error }).Close() })
	return conn
}

func Test_Migrator_Replica(t *testing.T) {
	t.Run("should read the records from the write sources", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "test.db")
		m := newMigrator(t, replicaConnection(t, path), nil, table("1"), table("2"))
		infos, err := m.UpAll()
		testutil.NoError(t, err)
		testutil.Equal(t, "UpAll()", ids(infos), []string{"1", "2"})

		other := newMigrator(t, replicaConnection(t, path), nil, table("1"), table("2"))
		testutil.Equal(t, "CanUp()", other.CanUp(), false)
		testutil.Equal(t, "CanDown()", other.CanDown(), true)
		infos, err = other.UpAll()
		testutil.NoError(t, err)
		testutil.Equal(t, "UpAll() again", ids(infos), []string{})
		infos, err = other.DownAll()
		testutil.NoError(t, err)
		testutil.Equal(t, "DownAll()", ids(infos), []string{"2", "1"})
		infos, err = m.DownAll()
		testutil.NoError(t, err)
		testutil.Equal(t, "DownAll() again", ids(infos), []string{})
	})
}

func Test_Migrator_Lock(t *testing.T) {
	key := lockKey("main")
	pg := []string{fmt.Sprintf("pg_advisory_lock(%d)", int64(key)), fmt.Sprintf("pg_advisory_unlock(%d)", int64(key))} //nolint:gosec // as the migrator
	name := fmt.Sprintf("flam.migration.%016x", key)
	my := []string{fmt.Sprintf("GET_LOCK(%s, 60)", name), fmt.Sprintf("RELEASE_LOCK(%s)", name)}

	t.Run("should hold the advisory lock of the group while applying and reverting", func(t *testing.T) {
		for _, c := range []struct {
			name    string
			dialect string
			calls   []string
		}{
			{"postgres", "postgres", pg},
			{"mysql", "mysql", my},
		} {
			t.Run(c.name, func(t *testing.T) {
				l := &locks{}
				m := newMigrator(t, newLockConnection(t, c.dialect, l), nil, table("1"), table("2"))
				_, err := m.Up()
				testutil.NoError(t, err)
				_, err = m.UpAll()
				testutil.NoError(t, err)
				_, err = m.Down()
				testutil.NoError(t, err)
				_, err = m.DownAll()
				testutil.NoError(t, err)
				_, err = m.List()
				testutil.NoError(t, err)
				m.CanUp()
				m.CanDown()

				want := []string{}
				for range 4 {
					want = append(want, c.calls...)
				}
				testutil.Equal(t, "calls", l.recorded(), want)
			})
		}
	})

	t.Run("should take no lock on SQLite", func(t *testing.T) {
		l := &locks{}
		m := newMigrator(t, newLockConnection(t, "sqlite", l), nil, table("1"))
		_, err := m.UpAll()
		testutil.NoError(t, err)
		testutil.Equal(t, "calls", l.recorded(), []string(nil))
	})

	t.Run("should apply each migration once when migrators of the group run at once", func(t *testing.T) {
		l := &locks{}
		conn := newLockConnection(t, "postgres", l)
		first := newMigrator(t, conn, nil, table("1"), table("2"))
		second := newMigrator(t, conn, nil, table("1"), table("2"))

		var wg sync.WaitGroup
		results := make([][]flam.MigrationInfo, 2)
		errs := make([]error, 2)
		for i, m := range []flam.IMigrator{first, second} {
			wg.Go(func() { results[i], errs[i] = m.UpAll() })
		}
		wg.Wait()

		testutil.NoError(t, errs[0])
		testutil.NoError(t, errs[1])
		testutil.Equal(t, "applied", len(results[0])+len(results[1]), 2)
	})

	t.Run("should apply each migration once when migrators of the group on SQLite run at once", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "test.db") + "?_busy_timeout=10000&_journal_mode=WAL"
		entered, release := make(chan struct{}), make(chan struct{})
		var ups atomic.Int64
		slow := migration.NewMigration("1", "table 1", "main", nil,
			func(c flam.IDatabaseConnection) error {
				if ups.Add(1) == 1 {
					close(entered)
					<-release
				}
				return c.Exec("CREATE TABLE t1 (id INTEGER)").Error
			}, nil)
		firstConn, secondConn := fileConnection(t, path), fileConnection(t, path)
		first := newMigrator(t, firstConn, nil, slow)
		second := newMigrator(t, secondConn, nil, slow)
		read := make(chan struct{}, 1)
		err := secondConn.Gorm().Callback().Query().After("gorm:query").Register("read", func(db *gorm.DB) {
			if db.Statement.Table == migration.RecordTable {
				select {
				case read <- struct{}{}:
				default:
				}
			}
		})
		testutil.NoError(t, err)

		type result struct {
			info *flam.MigrationInfo
			err  error
		}
		firstDone, secondDone := make(chan result, 1), make(chan result, 1)
		go func() { info, err := first.Up(); firstDone <- result{info, err} }()
		<-entered // the first migrator holds the write lock, its migration pending still
		go func() { info, err := second.Up(); secondDone <- result{info, err} }()
		<-read // the second migrator found the migration pending
		close(release)

		got := []result{<-firstDone, <-secondDone}
		for i, r := range got {
			testutil.NoError(t, r.err)
			testutil.Equal(t, fmt.Sprintf("Id() of %d", i), r.info.Id, "1")
			testutil.Equal(t, fmt.Sprintf("InstalledAt of %d", i), r.info.InstalledAt.Equal(ts), true)
		}
		testutil.Equal(t, "ups", ups.Load(), int64(1))
		testutil.Equal(t, "CanUp()", second.CanUp(), false)
	})

	t.Run("should fail when the lock cannot be taken", func(t *testing.T) {
		failure := errors.New("failure")
		for _, c := range []struct {
			name    string
			dialect string
			setup   func(t *testing.T, l *locks, conn flam.IDatabaseConnection, m flam.IMigrator) flam.IMigrator
			cause   string
		}{
			{"failing lock", "postgres", func(_ *testing.T, l *locks, _ flam.IDatabaseConnection, m flam.IMigrator) flam.IMigrator {
				l.fail = failure
				return m
			}, "failure"},
			{"refused lock", "mysql", func(_ *testing.T, l *locks, _ flam.IDatabaseConnection, m flam.IMigrator) flam.IMigrator {
				l.null = true
				return m
			}, "lock not granted"},
			{"no pool", "postgres", func(t *testing.T, _ *locks, conn flam.IDatabaseConnection, _ flam.IMigrator) flam.IMigrator {
				return newMigrator(t, &poolConnection{IDatabaseConnection: conn, err: failure}, nil, table("1"))
			}, "failure"},
			{"closed pool", "mysql", func(t *testing.T, _ *locks, conn flam.IDatabaseConnection, m flam.IMigrator) flam.IMigrator {
				closePool(t, conn)
				return m
			}, "sql: database is closed"},
		} {
			t.Run(c.name, func(t *testing.T) {
				l := &locks{}
				conn := newLockConnection(t, c.dialect, l)
				m := newMigrator(t, conn, nil, table("1"))
				_, err := m.Up()
				testutil.NoError(t, err)
				m = c.setup(t, l, conn, m)

				ctx := map[string]any{"id": "mig", "group": "main"}
				up := "unable to apply migrations: unable to lock the migrations: " + c.cause
				down := "unable to revert migrations: unable to lock the migrations: " + c.cause
				_, err = m.Up()
				testutil.Error(t, err, migration.ErrLock, up, ctx)
				_, err = m.UpAll()
				testutil.Error(t, err, migration.ErrLock, up, ctx)
				_, err = m.Down()
				testutil.Error(t, err, migration.ErrLock, down, ctx)
				_, err = m.DownAll()
				testutil.Error(t, err, migration.ErrLock, down, ctx)
			})
		}
	})

	t.Run("should fail once the lock timeout elapses", func(t *testing.T) {
		l := &locks{refuse: true}
		conn := newLockConnection(t, "mysql", l)
		m := newMigrator(t, conn, nil, table("1"))

		ctx := map[string]any{"id": "mig", "group": "main", "timeout": time.Minute}
		up := "unable to apply migrations: unable to lock the migrations: migration lock wait timed out"
		down := "unable to revert migrations: unable to lock the migrations: migration lock wait timed out"
		_, err := m.Up()
		testutil.Error(t, err, migration.ErrLockTimeout, up, ctx)
		testutil.Error(t, err, migration.ErrLock, up, ctx)
		_, err = m.UpAll()
		testutil.Error(t, err, migration.ErrLockTimeout, up, ctx)
		_, err = m.Down()
		testutil.Error(t, err, migration.ErrLockTimeout, down, ctx)
		_, err = m.DownAll()
		testutil.Error(t, err, migration.ErrLockTimeout, down, ctx)
		testutil.Equal(t, "installed", m.CanUp(), true)
	})

	t.Run("should wait for the lock up to its timeout, in whole seconds on MySQL", func(t *testing.T) {
		for _, c := range []struct {
			name    string
			timeout time.Duration
			seconds int
		}{
			{"none", 0, -1},
			{"under a second", time.Millisecond, 1},
			{"whole seconds", 2 * time.Second, 2},
			{"part of a second", 2500 * time.Millisecond, 3},
		} {
			t.Run(c.name, func(t *testing.T) {
				l := &locks{}
				conn := newLockConnection(t, "mysql", l)
				m, err := migration.NewMigrator("mig", "main", []flam.IMigration{table("1")}, conn, nil, testutil.NewClock(ts), c.timeout)
				testutil.NoError(t, err)
				_, err = m.Up()
				testutil.NoError(t, err)
				testutil.Equal(t, "calls", l.recorded(), []string{
					fmt.Sprintf("GET_LOCK(%s, %d)", name, c.seconds), fmt.Sprintf("RELEASE_LOCK(%s)", name),
				})
			})
		}
	})

	t.Run("should discard the connection of a lock that cannot be released", func(t *testing.T) {
		l := &locks{release: errors.New("failure")}
		conn := newLockConnection(t, "postgres", l)
		m := newMigrator(t, conn, nil, table("1"))
		_, err := m.Up()
		testutil.NoError(t, err)
		testutil.Equal(t, "calls", l.recorded(), pg)
		testutil.Equal(t, "installed", m.CanDown(), true)
	})
}
