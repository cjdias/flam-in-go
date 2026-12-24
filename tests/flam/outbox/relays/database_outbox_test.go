package relays

import (
	"errors"
	"strings"
	"testing"
	"time"

	"gorm.io/gorm"

	"github.com/cjdias/flam-in-go/pkg/flam/outbox"
	"github.com/cjdias/flam-in-go/pkg/flam/outbox/relays/database"
	"github.com/cjdias/flam-in-go/tests/flam/testutil"
)

func Test_Add(t *testing.T) {
	t.Run("should store the messages with the transaction", func(t *testing.T) {
		e := newEnv(t, options{})
		testutil.NoError(t, database.Migrate(e.conn.Gorm()))

		boom := errors.New("boom")
		err := e.conn.Transaction(func(tx *gorm.DB) error {
			testutil.NoError(t, database.Add(tx, "orders", []byte("lost"), nil))
			return boom
		})
		testutil.Equal(t, "rolled back", err, boom)
		testutil.Equal(t, "rows", len(e.rows(t)), 0)

		testutil.NoError(t, e.conn.Transaction(func(tx *gorm.DB) error {
			testutil.NoError(t, database.Add(tx, "orders", []byte("one"), map[string]string{"h": "v"}))
			testutil.NoError(t, database.Add(tx, "orders", nil, map[string]string{}))
			return database.AddJSON(tx, "users", map[string]int{"id": 7}, nil)
		}))
		rows := e.rows(t)
		testutil.Equal(t, "rows", len(rows), 3)
		for i, want := range []database.Row{
			{Topic: "orders", Payload: []byte("one"), Headers: `{"h":"v"}`},
			{Topic: "orders", Payload: []byte{}},
			{Topic: "users", Payload: []byte(`{"id":7}`)},
		} {
			got := rows[i]
			testutil.Equal(t, "Topic", got.Topic, want.Topic)
			testutil.Equal(t, "Payload", got.Payload, want.Payload)
			testutil.Equal(t, "Headers", got.Headers, want.Headers)
			testutil.Equal(t, "SentAt", got.SentAt, (*time.Time)(nil))
			testutil.Equal(t, "Attempts", got.Attempts, 0)
		}
		testutil.Equal(t, "ids", rows[0].ID < rows[1].ID && rows[1].ID < rows[2].ID, true)
	})

	t.Run("should refuse the invalid arguments", func(t *testing.T) {
		e := newEnv(t, options{})
		testutil.Error(t, database.Add(nil, "orders", nil, nil), outbox.ErrNilTx,
			"unable to add outbox message: nil outbox transaction", map[string]any{"topic": "orders"})
		testutil.Error(t, database.Add(e.conn.Gorm(), "", nil, nil), outbox.ErrInvalidTopic,
			"unable to add outbox message: invalid outbox topic", map[string]any{"topic": ""})
		testutil.Error(t, database.AddJSON(e.conn.Gorm(), "orders", make(chan int), nil), outbox.ErrEncode,
			"unable to add outbox message: unable to encode outbox message: json: unsupported type: chan int",
			map[string]any{"topic": "orders"})
	})

	t.Run("should fail when the message cannot be stored", func(t *testing.T) {
		e := newEnv(t, options{})
		err := database.Add(e.conn.Gorm(), "orders", nil, nil)
		assertCause(t, err, outbox.ErrAdd, map[string]any{"topic": "orders"})
	})
}

func Test_Migrate(t *testing.T) {
	t.Run("should create the table", func(t *testing.T) {
		e := newEnv(t, options{})
		testutil.NoError(t, database.Migrate(e.conn.Gorm()))
		testutil.Equal(t, "HasTable()", e.conn.Migrator().HasTable(database.Table), true)
	})

	t.Run("should fail when the table cannot be created", func(t *testing.T) {
		e := newEnv(t, options{})
		testutil.NoError(t, e.conn.Exec("CREATE VIEW flam_outbox AS SELECT 1 AS id").Error)
		assertCause(t, database.Migrate(e.conn.Gorm()), database.ErrMigrate, map[string]any{})
	})

	t.Run("should index the topic, the send time and the id, replacing the index of the topic alone", func(t *testing.T) {
		e := newEnv(t, options{})
		testutil.NoError(t, e.conn.Exec("CREATE TABLE flam_outbox (id integer PRIMARY KEY, topic text)").Error)
		testutil.NoError(t, e.conn.Exec("CREATE INDEX idx_flam_outbox_topic ON flam_outbox (topic)").Error)
		testutil.NoError(t, database.Migrate(e.conn.Gorm()))
		testutil.NoError(t, database.Migrate(e.conn.Gorm()))

		var columns []string
		testutil.NoError(t, e.conn.Raw("SELECT name FROM pragma_index_info('idx_flam_outbox_topic_sent') ORDER BY seqno").
			Scan(&columns).Error)
		testutil.Equal(t, "columns", columns, []string{"topic", "sent_at", "id"})
		testutil.Equal(t, "former index", e.conn.Migrator().HasIndex(&database.Row{}, "idx_flam_outbox_topic"), false)
	})

	t.Run("should fail when the former index cannot be dropped", func(t *testing.T) {
		e := newEnv(t, options{})
		testutil.NoError(t, database.Migrate(e.conn.Gorm()))
		testutil.NoError(t, e.conn.Exec("CREATE INDEX idx_flam_outbox_topic ON flam_outbox (topic)").Error)
		testutil.NoError(t, e.conn.Gorm().Callback().Raw().Before("gorm:raw").Register("fail", func(db *gorm.DB) {
			if strings.HasPrefix(db.Statement.SQL.String(), "DROP INDEX") {
				_ = db.AddError(errors.New("boom"))
			}
		}))
		assertCause(t, database.Migrate(e.conn.Gorm()), database.ErrMigrate, map[string]any{})
	})
}

func Test_NewMigration(t *testing.T) {
	t.Run("should describe the migration", func(t *testing.T) {
		m := database.NewMigration("001", "main")
		testutil.Equal(t, "Id()", m.Id(), "001")
		testutil.Equal(t, "Group()", m.Group(), "main")
		testutil.Equal(t, "Dependencies()", m.Dependencies(), []string(nil))
		testutil.Equal(t, "Description()", m.Description(), "create the flam_outbox table")
	})

	t.Run("should create and drop the table", func(t *testing.T) {
		e := newEnv(t, options{})
		m := database.NewMigration("001", "main")
		testutil.NoError(t, m.Up(e.conn))
		testutil.Equal(t, "HasTable()", e.conn.Migrator().HasTable(database.Table), true)
		testutil.NoError(t, m.Down(e.conn))
		testutil.Equal(t, "HasTable()", e.conn.Migrator().HasTable(database.Table), false)
	})
}
