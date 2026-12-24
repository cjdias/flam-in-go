// Command database traces the statements of the gorm database connections
// of flam with the gorm plugin of the tracing feature: each statement run
// with a context runs within a client span, a child of the span of that
// context, named by its operation and table, such as "gorm.query users",
// and holding its SQL text, its values left out.
//
// Run it from the root of the repository:
//
//	go run ./examples/tracing/database
//
// It needs no external service: the database is a SQLite file in a
// temporary directory, removed at the end. The spans are printed by an
// exporter driver of the example as they end.
package main

import (
	"context"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"strings"

	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/trace"
	"go.uber.org/dig"

	"github.com/cjdias/flam-in-go/pkg/flam"
	"github.com/cjdias/flam-in-go/pkg/flam/app"
	"github.com/cjdias/flam-in-go/pkg/flam/container"
	"github.com/cjdias/flam-in-go/pkg/flam/database"
	"github.com/cjdias/flam-in-go/pkg/flam/database/configs"
	"github.com/cjdias/flam-in-go/pkg/flam/database/dialects"
	"github.com/cjdias/flam-in-go/pkg/flam/database/dialects/sqlite"
	"github.com/cjdias/flam-in-go/pkg/flam/factory"
	"github.com/cjdias/flam-in-go/pkg/flam/tracing"
	tracingdatabase "github.com/cjdias/flam-in-go/pkg/flam/tracing/database"
)

// consoleDriver is the driver name of the exporter driver of the example.
const consoleDriver = "example.tracing.exporters.driver.console"

// user is the model of the table the example works on.
type user struct {
	ID   uint
	Name string
}

// consoleExporter prints the spans as they end (see the provider example
// for the details of an exporter driver).
type consoleExporter struct{ id string }

// Id returns the id of the exporter in the factory.
func (e *consoleExporter) Id() string { return e.id }

// ExportSpans prints each span with its parent and its attributes, such
// as the SQL text at db.query.text, and the rows affected.
func (e *consoleExporter) ExportSpans(_ context.Context, spans []sdktrace.ReadOnlySpan) error {
	for _, s := range spans {
		parent := "none (root)"
		if s.Parent().IsValid() {
			parent = s.Parent().SpanID().String()
		}
		fmt.Printf("     span %q kind=%s id=%s parent=%s\n", s.Name(), s.SpanKind(), s.SpanContext().SpanID(), parent)
		var attrs []string
		for _, kv := range s.Attributes() {
			attrs = append(attrs, string(kv.Key)+"="+kv.Value.String())
		}
		if len(attrs) > 0 {
			fmt.Println("       " + strings.Join(attrs, " | "))
		}
	}
	return nil
}

// Shutdown is called once, when the provider shuts down.
func (e *consoleExporter) Shutdown(context.Context) error { return nil }

// consoleCreator creates the exporters of the driver.
type consoleCreator struct{}

// Accept reports whether the configuration names the driver.
func (consoleCreator) Accept(bag flam.IBag) bool {
	return bag.String(factory.ConfigFieldDriver) == consoleDriver
}

// Create returns the exporter of the configuration.
func (consoleCreator) Create(bag flam.IBag) (flam.ITracingExporter, error) {
	return &consoleExporter{id: bag.String(factory.ConfigFieldId)}, nil
}

func main() {
	if err := run(); err != nil {
		log.Fatal(err)
	}
}

// run holds the body of the example, so that its deferred calls, such as
// the removal of the temporary directory, run before the program exits.
func run() error {
	dir, err := os.MkdirTemp("", "flam-tracing-database-")
	if err != nil {
		return err
	}
	defer func() { _ = os.RemoveAll(dir) }()

	a := app.New(configuration(dir))
	defer func() {
		if err := a.Close(); err != nil {
			log.Println("close:", err)
		}
	}()
	for _, b := range []flam.IBundle{
		database.NewBundle(), configs.NewBundle(), dialects.NewBundle(),
		// The tracer provider, then the bundle decorating the creators of
		// the database connections, so that each connection they create
		// has the plugin. Without the bundle, the plugin is added to a
		// connection, or any gorm.DB, with:
		//
		//	err := conn.Use(tracingdatabase.NewPlugin(provider))
		tracing.NewBundle(), tracingdatabase.NewBundle(),
	} {
		if err := a.RegisterBundle(b); err != nil {
			return err
		}
	}
	if err := a.Provide(func() flam.ITracingExporterCreator { return consoleCreator{} },
		dig.Group(tracing.ExporterCreatorGroup)); err != nil {
		return err
	}
	if err := a.Boot(); err != nil {
		return err
	}

	return a.Invoke(func(provider trace.TracerProvider, connections flam.IDatabaseConnectionFactory) error {
		db, err := connections.Get("main")
		if err != nil {
			return err
		}
		tracer := provider.Tracer("example.com/shop/users")

		// A statement run with a context holding no span is the root of
		// a trace of its own.
		fmt.Println("1. creating the table, with a context holding no span: a root span")
		if err := db.WithContext(context.Background()).
			Exec("CREATE TABLE users (id INTEGER PRIMARY KEY, name TEXT)").Error; err != nil {
			return err
		}

		// Within a span of the application, the statements given its
		// context are its children, as are those of a handler given the
		// context of its request, traced by the REST middleware.
		fmt.Println("2. statements run with the context of the \"register user\" span are its children")
		ctx, span := tracer.Start(context.Background(), "register user")
		u := user{Name: "ann"}
		if err := db.WithContext(ctx).Create(&u).Error; err != nil {
			return err
		}
		var found user
		if err := db.WithContext(ctx).First(&found, u.ID).Error; err != nil {
			return err
		}
		if err := db.WithContext(ctx).Model(&found).Update("name", "anna").Error; err != nil {
			return err
		}
		if err := db.WithContext(ctx).Delete(&found).Error; err != nil {
			return err
		}
		span.End()
		fmt.Println("   (the SQL text keeps its placeholders: \"ann\" and the ids are left out)")
		return nil
	})
}

// configuration returns the configuration of the example. In YAML:
//
//	flam:
//	  database:
//	    dialects:
//	      main: {driver: flam.database.dialects.driver.sqlite, path: <dir>/app.db}
//	    connections:
//	      main: {dialect: main}
//	  tracing:
//	    exporters:
//	      console: {driver: example.tracing.exporters.driver.console}
//	    export: [console]
//	    batch: false
func configuration(dir string) flam.IBag {
	values := container.Bag{}
	for path, value := range map[string]any{
		database.DialectConfigPath + ".main": container.Bag{
			factory.ConfigFieldDriver: sqlite.Driver,
			sqlite.ConfigFieldPath:    filepath.Join(dir, "app.db"),
		},
		database.ConnectionConfigPath + ".main": container.Bag{
			database.ConfigFieldDialect: "main",
		},
		tracing.ExporterConfigPath + ".console": container.Bag{
			factory.ConfigFieldDriver: consoleDriver,
		},
		tracing.ExportConfigPath: []any{"console"},
		tracing.BatchConfigPath:  false,
	} {
		if err := values.Set(path, value); err != nil {
			log.Fatal(err)
		}
	}
	return values
}
