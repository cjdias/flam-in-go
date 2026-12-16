package migration

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"errors"
	"fmt"
	"hash/fnv"
	"slices"
	"sync"
	"time"

	"gorm.io/gorm"
	"gorm.io/plugin/dbresolver"

	"github.com/cjdias/flam-in-go/pkg/flam"
	"github.com/cjdias/flam-in-go/pkg/flam/internal/value"
)

// NewMigrator returns the [flam.IMigrator] of the id, applying the
// migrations, all of the group, to the database of the connection,
// stamping them with the clock, and reporting its progress to the logger
// adaptor, which may be nil.
//
// It orders the migrations once: every migration after the ones it depends
// on, and the migrations that do not depend on one another in id order,
// so that the order is the same on every run. It then creates, when
// missing, the table [RecordTable] in which the migrators record, by group
// and id, the migrations applied.
//
// It fails with ErrNilConnection, ErrNilClock, or ErrNilMigration when the
// connection, the clock or a migration is nil, ErrForeignGroup when a
// migration is not of the group, ErrDuplicateMigration when two
// migrations have the same id, ErrUnknownDependency when a migration
// depends on an id that is not the one of a migration of the group,
// ErrDependencyCycle when migrations depend on one another in a cycle, or
// ErrRecords when the table cannot be created.
//
// Each migration is applied or reverted in a transaction of its own, along
// with its record, so that a failing migration leaves neither its changes
// nor its record, on the databases whose schema changes are transactional.
// The records are read from the write sources of the connection, never
// from a read replica that may lag behind.
//
// A migrator serializes its own calls. On PostgreSQL and MySQL, Up, UpAll,
// Down and DownAll also hold an advisory lock of the group, taken on a
// connection of the pool of its own, with pg_advisory_lock or GET_LOCK,
// and read the records once it is taken, so that the migrators of the
// group of other processes on the same database wait for one another
// rather than apply or revert the same migrations twice: the pool must
// then allow two connections at least. They wait for the lock up to the
// lock timeout, failing with ErrLockTimeout once it elapses, a zero lock
// timeout waiting without limit, and fail with ErrLock when the lock
// cannot be taken otherwise. NewMigrator fails with ErrInvalidField, of
// the [ConfigFieldLockTimeout] field, when the lock timeout is negative.
//
// SQLite, whose writes are serialized, takes no lock: a migration is
// applied in a transaction first taking the write lock of the database,
// which the transactions of the other processes then wait for, with the
// busy timeout of the connection, such as its "_busy_timeout" parameter,
// and which reads its record again, so that a migration another process
// applied meanwhile is not applied twice, but reported as applied, with
// the install time of its record.
func NewMigrator(
	id string,
	group string,
	migrations []flam.IMigration,
	connection flam.IDatabaseConnection,
	logger flam.IMigrationLoggerAdaptor,
	clock flam.IClock,
	lockTimeout time.Duration,
) (flam.IMigrator, error) {
	switch {
	case value.IsNil(connection):
		return nil, newErrNilConnection(migratorNewMessage, id, group)
	case value.IsNil(clock):
		return nil, newErrNilClock(migratorNewMessage, id, group)
	case lockTimeout < 0:
		return nil, newErrInvalidField(migratorNewMessage, id, ConfigFieldLockTimeout)
	}

	ordered, err := migratorOrder(id, group, migrations)
	if err != nil {
		return nil, err
	}
	if err := connection.Clauses(dbresolver.Write).AutoMigrate(&record{}); err != nil {
		return nil, newErrRecords(migratorNewMessage, id, group, err)
	}

	m := &migrator{
		id:          id,
		group:       group,
		migrations:  ordered,
		connection:  connection,
		clock:       clock,
		lockTimeout: lockTimeout,
	}
	if !value.IsNil(logger) {
		m.logger = logger
	}
	return m, nil
}

// migrator is the [flam.IMigrator] returned by [NewMigrator].
type migrator struct {
	mu         sync.Mutex
	id         string
	group      string
	migrations []flam.IMigration
	connection flam.IDatabaseConnection
	logger     flam.IMigrationLoggerAdaptor
	clock      flam.IClock

	lockTimeout time.Duration // 0 waits for the lock without limit
}

func (m *migrator) Id() string {
	return m.id
}

func (m *migrator) List() ([]flam.MigrationInfo, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	installed, err := m.records(migratorListMessage)
	if err != nil {
		return nil, err
	}
	infos := make([]flam.MigrationInfo, 0, len(m.migrations))
	for _, migration := range m.migrations {
		info := m.info(migration)
		if r, ok := installed[migration.Id()]; ok {
			info.InstalledAt = new(r.InstalledAt)
		}
		infos = append(infos, info)
	}
	return infos, nil
}

func (m *migrator) CanUp() bool {
	m.mu.Lock()
	defer m.mu.Unlock()

	pending, err := m.pending(migratorListMessage)
	return err == nil && len(pending) > 0
}

func (m *migrator) CanDown() bool {
	m.mu.Lock()
	defer m.mu.Unlock()

	_, ok, err := m.last(migratorListMessage)
	return err == nil && ok
}

func (m *migrator) Up() (*flam.MigrationInfo, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	unlock, err := m.lock(migratorUpMessage)
	if err != nil {
		return nil, err
	}
	defer unlock()

	pending, err := m.pending(migratorUpMessage)
	if err != nil {
		return nil, err
	}
	if len(pending) == 0 {
		return nil, newErrNoPending(migratorUpMessage, m.id, m.group)
	}
	return m.up(pending[0])
}

func (m *migrator) UpAll() ([]flam.MigrationInfo, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	unlock, err := m.lock(migratorUpMessage)
	if err != nil {
		return nil, err
	}
	defer unlock()

	pending, err := m.pending(migratorUpMessage)
	if err != nil {
		return nil, err
	}
	infos := []flam.MigrationInfo{}
	for _, migration := range pending {
		info, err := m.up(migration)
		if err != nil {
			return infos, err
		}
		infos = append(infos, *info)
	}
	return infos, nil
}

func (m *migrator) Down() (*flam.MigrationInfo, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	unlock, err := m.lock(migratorDownMessage)
	if err != nil {
		return nil, err
	}
	defer unlock()

	return m.downLast()
}

func (m *migrator) DownAll() ([]flam.MigrationInfo, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	unlock, err := m.lock(migratorDownMessage)
	if err != nil {
		return nil, err
	}
	defer unlock()

	infos := []flam.MigrationInfo{}
	for {
		info, err := m.downLast()
		switch {
		case errors.Is(err, ErrNoInstalled):
			return infos, nil
		case err != nil:
			return infos, err
		}
		infos = append(infos, *info)
	}
}

// info returns the description of the migration, without install time.
func (m *migrator) info(
	migration flam.IMigration,
) flam.MigrationInfo {
	return flam.MigrationInfo{
		Id:          migration.Id(),
		Description: migration.Description(),
	}
}

// records returns the records of the group, by migration id.
func (m *migrator) records(
	message string,
) (map[string]record, error) {
	var rows []record
	err := m.connection.Clauses(dbresolver.Write).Where("migration_group = ?", m.group).Find(&rows).Error
	if err != nil {
		return nil, newErrRecords(message, m.id, m.group, err)
	}
	installed := make(map[string]record, len(rows))
	for _, r := range rows {
		installed[r.Id] = r
	}
	return installed, nil
}

// pending returns the migrations not applied, in order.
func (m *migrator) pending(
	message string,
) ([]flam.IMigration, error) {
	installed, err := m.records(message)
	if err != nil {
		return nil, err
	}
	var pending []flam.IMigration
	for _, migration := range m.migrations {
		if _, ok := installed[migration.Id()]; !ok {
			pending = append(pending, migration)
		}
	}
	return pending, nil
}

// last returns the record of the last migration applied in the group, and
// whether there is one.
func (m *migrator) last(
	message string,
) (record, bool, error) {
	var rows []record
	err := m.connection.Clauses(dbresolver.Write).Where("migration_group = ?", m.group).
		Order("sequence desc").Limit(1).Find(&rows).Error
	if err != nil {
		return record{}, false, newErrRecords(message, m.id, m.group, err)
	}
	if len(rows) == 0 {
		return record{}, false, nil
	}
	return rows[0], true, nil
}

// lock takes the advisory lock of the group, on PostgreSQL and MySQL, on a
// connection of the pool of its own, waiting up to the lock timeout,
// returning the function releasing it, which discards the connection when
// the release fails, ending its session and the lock with it. A
// connection failing to take the lock is discarded too, as a lock granted
// while its wait was cut would otherwise stay held by a connection back
// in the pool. It takes none on the other databases.
func (m *migrator) lock(
	message string,
) (func(), error) {
	dialect := m.connection.Name()
	if dialect != dialectPostgres && dialect != dialectMySQL {
		return func() {}, nil
	}

	pool, err := m.connection.DB()
	if err != nil {
		return nil, newErrLock(message, m.id, m.group, err)
	}
	ctx := context.Background()
	conn, err := pool.Conn(ctx)
	if err != nil {
		return nil, newErrLock(message, m.id, m.group, err)
	}
	key := migratorLockKey(m.group)
	unlockSQL, arg := "SELECT pg_advisory_unlock($1)", any(int64(key)) //nolint:gosec // a hash, its sign does not matter
	timedOut := false
	if dialect == dialectPostgres {
		lockCtx, cancel := ctx, context.CancelFunc(func() {})
		if m.lockTimeout > 0 {
			lockCtx, cancel = context.WithTimeout(ctx, m.lockTimeout)
		}
		_, err = conn.ExecContext(lockCtx, "SELECT pg_advisory_lock($1)", arg)
		timedOut = err != nil && errors.Is(lockCtx.Err(), context.DeadlineExceeded)
		cancel()
	} else {
		unlockSQL, arg = "SELECT RELEASE_LOCK(?)", fmt.Sprintf("flam.migration.%016x", key)
		var granted sql.NullInt64
		err = conn.QueryRowContext(ctx, "SELECT GET_LOCK(?, ?)", arg, migratorLockSeconds(m.lockTimeout)).Scan(&granted)
		switch {
		case err != nil:
		case granted.Valid && granted.Int64 == 0:
			timedOut = true
		case granted.Int64 != 1:
			err = errLockRefused
		}
	}
	if timedOut || err != nil {
		_ = conn.Raw(func(any) error { return driver.ErrBadConn })
		_ = conn.Close()
		if timedOut {
			return nil, newErrLockTimeout(message, m.id, m.group, m.lockTimeout)
		}
		return nil, newErrLock(message, m.id, m.group, err)
	}
	return func() {
		if _, err := conn.ExecContext(ctx, unlockSQL, arg); err != nil {
			_ = conn.Raw(func(any) error { return driver.ErrBadConn })
		}
		_ = conn.Close()
	}, nil
}

// downLast reverts the last migration applied.
func (m *migrator) downLast() (*flam.MigrationInfo, error) {
	last, ok, err := m.last(migratorDownMessage)
	switch {
	case err != nil:
		return nil, err
	case !ok:
		return nil, newErrNoInstalled(migratorDownMessage, m.id, m.group)
	}

	index := slices.IndexFunc(m.migrations, func(migration flam.IMigration) bool {
		return migration.Id() == last.Id
	})
	if index < 0 {
		return nil, newErrUnknownMigration(migratorDownMessage, m.id, m.group, last.Id)
	}
	return m.down(m.migrations[index])
}

// up applies the migration and records it, in a transaction, unless its
// record, read again in the transaction, tells that another process
// applied it meanwhile, as may happen on SQLite, where no advisory lock
// is taken: the transaction then first takes the write lock of the
// database, so that its read sees the commits of the transactions it
// waited for.
func (m *migrator) up(
	migration flam.IMigration,
) (*flam.MigrationInfo, error) {
	info := m.info(migration)
	m.logUp(info, nil, false)

	installed := m.clock.Now()
	err := m.connection.Transaction(func(tx *gorm.DB) error {
		if m.connection.Name() == dialectSQLite {
			// a write matching no row, taking the write lock of the
			// database before the transaction reads anything
			err := tx.Exec("UPDATE "+RecordTable+" SET sequence = sequence WHERE migration_group = ? AND 1 = 0", m.group).Error
			if err != nil {
				return err
			}
		}
		var applied []record
		err := tx.Where("migration_group = ? AND migration_id = ?", m.group, info.Id).Limit(1).Find(&applied).Error
		switch {
		case err != nil:
			return err
		case len(applied) > 0:
			installed = applied[0].InstalledAt
			return nil
		}

		if err := migration.Up(m.connection.WithConnection(tx)); err != nil {
			return err
		}
		var sequence uint64
		err = tx.Model(&record{}).Where("migration_group = ?", m.group).
			Select("COALESCE(MAX(sequence), 0)").Scan(&sequence).Error
		if err != nil {
			return err
		}
		return tx.Create(&record{
			Group:       m.group,
			Id:          info.Id,
			Sequence:    sequence + 1,
			Description: info.Description,
			InstalledAt: installed,
		}).Error
	})
	if err != nil {
		m.logUp(info, err, true)
		return nil, newErrUp(migratorUpMessage, m.id, m.group, info.Id, err)
	}

	m.logUp(info, nil, true)
	info.InstalledAt = &installed
	return &info, nil
}

// down reverts the migration and deletes its record, in a transaction.
func (m *migrator) down(
	migration flam.IMigration,
) (*flam.MigrationInfo, error) {
	info := m.info(migration)
	m.logDown(info, nil, false)

	err := m.connection.Transaction(func(tx *gorm.DB) error {
		if err := migration.Down(m.connection.WithConnection(tx)); err != nil {
			return err
		}
		return tx.Where("migration_group = ? AND migration_id = ?", m.group, info.Id).
			Delete(&record{}).Error
	})
	if err != nil {
		m.logDown(info, err, true)
		return nil, newErrDown(migratorDownMessage, m.id, m.group, info.Id, err)
	}

	m.logDown(info, nil, true)
	return &info, nil
}

// logUp reports the start of the application of the migration, or its end,
// with its error, to the logger adaptor, when there is one.
func (m *migrator) logUp(
	info flam.MigrationInfo,
	err error,
	end bool,
) {
	switch {
	case m.logger == nil:
	case !end:
		m.logger.UpStart(info)
	case err != nil:
		m.logger.UpError(info, err)
	default:
		m.logger.UpDone(info)
	}
}

// logDown reports the start of the revert of the migration, or its end,
// with its error, to the logger adaptor, when there is one.
func (m *migrator) logDown(
	info flam.MigrationInfo,
	err error,
	end bool,
) {
	switch {
	case m.logger == nil:
	case !end:
		m.logger.DownStart(info)
	case err != nil:
		m.logger.DownError(info, err)
	default:
		m.logger.DownDone(info)
	}
}

// migratorOrder returns the migrations in the order they are applied:
// every migration after the ones it depends on, and the migrations that
// do not depend on one another in id order. It fails when the migrations
// cannot be ordered, as NewMigrator documents.
func migratorOrder(
	id string,
	group string,
	migrations []flam.IMigration,
) ([]flam.IMigration, error) {
	byID := make(map[string]flam.IMigration, len(migrations))
	for _, migration := range migrations {
		switch {
		case value.IsNil(migration):
			return nil, newErrNilMigration(migratorNewMessage, id, group)
		case migration.Group() != group:
			return nil, newErrForeignGroup(migratorNewMessage, id, group, migration.Id())
		}
		if _, ok := byID[migration.Id()]; ok {
			return nil, newErrDuplicateMigration(migratorNewMessage, id, group, migration.Id())
		}
		byID[migration.Id()] = migration
	}

	// the dependencies left to apply of each migration, and the
	// migrations depending on each one
	waiting := make(map[string]map[string]bool, len(byID))
	dependents := make(map[string][]string, len(byID))
	for migrationID, migration := range byID {
		waiting[migrationID] = map[string]bool{}
		for _, dependency := range migration.Dependencies() {
			if _, ok := byID[dependency]; !ok {
				return nil, newErrUnknownDependency(migratorNewMessage, id, group, migrationID, dependency)
			}
			if !waiting[migrationID][dependency] {
				waiting[migrationID][dependency] = true
				dependents[dependency] = append(dependents[dependency], migrationID)
			}
		}
	}

	var ready []string
	for migrationID, dependencies := range waiting {
		if len(dependencies) == 0 {
			ready = append(ready, migrationID)
		}
	}
	ordered := make([]flam.IMigration, 0, len(byID))
	for len(ready) > 0 {
		slices.Sort(ready)
		next := ready[0]
		ready = ready[1:]
		ordered = append(ordered, byID[next])
		delete(waiting, next)
		for _, dependent := range dependents[next] {
			delete(waiting[dependent], next)
			if len(waiting[dependent]) == 0 {
				ready = append(ready, dependent)
			}
		}
	}

	if len(waiting) > 0 {
		cycle := make([]string, 0, len(waiting))
		for migrationID := range waiting {
			cycle = append(cycle, migrationID)
		}
		slices.Sort(cycle)
		return nil, newErrDependencyCycle(migratorNewMessage, id, group, cycle)
	}
	return ordered, nil
}

// migratorLockSeconds returns the timeout argument of GET_LOCK waiting up
// to the lock timeout, in whole seconds rounded up, -1 waiting without
// limit for a zero one.
func migratorLockSeconds(
	timeout time.Duration,
) int64 {
	if timeout == 0 {
		return -1
	}
	return int64((timeout + time.Second - 1) / time.Second)
}

// migratorLockKey returns the key of the advisory lock of the group.
func migratorLockKey(
	group string,
) uint64 {
	h := fnv.New64a()
	_, _ = h.Write([]byte("flam.migration." + group))
	return h.Sum64()
}

// Messages of the errors of the migrators.
const (
	migratorNewMessage  = "unable to create migrator"
	migratorListMessage = "unable to list migrations"
	migratorUpMessage   = "unable to apply migrations"
	migratorDownMessage = "unable to revert migrations"
)
