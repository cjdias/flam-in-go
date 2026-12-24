package queues

import (
	"path/filepath"
	"testing"

	gormsqlite "gorm.io/driver/sqlite"
	"gorm.io/gorm"
	gormlogger "gorm.io/gorm/logger"

	"github.com/cjdias/flam-in-go/pkg/flam"
	"github.com/cjdias/flam-in-go/pkg/flam/container"
	flamdatabase "github.com/cjdias/flam-in-go/pkg/flam/database"
	"github.com/cjdias/flam-in-go/pkg/flam/database/dialects/sqlite"
	"github.com/cjdias/flam-in-go/pkg/flam/factory"
	"github.com/cjdias/flam-in-go/pkg/flam/jobs"
	"github.com/cjdias/flam-in-go/pkg/flam/jobs/queues/database"
	"github.com/cjdias/flam-in-go/tests/flam/testutil"
)

// openFile returns the gorm database of the SQLite file of the path,
// closed at the end of the test.
func openFile(t *testing.T, path string) *gorm.DB {
	t.Helper()
	db, err := gorm.Open(gormsqlite.Open(path+"?_busy_timeout=10000"), &gorm.Config{Logger: gormlogger.Discard})
	testutil.NoError(t, err)
	t.Cleanup(func() {
		if pool, err := db.DB(); err == nil {
			_ = pool.Close()
		}
	})
	return db
}

func Test_Queue_Replica(t *testing.T) {
	t.Run("should migrate, deduplicate and claim from the write sources", func(t *testing.T) {
		dir := t.TempDir()
		main := filepath.Join(dir, "main.db")
		replica := filepath.Join(dir, "replica.db")
		db := openFile(t, main)
		testutil.NoError(t, database.Migrate(db))

		h, ch := recorder("mail", nil)
		e := newEnv(t, options{queue: container.Bag{}, handlers: []flam.IJobHandler{h}, values: map[string]any{
			flamdatabase.DialectConfigPath + ".main": container.Bag{
				factory.ConfigFieldDriver: sqlite.Driver,
				sqlite.ConfigFieldPath:    main,
				sqlite.ConfigFieldParams:  container.Bag{"_busy_timeout": 10000, "_journal_mode": "WAL"},
			},
			flamdatabase.DialectConfigPath + ".replica": container.Bag{factory.ConfigFieldDriver: sqlite.Driver, sqlite.ConfigFieldPath: replica},
			flamdatabase.ConnectionConfigPath + ".main": container.Bag{
				flamdatabase.ConfigFieldDialect:  "main",
				flamdatabase.ConfigFieldReplicas: []any{"replica"},
			},
		}})
		q := e.queue(t)

		first := enqueue(t, q, "mail", 1, jobs.WithKey("user-7"))
		testutil.Equal(t, "again", enqueue(t, q, "mail", 2, jobs.WithKey("user-7")), first)
		done := run(t, q.Worker())
		testutil.Equal(t, "job", receive(t, ch).id, first)
		eventually(t, "done", func() bool {
			var row database.Row
			return db.Where("id = ?", first).Take(&row).Error == nil && row.State == database.StateDone
		})
		stop(t, q.Worker(), done)
		_, logged := e.logger.find("unable to claim job")
		testutil.Equal(t, "claim failure logged", logged, false)
	})
}
