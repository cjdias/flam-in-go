package queues

import (
	"context"
	"errors"
	"testing"

	"go.uber.org/dig"

	"github.com/cjdias/flam-in-go/pkg/flam"
	flambroker "github.com/cjdias/flam-in-go/pkg/flam/broker"
	brokerredis "github.com/cjdias/flam-in-go/pkg/flam/broker/brokers/redis"
	"github.com/cjdias/flam-in-go/pkg/flam/container"
	"github.com/cjdias/flam-in-go/pkg/flam/factory"
	"github.com/cjdias/flam-in-go/pkg/flam/jobs"
	"github.com/cjdias/flam-in-go/pkg/flam/jobs/queues"
	"github.com/cjdias/flam-in-go/pkg/flam/jobs/queues/broker"
	"github.com/cjdias/flam-in-go/pkg/flam/jobs/queues/database"
	"github.com/cjdias/flam-in-go/pkg/flam/watchdog"
	"github.com/cjdias/flam-in-go/pkg/flam/watchdog/loggers"
	"github.com/cjdias/flam-in-go/tests/flam/testutil"
)

// processes returns the processes of the watchdog process group of the
// app, or the error of their providers.
func processes(a *testutil.App) ([]flam.IWatchdogProcess, error) {
	type in struct {
		dig.In

		Processes []flam.IWatchdogProcess `group:"flam.watchdog.processes"`
	}
	var got []flam.IWatchdogProcess
	err := a.Invoke(func(args in) { got = args.Processes })
	return got, err
}

func Test_Declarations(t *testing.T) {
	for _, tc := range []struct {
		name  string
		pairs [][2]string
	}{
		{"jobs", [][2]string{
			{jobs.QueueConfigPath, "flam.jobs.queues"},
			{jobs.QueueDefaultsConfigPath, "flam.jobs.defaults.queues"},
			{jobs.QueueCreatorGroup, "flam.jobs.queues.creator"},
			{jobs.HandlerGroup, "flam.jobs.handlers"},
			{jobs.LogChannel, "flam.jobs"},
			{jobs.ErrorFieldID, "id"},
			{jobs.ErrorFieldKind, "kind"},
			{jobs.ErrorFieldJob, "job"},
			{jobs.ErrorFieldAttempt, "attempt"},
			{jobs.ErrorFieldPanic, "panic"},
			{jobs.ErrorFieldStack, "stack"},
		}},
		{"database", [][2]string{
			{database.Driver, "flam.jobs.queues.driver.database"},
			{database.ConfigFieldConnection, "connection"},
			{database.ConfigFieldProcess, "process"},
			{database.ConfigFieldPoll, "poll"},
			{database.ConfigFieldConcurrency, "concurrency"},
			{database.ConfigFieldLease, "lease"},
			{database.ConfigFieldBackoff, "backoff"},
			{database.ConfigFieldMaxBackoff, "max_backoff"},
			{database.ConfigFieldMaxAttempts, "max_attempts"},
			{database.ConfigFieldRetention, "retention"},
			{database.ConfigFieldCleanup, "cleanup"},
			{database.ConfigFieldStopTimeout, "stop_timeout"},
			{database.ConfigFieldLocking, "locking"},
			{database.ConfigFieldMigrate, "migrate"},
			{database.ConfigFieldBroker, "broker"},
			{database.ConfigFieldTopic, "topic"},
			{database.DefaultConnectionConfigPath, "flam.jobs.defaults.queues.database.connection"},
			{database.DefaultPollConfigPath, "flam.jobs.defaults.queues.database.poll"},
			{database.DefaultConcurrencyConfigPath, "flam.jobs.defaults.queues.database.concurrency"},
			{database.DefaultLeaseConfigPath, "flam.jobs.defaults.queues.database.lease"},
			{database.DefaultBackoffConfigPath, "flam.jobs.defaults.queues.database.backoff"},
			{database.DefaultMaxBackoffConfigPath, "flam.jobs.defaults.queues.database.max_backoff"},
			{database.DefaultMaxAttemptsConfigPath, "flam.jobs.defaults.queues.database.max_attempts"},
			{database.DefaultRetentionConfigPath, "flam.jobs.defaults.queues.database.retention"},
			{database.DefaultCleanupConfigPath, "flam.jobs.defaults.queues.database.cleanup"},
			{database.DefaultStopTimeoutConfigPath, "flam.jobs.defaults.queues.database.stop_timeout"},
			{database.DefaultLockingConfigPath, "flam.jobs.defaults.queues.database.locking"},
			{database.DefaultMigrateConfigPath, "flam.jobs.defaults.queues.database.migrate"},
			{database.DefaultBrokerConfigPath, "flam.jobs.defaults.queues.database.broker"},
			{database.LockingAuto, "auto"},
			{database.LockingSkipLocked, "skip_locked"},
			{database.LockingNone, "none"},
			{database.Table, "flam_jobs"},
			{database.StatePending, "pending"},
			{database.StateRunning, "running"},
			{database.StateDone, "done"},
			{database.StateDead, "dead"},
			{database.ErrorFieldField, "field"},
			{database.ErrorFieldConnection, "connection"},
			{database.ErrorFieldBroker, "broker"},
		}},
		{"broker", [][2]string{
			{broker.Driver, "flam.jobs.queues.driver.broker"},
			{broker.ConfigFieldBroker, "broker"},
			{broker.ConfigFieldTopic, "topic"},
			{broker.ConfigFieldDeadTopic, "dead_topic"},
			{broker.ConfigFieldProcess, "process"},
			{broker.ConfigFieldConcurrency, "concurrency"},
			{broker.ConfigFieldBackoff, "backoff"},
			{broker.ConfigFieldMaxBackoff, "max_backoff"},
			{broker.ConfigFieldMaxAttempts, "max_attempts"},
			{broker.ConfigFieldStopTimeout, "stop_timeout"},
			{broker.DefaultBrokerConfigPath, "flam.jobs.defaults.queues.broker.broker"},
			{broker.DefaultConcurrencyConfigPath, "flam.jobs.defaults.queues.broker.concurrency"},
			{broker.DefaultBackoffConfigPath, "flam.jobs.defaults.queues.broker.backoff"},
			{broker.DefaultMaxBackoffConfigPath, "flam.jobs.defaults.queues.broker.max_backoff"},
			{broker.DefaultMaxAttemptsConfigPath, "flam.jobs.defaults.queues.broker.max_attempts"},
			{broker.DefaultStopTimeoutConfigPath, "flam.jobs.defaults.queues.broker.stop_timeout"},
			{broker.ErrorFieldField, "field"},
			{broker.ErrorFieldBroker, "broker"},
			{broker.ErrorFieldMessage, "message"},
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

	t.Run("should name the job table", func(t *testing.T) {
		testutil.Equal(t, "TableName()", database.Row{}.TableName(), "flam_jobs")
	})
}

func Test_Bundle(t *testing.T) {
	t.Run("should register the factory and the processes, but no driver", func(t *testing.T) {
		b := jobs.NewBundle()
		testutil.Equal(t, "Id()", b.Id(), "flam.jobs")

		a := testutil.NewApp()
		testutil.NoError(t, a.RegisterBundle(b))
		testutil.Equal(t, "calls", a.Calls(), []string{"bundle:flam.jobs", "provider/0", "provider/1"})
	})

	t.Run("should fail when the registration fails", func(t *testing.T) {
		a := testutil.NewApp()
		a.Fail = func(kind string) error {
			if kind == "provider" {
				return errors.New("refused")
			}
			return nil
		}
		if err := a.RegisterBundle(jobs.NewBundle()); err == nil {
			t.Fatal("RegisterBundle() did not fail")
		}
	})

	t.Run("should provide the workers of the queues as processes", func(t *testing.T) {
		e := newEnv(t, options{values: map[string]any{
			jobs.QueueConfigPath + ".b": container.Bag{factory.ConfigFieldDriver: database.Driver},
			jobs.QueueConfigPath + ".a": container.Bag{factory.ConfigFieldDriver: broker.Driver, broker.ConfigFieldBroker: "streams",
				broker.ConfigFieldProcess: "custom"},
			flambroker.BrokerConfigPath + ".streams": container.Bag{
				factory.ConfigFieldDriver: brokerredis.Driver, brokerredis.ConfigFieldMode: brokerredis.ModeStreams,
			},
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
			{"default process id", "b", "jobs-b"},
		} {
			t.Run(tc.name, func(t *testing.T) {
				q, err := e.queues(t).Get(tc.id)
				testutil.NoError(t, err)
				testutil.Equal(t, "Worker()", q.Worker() == byId[tc.process], true)
			})
		}
	})

	t.Run("should fail to provide the processes of an invalid queue", func(t *testing.T) {
		e := newEnv(t, options{queue: container.Bag{database.ConfigFieldPoll: "0s"}})
		_, err := processes(e.app)
		if !errors.Is(err, database.ErrInvalidField) {
			t.Fatalf("processes error = %v, want ErrInvalidField", err)
		}
	})

	t.Run("should run the workers in the kennel", func(t *testing.T) {
		e := newEnv(t, options{queue: container.Bag{}, setups: []func(a *testutil.App){
			func(a *testutil.App) {
				testutil.NoError(t, a.RegisterBundle(watchdog.NewBundle()))
				testutil.NoError(t, a.RegisterBundle(loggers.NewBundle()))
			},
		}})
		testutil.NoError(t, e.app.Invoke(func(k flam.IKennel) {
			testutil.Equal(t, "Available()", k.Available(), []string{"jobs-main"})
		}))
	})

	t.Run("should close the queue factory", func(t *testing.T) {
		e := newEnv(t, options{queue: container.Bag{}})
		q := e.queue(t)
		testutil.NoError(t, jobs.NewBundle().(flam.IClosableBundle).Close(e.app))
		_, err := q.Enqueue(context.Background(), "kind", nil)
		testutil.Error(t, err, jobs.ErrClosed, "unable to enqueue job: job queue closed",
			map[string]any{"id": "main", "kind": "kind"})
	})

	t.Run("should fail to close without a configuration", func(t *testing.T) {
		a := testutil.NewApp()
		testutil.NoError(t, a.RegisterBundle(jobs.NewBundle()))
		if err := jobs.NewBundle().(flam.IClosableBundle).Close(a); err == nil {
			t.Fatal("Close() did not fail")
		}
	})

	t.Run("should refuse the configurations of an unknown driver, or of none", func(t *testing.T) {
		for _, tc := range []struct {
			name   string
			fields container.Bag
		}{
			{"unknown driver", container.Bag{factory.ConfigFieldDriver: "other"}},
			{"no driver", container.Bag{database.ConfigFieldConnection: "main"}},
		} {
			t.Run(tc.name, func(t *testing.T) {
				e := newEnv(t, options{values: map[string]any{jobs.QueueConfigPath + ".main": tc.fields}})
				_, err := e.queues(t).Get("main")
				if !errors.Is(err, factory.ErrNoCreator) {
					t.Fatalf("Get() = %v, want ErrNoCreator", err)
				}
			})
		}
	})
}

func Test_Queues_Bundle(t *testing.T) {
	t.Run("should register the bundle of every queue driver", func(t *testing.T) {
		b := queues.NewBundle()
		testutil.Equal(t, "Id()", b.Id(), "flam.jobs.queues")
		app := testutil.NewApp()
		testutil.NoError(t, b.Register(app))
		for _, id := range []string{"flam.jobs.queues.database", "flam.jobs.queues.broker"} {
			t.Run(id, func(t *testing.T) {
				testutil.Equal(t, "HasBundle()", app.HasBundle(id), true)
			})
		}
	})
}

func Test_Driver_Bundles(t *testing.T) {
	for _, tc := range []struct {
		name   string
		bundle flam.IBundle
		id     string
	}{
		{"database", database.NewBundle(), "flam.jobs.queues.database"},
		{"broker", broker.NewBundle(), "flam.jobs.queues.broker"},
	} {
		t.Run("should register the creator of the "+tc.name+" driver", func(t *testing.T) {
			testutil.Equal(t, "Id()", tc.bundle.Id(), tc.id)
			a := testutil.NewApp()
			testutil.NoError(t, a.RegisterBundle(tc.bundle))
			testutil.Equal(t, "calls", a.Calls(), []string{"bundle:" + tc.id, "provider/1"})
		})
	}
}
