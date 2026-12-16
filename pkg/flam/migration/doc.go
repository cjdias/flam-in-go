// Package migration is the migration feature: the bundle returned from
// [NewBundle] provides the
// [github.com/cjdias/flam-in-go/pkg/flam.IMigratorFactory] and the
// [github.com/cjdias/flam-in-go/pkg/flam.IMigrationLoggerAdaptorFactory] of
// an application, which create the migrators and logger adaptors described
// by the configuration at [MigratorConfigPath] and [LoggerConfigPath].
//
// The application provides its migrations, built with [NewMigration] or
// [NewFileMigration], or any
// [github.com/cjdias/flam-in-go/pkg/flam.IMigration], in the
// [MigrationGroup] container group:
//
//	app.Provide(func() flam.IMigration {
//		return migration.NewFileMigration("001", "users", "main", nil, files, "sql/001_users")
//	}, dig.Group(migration.MigrationGroup))
//
// and a migrator applies those of its group, its id unless configured, to
// the database of its connection:
//
//	flam:
//	  migration:
//	    boot: true
//	    migrators:
//	      main: {connection: main}
//
// A migrator records the migrations it applied in the table
// [RecordTable], by group and id, so that several migrators may share a
// database. On PostgreSQL and MySQL, a migrator applying or reverting
// migrations holds an advisory lock of its group, so that the instances of
// an application booting at once apply each migration once, waiting for
// it up to [ConfigFieldLockTimeout], 1m unless configured, before failing
// with [ErrLockTimeout]. On SQLite, which takes no lock, a migration is
// applied in a transaction taking the write lock of the database first,
// and reading its record again, so that a migration another instance
// applied meanwhile is not applied twice: set a busy timeout on the
// connection, such as the "_busy_timeout" parameter. The logger
// adaptor drivers live in the sub packages of
// [github.com/cjdias/flam-in-go/pkg/flam/migration/loggers].
package migration
