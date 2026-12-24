package relays

import (
	"errors"
	"testing"

	"github.com/cjdias/flam-in-go/pkg/flam"
	"github.com/cjdias/flam-in-go/pkg/flam/container"
	"github.com/cjdias/flam-in-go/pkg/flam/factory"
	"github.com/cjdias/flam-in-go/pkg/flam/outbox"
	"github.com/cjdias/flam-in-go/pkg/flam/outbox/relays"
	"github.com/cjdias/flam-in-go/pkg/flam/outbox/relays/database"
	"github.com/cjdias/flam-in-go/pkg/flam/watchdog"
	"github.com/cjdias/flam-in-go/pkg/flam/watchdog/loggers"
	"github.com/cjdias/flam-in-go/tests/flam/testutil"
)

func Test_Declarations(t *testing.T) {
	for _, tc := range []struct {
		name  string
		pairs [][2]string
	}{
		{"outbox", [][2]string{
			{outbox.RelayConfigPath, "flam.outbox.relays"},
			{outbox.RelayDefaultsConfigPath, "flam.outbox.defaults.relays"},
			{outbox.LogChannel, "flam.outbox"},
			{outbox.ErrorFieldID, "id"},
			{outbox.ErrorFieldBroker, "broker"},
			{outbox.ErrorFieldTopic, "topic"},
			{outbox.ErrorFieldMessage, "message"},
			{outbox.RelayCreatorGroup, "flam.outbox.relays.creator"},
		}},
		{"database", [][2]string{
			{database.Driver, "flam.outbox.relays.driver.database"},
			{database.ConfigFieldConnection, "connection"},
			{database.ConfigFieldBroker, "broker"},
			{database.ConfigFieldProcess, "process"},
			{database.ConfigFieldPoll, "poll"},
			{database.ConfigFieldBatch, "batch"},
			{database.ConfigFieldLease, "lease"},
			{database.ConfigFieldBackoff, "backoff"},
			{database.ConfigFieldMaxBackoff, "max_backoff"},
			{database.ConfigFieldDelete, "delete"},
			{database.ConfigFieldRetention, "retention"},
			{database.ConfigFieldCleanup, "cleanup"},
			{database.ConfigFieldMigrate, "migrate"},
			{database.ConfigFieldStopTimeout, "stop_timeout"},
			{database.DefaultConnectionConfigPath, "flam.outbox.defaults.relays.database.connection"},
			{database.DefaultBrokerConfigPath, "flam.outbox.defaults.relays.database.broker"},
			{database.DefaultPollConfigPath, "flam.outbox.defaults.relays.database.poll"},
			{database.DefaultBatchConfigPath, "flam.outbox.defaults.relays.database.batch"},
			{database.DefaultLeaseConfigPath, "flam.outbox.defaults.relays.database.lease"},
			{database.DefaultBackoffConfigPath, "flam.outbox.defaults.relays.database.backoff"},
			{database.DefaultMaxBackoffConfigPath, "flam.outbox.defaults.relays.database.max_backoff"},
			{database.DefaultDeleteConfigPath, "flam.outbox.defaults.relays.database.delete"},
			{database.DefaultRetentionConfigPath, "flam.outbox.defaults.relays.database.retention"},
			{database.DefaultCleanupConfigPath, "flam.outbox.defaults.relays.database.cleanup"},
			{database.DefaultMigrateConfigPath, "flam.outbox.defaults.relays.database.migrate"},
			{database.DefaultStopTimeoutConfigPath, "flam.outbox.defaults.relays.database.stop_timeout"},
			{database.Table, "flam_outbox"},
			{database.ErrorFieldField, "field"},
			{database.ErrorFieldConnection, "connection"},
		}},
	} {
		t.Run("should declare the constants of "+tc.name, func(t *testing.T) {
			for _, pair := range tc.pairs {
				if pair[0] != pair[1] {
					t.Errorf("constant = %q, want %q", pair[0], pair[1])
				}
			}
		})
	}

	t.Run("should name the outbox table", func(t *testing.T) {
		testutil.Equal(t, "TableName()", database.Row{}.TableName(), "flam_outbox")
	})
}

func Test_Bundle(t *testing.T) {
	t.Run("should register the factory and the processes, but no driver", func(t *testing.T) {
		b := outbox.NewBundle()
		testutil.Equal(t, "Id()", b.Id(), "flam.outbox")

		a := testutil.NewApp()
		testutil.NoError(t, a.RegisterBundle(b))
		testutil.Equal(t, "calls", a.Calls(), []string{"bundle:flam.outbox", "provider/0", "provider/1"})
	})

	t.Run("should fail when the registration fails", func(t *testing.T) {
		a := testutil.NewApp()
		a.Fail = func(kind string) error {
			if kind == "provider" {
				return errors.New("refused")
			}
			return nil
		}
		if err := a.RegisterBundle(outbox.NewBundle()); err == nil {
			t.Fatal("RegisterBundle() did not fail")
		}
	})

	t.Run("should provide no relay without configuration", func(t *testing.T) {
		e := newEnv(t, options{})
		got, err := processes(e.app)
		testutil.NoError(t, err)
		testutil.Equal(t, "processes", len(got), 0)
	})

	t.Run("should provide the processes of the relays", func(t *testing.T) {
		e := newEnv(t, options{values: map[string]any{
			outbox.RelayConfigPath + ".b": container.Bag{factory.ConfigFieldDriver: database.Driver},
			outbox.RelayConfigPath + ".a": container.Bag{factory.ConfigFieldDriver: database.Driver, database.ConfigFieldProcess: "custom"},
		}})
		got, err := processes(e.app)
		testutil.NoError(t, err)
		byId := map[string]flam.IWatchdogProcess{}
		for _, p := range got {
			byId[p.Id()] = p
		}
		testutil.Equal(t, "processes", len(byId), 2)
		for _, tc := range []struct {
			name    string
			id      string
			process string
		}{
			{"configured process id", "a", "custom"},
			{"default process id", "b", "outbox-b"},
		} {
			t.Run(tc.name, func(t *testing.T) {
				r, err := e.relays(t).Get(tc.id)
				testutil.NoError(t, err)
				testutil.Equal(t, "Id()", r.Id(), tc.id)
				testutil.Equal(t, "Process()", r.Process() == byId[tc.process], true)
			})
		}
	})

	t.Run("should fail to provide the processes of an invalid relay", func(t *testing.T) {
		e := newEnv(t, options{relay: container.Bag{database.ConfigFieldPoll: "0s"}})
		_, err := processes(e.app)
		if !errors.Is(err, database.ErrInvalidField) {
			t.Fatalf("processes error = %v, want ErrInvalidField", err)
		}
	})

	t.Run("should run the processes in the kennel", func(t *testing.T) {
		e := newEnv(t, options{relay: container.Bag{}})
		testutil.NoError(t, e.app.RegisterBundle(watchdog.NewBundle()))
		testutil.NoError(t, e.app.RegisterBundle(loggers.NewBundle()))
		testutil.NoError(t, e.app.Invoke(func(k flam.IKennel) {
			testutil.Equal(t, "Available()", k.Available(), []string{"outbox-main"})
		}))
	})

	t.Run("should close the relay factory, and so the relays", func(t *testing.T) {
		e := newEnv(t, options{relay: container.Bag{}})
		r, err := e.relays(t).Get("main")
		testutil.NoError(t, err)
		p := r.Process()
		done := run(t, p)
		testutil.NoError(t, outbox.NewBundle().(flam.IClosableBundle).Close(e.app))
		testutil.NoError(t, <-done)
		testutil.Equal(t, "IsRunning()", p.IsRunning(), false)
		_, err = e.relays(t).Get("main")
		if !errors.Is(err, factory.ErrClosed) {
			t.Fatalf("Get() = %v, want ErrClosed", err)
		}
	})

	t.Run("should fail to close without a configuration", func(t *testing.T) {
		a := testutil.NewApp()
		testutil.NoError(t, a.RegisterBundle(outbox.NewBundle()))
		if err := outbox.NewBundle().(flam.IClosableBundle).Close(a); err == nil {
			t.Fatal("Close() did not fail")
		}
	})

	t.Run("should refuse the configurations of an unknown driver, of none, or that are not a bag", func(t *testing.T) {
		for _, tc := range []struct {
			name   string
			fields any
			want   error
		}{
			{"unknown driver", container.Bag{factory.ConfigFieldDriver: "other"}, factory.ErrNoCreator},
			{"no driver", container.Bag{database.ConfigFieldConnection: "main"}, factory.ErrNoCreator},
			{"not a bag", "text", factory.ErrUnknownID},
		} {
			t.Run(tc.name, func(t *testing.T) {
				e := newEnv(t, options{values: map[string]any{outbox.RelayConfigPath + ".main": tc.fields}})
				_, err := e.relays(t).Get("main")
				if !errors.Is(err, tc.want) {
					t.Fatalf("Get() = %v, want %v", err, tc.want)
				}
			})
		}
	})
}

func Test_Relays_Bundle(t *testing.T) {
	t.Run("should register the bundle of every relay driver", func(t *testing.T) {
		b := relays.NewBundle()
		testutil.Equal(t, "Id()", b.Id(), "flam.outbox.relays")
		app := testutil.NewApp()
		testutil.NoError(t, b.Register(app))
		testutil.Equal(t, "HasBundle()", app.HasBundle("flam.outbox.relays.database"), true)
	})
}

func Test_Driver_Bundles(t *testing.T) {
	t.Run("should register the creator of the database driver", func(t *testing.T) {
		b := database.NewBundle()
		testutil.Equal(t, "Id()", b.Id(), "flam.outbox.relays.database")
		a := testutil.NewApp()
		testutil.NoError(t, a.RegisterBundle(b))
		testutil.Equal(t, "calls", a.Calls(), []string{"bundle:flam.outbox.relays.database", "provider/1"})
	})
}
