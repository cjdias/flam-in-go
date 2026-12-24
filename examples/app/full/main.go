// Command full shows the full application of flam: full.New returns the
// application of app.New, with its core bundles, plus every opt-in
// feature of flam and its drivers (database, migration, mongo, redis,
// lock, ratelimit, cache, translator, validator, secrets, client, broker,
// jobs, outbox, scheduler, tracing, metrics, rest, grpc, health, the slog
// bridge and the watchdog), the command feature excepted. The example
// lists the bundles it registers, then uses a few features together with
// configuration only: a SQLite database, a translator, a validator, the
// slog bridge, and a process run by the kennel of the watchdog.
//
// Run it from the root of the repository:
//
//	go run ./examples/app/full
//
// It needs no external service: the SQLite database file lives in a
// temporary directory, removed at the end. A feature that is not
// configured costs nothing at run time: its factory is only created when
// something asks for it, and the servers only run when configured.
package main

import (
	"context"
	"fmt"
	"log"
	"log/slog"
	"os"
	"path/filepath"

	"go.uber.org/dig"

	"github.com/cjdias/flam-in-go/pkg/flam"
	"github.com/cjdias/flam-in-go/pkg/flam/app/full"
	"github.com/cjdias/flam-in-go/pkg/flam/container"
	"github.com/cjdias/flam-in-go/pkg/flam/database"
	"github.com/cjdias/flam-in-go/pkg/flam/database/dialects/sqlite"
	"github.com/cjdias/flam-in-go/pkg/flam/factory"
	flamlog "github.com/cjdias/flam-in-go/pkg/flam/log"
	"github.com/cjdias/flam-in-go/pkg/flam/log/slogbridge"
	"github.com/cjdias/flam-in-go/pkg/flam/log/streams/console"
	"github.com/cjdias/flam-in-go/pkg/flam/translator"
	"github.com/cjdias/flam-in-go/pkg/flam/translator/translators/english"
	"github.com/cjdias/flam-in-go/pkg/flam/validator/parsers/standard"
	validatorstandard "github.com/cjdias/flam-in-go/pkg/flam/validator/validators/standard"
	"github.com/cjdias/flam-in-go/pkg/flam/watchdog"
)

// note is a record of the database, a gorm model.
type note struct {
	ID   uint   `gorm:"primaryKey"`
	Text string `validate:"required,min=3" paramId:"1"`
}

// config is the configuration of the example, given to full.New. It is
// the equivalent of this YAML, the path of the database being in a
// temporary directory:
//
//	flam:
//	  log:
//	    streams:
//	      console: {driver: flam.log.streams.driver.console, channels: [app]}
//	    flusher:
//	      period: 20ms
//	    slog:
//	      channel: app
//	  database:
//	    dialects:
//	      main: {driver: flam.database.dialects.driver.sqlite, path: /tmp/.../notes.db}
//	    connections:
//	      main: {dialect: main}
//	  translator:
//	    translators:
//	      en:
//	        translations:
//	          saved: "{0} notes saved"
//	  validator:
//	    defaults:
//	      parsers:
//	        standard: {translator: en}
func config(dir string) container.Bag {
	return container.Bag{
		// A console log stream for the "app" channel, the channel of the
		// slog bridge below.
		flamlog.StreamConfigPath: container.Bag{
			"console": container.Bag{
				factory.ConfigFieldDriver:   console.Driver,
				console.ConfigFieldChannels: []any{"app"},
			},
		},
		flamlog.FlusherPeriodConfigPath: "20ms",
		slogbridge.ChannelConfigPath:    "app",
		// A SQLite dialect, on a file of the temporary directory, and the
		// connection using it.
		database.DialectConfigPath: container.Bag{
			"main": container.Bag{
				factory.ConfigFieldDriver: sqlite.Driver,
				sqlite.ConfigFieldPath:    filepath.Join(dir, "notes.db"),
			},
		},
		database.ConnectionConfigPath: container.Bag{
			"main": container.Bag{database.ConfigFieldDialect: "main"},
		},
		// The English translator, with a text of the application.
		translator.ConfigPath: container.Bag{
			english.Id: container.Bag{
				translator.ConfigFieldTranslations: container.Bag{"saved": "{0} notes saved"},
			},
		},
		// The messages of the validation failures, in English.
		standard.DefaultTranslatorConfigPath: english.Id,
	}
}

// report is a process of the application, run by the kennel: it counts
// the notes, then ends. With full.New, the REST and gRPC servers, the
// scheduler, the job workers and the outbox relays are processes of the
// kennel too, run when configured.
type report struct {
	conn   flam.IDatabaseConnection
	tr     flam.ITranslator
	logger *slog.Logger
}

func (report) Id() string      { return "report" }
func (report) IsRunning() bool { return false }
func (report) Close() error    { return nil }

func (r report) Run(ctx context.Context) error {
	var count int64
	if err := r.conn.Model(&note{}).Count(&count).Error; err != nil {
		return err
	}
	text, err := r.tr.T("saved", r.tr.FmtNumber(float64(count), 0))
	if err != nil {
		return err
	}
	fmt.Println("   report process:", text)
	// The slog bridge writes to the flam logger, on its channel.
	r.logger.InfoContext(ctx, "report done", "notes", count)
	return nil
}

func main() {
	dir, err := os.MkdirTemp("", "flam-full-*")
	if err != nil {
		log.Fatal(err)
	}
	// Deferred first, so that it runs last, after the application closed
	// the database.
	defer func() { _ = os.RemoveAll(dir) }()

	// full.New registers the full bundle after the core bundles. A
	// failure to register it would be kept, failing Boot and Run.
	a := full.New(config(dir))
	defer func() {
		if err := a.Close(); err != nil {
			log.Println("close:", err)
		}
	}()

	// The bundles registered, by id. The full bundle registers each
	// feature followed by its drivers, the watchdog last, as running the
	// kennel blocks while its processes run: register the bundles of the
	// application before full.NewBundle on an app.New application rather
	// than after full.New when they are runnable, or give the kennel
	// their long running work as processes, as below.
	fmt.Println("1. bundles registered by full.New:")
	for _, id := range []string{
		"flam.clock", "flam.pubsub", "flam.trigger", "flam.disk", "flam.config", "flam.log", // core
		"flam.full", "flam.database", "flam.migration", "flam.mongo", "flam.redis", "flam.lock",
		"flam.ratelimit", "flam.cache", "flam.translator", "flam.validator", "flam.secrets",
		"flam.client", "flam.broker", "flam.jobs", "flam.outbox", "flam.scheduler", "flam.log.slog",
		"flam.tracing", "flam.metrics", "flam.rest", "flam.grpc", "flam.health", "flam.watchdog",
		"flam.command",
	} {
		fmt.Printf("   %-16s %v\n", id, a.HasBundle(id))
	}
	fmt.Println("   (flam.command is left out: it reads the arguments of the program;")
	fmt.Println("   register command.NewBundle to run commands)")

	// The process of the application, built from values of the features.
	if err := a.Provide(func(dbs flam.IDatabaseConnectionFactory, trs flam.ITranslatorFactory, logger *slog.Logger) (flam.IWatchdogProcess, error) {
		conn, err := dbs.Get("main")
		if err != nil {
			return nil, err
		}
		tr, err := trs.Get(english.Id)
		if err != nil {
			return nil, err
		}
		return report{conn: conn, tr: tr, logger: logger}, nil
	}, dig.Group(watchdog.ProcessGroup)); err != nil {
		log.Fatal(err)
	}

	// Boot boots every bundle, checking the configuration.
	if err := a.Boot(); err != nil {
		log.Fatal(err)
	}
	fmt.Println("2. booted")

	// The features are used through their factories, taken from the
	// container.
	if err := a.Invoke(useFeatures); err != nil {
		log.Fatal(err)
	}

	// Run runs the runnable bundles, the watchdog last, which runs the
	// report process until it ends.
	fmt.Println("4. running")
	if err := a.Run(); err != nil {
		log.Fatal(err)
	}
	fmt.Println("5. the run ended")
}

// useFeatures validates notes and saves the valid ones in the database.
func useFeatures(dbs flam.IDatabaseConnectionFactory, validators flam.IValidatorFactory) error {
	// Get opens the connection on first use, and keeps it.
	conn, err := dbs.Get("main")
	if err != nil {
		return err
	}
	if err := conn.AutoMigrate(&note{}); err != nil {
		return err
	}

	// The default validator, of id "standard", configured by its driver.
	v, err := validators.Get(validatorstandard.Id)
	if err != nil {
		return err
	}
	fmt.Println("3. validating and saving notes:")
	for _, n := range []note{{Text: "buy milk"}, {Text: "no"}, {Text: "call Ann"}} {
		if failures := v.Validate(&n); failures != nil {
			for _, f := range failures.([]flam.ValidationError) {
				fmt.Printf("   %q refused: %s\n", n.Text, f.ErrorMessage)
			}
			continue
		}
		if err := conn.Create(&n).Error; err != nil {
			return err
		}
		fmt.Printf("   %q saved with id %d\n", n.Text, n.ID)
	}
	return nil
}
