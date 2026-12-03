package migration

import (
	"errors"
	"io/fs"
	"testing"
	"testing/fstest"

	"gorm.io/gorm"

	"github.com/cjdias/flam-in-go/pkg/flam"
	"github.com/cjdias/flam-in-go/pkg/flam/migration"
	"github.com/cjdias/flam-in-go/tests/flam/testutil"
)

func Test_Declarations(t *testing.T) {
	t.Run("should declare the configuration paths and the groups", func(t *testing.T) {
		testutil.Equal(t, "MigratorConfigPath", migration.MigratorConfigPath, "flam.migration.migrators")
		testutil.Equal(t, "MigratorDefaultsConfigPath", migration.MigratorDefaultsConfigPath, "flam.migration.defaults.migrators")
		testutil.Equal(t, "MigratorCreatorGroup", migration.MigratorCreatorGroup, "flam.migration.migrators.creator")
		testutil.Equal(t, "LoggerConfigPath", migration.LoggerConfigPath, "flam.migration.loggers")
		testutil.Equal(t, "LoggerDefaultsConfigPath", migration.LoggerDefaultsConfigPath, "flam.migration.defaults.loggers")
		testutil.Equal(t, "LoggerCreatorGroup", migration.LoggerCreatorGroup, "flam.migration.loggers.creator")
		testutil.Equal(t, "MigrationGroup", migration.MigrationGroup, "flam.migration.migrations")
		testutil.Equal(t, "BootConfigPath", migration.BootConfigPath, "flam.migration.boot")
	})

	t.Run("should declare the driver", func(t *testing.T) {
		testutil.Equal(t, "Driver", migration.Driver, "flam.migration.migrators.driver.standard")
	})

	t.Run("should declare the record table and the file suffixes", func(t *testing.T) {
		testutil.Equal(t, "RecordTable", migration.RecordTable, "__migrations")
		testutil.Equal(t, "UpFileSuffix", migration.UpFileSuffix, ".up.sql")
		testutil.Equal(t, "DownFileSuffix", migration.DownFileSuffix, ".down.sql")
	})
}

func Test_NewMigration(t *testing.T) {
	t.Run("should hold its description, without sharing its dependencies", func(t *testing.T) {
		deps := []string{"a", "b"}
		m := migration.NewMigration("1", "first", "main", deps, nil, nil)
		deps[0] = "changed"

		testutil.Equal(t, "Id()", m.Id(), "1")
		testutil.Equal(t, "Description()", m.Description(), "first")
		testutil.Equal(t, "Group()", m.Group(), "main")
		got := m.Dependencies()
		testutil.Equal(t, "Dependencies()", got, []string{"a", "b"})
		got[0] = "changed"
		testutil.Equal(t, "Dependencies() again", m.Dependencies(), []string{"a", "b"})
	})

	t.Run("should call its functions with the connection", func(t *testing.T) {
		conn := openConnection(t)
		var calls []string
		m := migration.NewMigration("1", "", "main", nil,
			func(c flam.IDatabaseConnection) error { calls = append(calls, "up "+c.Id()); return nil },
			func(c flam.IDatabaseConnection) error { calls = append(calls, "down "+c.Id()); return errBoom })

		testutil.NoError(t, m.Up(conn))
		testutil.Equal(t, "Down()", m.Down(conn), errBoom)
		testutil.Equal(t, "calls", calls, []string{"up main", "down main"})
	})

	t.Run("should apply nothing without up, and be irreversible without down", func(t *testing.T) {
		m := migration.NewMigration("1", "", "main", nil, nil, nil)

		testutil.NoError(t, m.Up(nil))
		testutil.Error(t, m.Down(nil), migration.ErrIrreversible, "unable to revert migration: irreversible migration",
			map[string]any{"migration": "1"})
	})
}

func Test_NewFileMigration(t *testing.T) {
	files := fstest.MapFS{
		"sql/001.up.sql":   {Data: []byte("CREATE TABLE a (id INTEGER);\nCREATE TABLE b (id INTEGER);")},
		"sql/001.down.sql": {Data: []byte("DROP TABLE a; DROP TABLE b;")},
		"sql/002.up.sql":   {Data: []byte("  \n")},
		"sql/003.up.sql":   {Data: []byte("NOT SQL")},
	}

	t.Run("should run the statements of its files", func(t *testing.T) {
		conn := openConnection(t)
		m := migration.NewFileMigration("001", "tables", "main", []string{"000"}, files, "sql/001")
		testutil.Equal(t, "Description()", m.Description(), "tables")
		testutil.Equal(t, "Dependencies()", m.Dependencies(), []string{"000"})

		testutil.NoError(t, m.Up(conn))
		testutil.Equal(t, "a", conn.Migrator().HasTable("a"), true)
		testutil.Equal(t, "b", conn.Migrator().HasTable("b"), true)
		testutil.NoError(t, m.Down(conn))
		testutil.Equal(t, "a dropped", conn.Migrator().HasTable("a"), false)
		testutil.Equal(t, "b dropped", conn.Migrator().HasTable("b"), false)
	})

	t.Run("should run nothing for a blank file", func(t *testing.T) {
		testutil.NoError(t, migration.NewFileMigration("002", "", "main", nil, files, "sql/002").Up(nil))
	})

	t.Run("should fail with a missing file", func(t *testing.T) {
		err := migration.NewFileMigration("002", "", "main", nil, files, "sql/002").Down(nil)
		testutil.Error(t, err, fs.ErrNotExist, "unable to run migration file: unable to run migration file: open sql/002.down.sql: file does not exist",
			map[string]any{"migration": "002", "path": "sql/002.down.sql"})
		if !errors.Is(err, migration.ErrFile) {
			t.Fatalf("Down() = %v, want ErrFile", err)
		}
	})

	t.Run("should fail with a failing statement", func(t *testing.T) {
		err := migration.NewFileMigration("003", "", "main", nil, files, "sql/003").Up(openConnection(t))
		var e *flam.Error
		if !errors.Is(err, migration.ErrFile) || !errors.As(err, &e) {
			t.Fatalf("Up() = %v, want ErrFile", err)
		}
		testutil.Context(t, e, map[string]any{"migration": "003", "path": "sql/003.up.sql"})
	})

	t.Run("should be applied by a migrator", func(t *testing.T) {
		conn := openConnection(t)
		m := newMigrator(t, conn, nil, migration.NewFileMigration("001", "", "main", nil, files, "sql/001"))
		_, err := m.UpAll()
		testutil.NoError(t, err)
		_, err = m.DownAll()
		testutil.NoError(t, err)
		testutil.Equal(t, "a", conn.Migrator().HasTable("a"), false)
	})
}

// dialectConnection is a flam.IDatabaseConnection of the dialect name,
// recording the statements it runs.
type dialectConnection struct {
	flam.IDatabaseConnection

	name       string
	statements []string
}

func (c *dialectConnection) Name() string {
	return c.name
}

func (c *dialectConnection) Exec(sql string, _ ...interface{}) *gorm.DB {
	c.statements = append(c.statements, sql)
	return &gorm.DB{}
}

func Test_NewFileMigration_Template(t *testing.T) {
	files := fstest.MapFS{
		"sql/001.up.sql": {Data: []byte(
			"CREATE TABLE users (id {{serial}} PRIMARY KEY);\n" +
				"{{if postgres}}CREATE EXTENSION citext;{{end}}\n" +
				"{{resetSequence \"users\"}}")},
		"sql/002.up.sql": {Data: []byte("{{if postgres}}CREATE EXTENSION citext;{{end}}")},
		"sql/003.up.sql": {Data: []byte("SELECT '{{\"{{\"}}1,2},{3,4}}';")},
		"sql/004.up.sql": {Data: []byte("SELECT '{{1,2},{3,4}}';")},
		"sql/005.up.sql": {Data: []byte("{{unknown}}")},
		"sql/006.up.sql": {Data: []byte("{{.Missing}}")},
	}

	t.Run("should render the file for the dialect", func(t *testing.T) {
		for _, c := range []struct {
			name    string
			dialect string
			want    string
		}{
			{
				"postgres", "postgres",
				"CREATE TABLE users (id serial PRIMARY KEY);\n" +
					"CREATE EXTENSION citext;\n" +
					"select setval(pg_get_serial_sequence('users', 'id'), (select max(id) from users));",
			},
			{"mysql", "mysql", "CREATE TABLE users (id integer auto_increment PRIMARY KEY);\n\n"},
			{"sqlite", "sqlite", "CREATE TABLE users (id integer PRIMARY KEY);\n\n"},
		} {
			t.Run(c.name, func(t *testing.T) {
				conn := &dialectConnection{name: c.dialect}
				testutil.NoError(t, migration.NewFileMigration("001", "", "main", nil, files, "sql/001").Up(conn))
				testutil.Equal(t, "statements", conn.statements, []string{c.want})
			})
		}
	})

	t.Run("should run nothing for a file rendering blank", func(t *testing.T) {
		conn := &dialectConnection{name: "sqlite"}
		testutil.NoError(t, migration.NewFileMigration("002", "", "main", nil, files, "sql/002").Up(conn))
		testutil.Equal(t, "statements", conn.statements, []string(nil))
	})

	t.Run("should write an escaped action delimiter as is", func(t *testing.T) {
		conn := &dialectConnection{name: "postgres"}
		testutil.NoError(t, migration.NewFileMigration("003", "", "main", nil, files, "sql/003").Up(conn))
		testutil.Equal(t, "statements", conn.statements, []string{"SELECT '{{1,2},{3,4}}';"})
	})

	t.Run("should fail with an invalid template", func(t *testing.T) {
		for _, c := range []struct {
			name string
			path string
		}{
			{"unescaped action delimiter", "sql/004"},
			{"unknown function", "sql/005"},
			{"field of no data", "sql/006"},
		} {
			t.Run(c.name, func(t *testing.T) {
				conn := &dialectConnection{name: "postgres"}
				err := migration.NewFileMigration("004", "", "main", nil, files, c.path).Up(conn)
				var e *flam.Error
				if !errors.Is(err, migration.ErrFile) || !errors.As(err, &e) {
					t.Fatalf("Up() = %v, want ErrFile", err)
				}
				testutil.Context(t, e, map[string]any{"migration": "004", "path": c.path + ".up.sql"})
				testutil.Equal(t, "statements", conn.statements, []string(nil))
			})
		}
	})

	t.Run("should run the rendered file on SQLite", func(t *testing.T) {
		conn := openConnection(t)
		testutil.NoError(t, migration.NewFileMigration("001", "", "main", nil, files, "sql/001").Up(conn))
		testutil.NoError(t, conn.Exec("INSERT INTO users DEFAULT VALUES; INSERT INTO users DEFAULT VALUES;").Error)
		var ids []int
		testutil.NoError(t, conn.Raw("SELECT id FROM users ORDER BY id").Scan(&ids).Error)
		testutil.Equal(t, "ids", ids, []int{1, 2})
	})
}
