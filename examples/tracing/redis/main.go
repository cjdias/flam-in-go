// Command redis traces the commands of the Redis connections of flam with
// the go-redis hook of the tracing feature: each command runs within a
// client span, a child of the span of its context, named by the command,
// such as "redis.get", and each pipeline or transaction within a
// "redis.pipeline" span. The arguments of the commands are left out, as
// they may hold private data.
//
// Run it from the root of the repository:
//
//	go run ./examples/tracing/redis
//
// It needs no external service: the Redis server is in-process, through
// the mini driver. The spans are printed by an exporter driver of the
// example as they end.
package main

import (
	"context"
	"errors"
	"fmt"
	"log"
	"strings"

	goredis "github.com/redis/go-redis/v9"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/trace"
	"go.uber.org/dig"

	"github.com/cjdias/flam-in-go/pkg/flam"
	"github.com/cjdias/flam-in-go/pkg/flam/app"
	"github.com/cjdias/flam-in-go/pkg/flam/container"
	"github.com/cjdias/flam-in-go/pkg/flam/factory"
	"github.com/cjdias/flam-in-go/pkg/flam/redis"
	"github.com/cjdias/flam-in-go/pkg/flam/redis/connections"
	"github.com/cjdias/flam-in-go/pkg/flam/redis/connections/mini"
	"github.com/cjdias/flam-in-go/pkg/flam/tracing"
	tracingredis "github.com/cjdias/flam-in-go/pkg/flam/tracing/redis"
)

// consoleDriver is the driver name of the exporter driver of the example.
const consoleDriver = "example.tracing.exporters.driver.console"

// consoleExporter prints the spans as they end (see the provider example
// for the details of an exporter driver).
type consoleExporter struct{ id string }

// Id returns the id of the exporter in the factory.
func (e *consoleExporter) Id() string { return e.id }

// ExportSpans prints each span with its parent, status and attributes.
func (e *consoleExporter) ExportSpans(_ context.Context, spans []sdktrace.ReadOnlySpan) error {
	for _, s := range spans {
		parent := "none (root)"
		if s.Parent().IsValid() {
			parent = s.Parent().SpanID().String()
		}
		fmt.Printf("     span %q kind=%s id=%s parent=%s status=%s\n",
			s.Name(), s.SpanKind(), s.SpanContext().SpanID(), parent, s.Status().Code)
		var attrs []string
		for _, kv := range s.Attributes() {
			attrs = append(attrs, string(kv.Key)+"="+kv.Value.String())
		}
		if len(attrs) > 0 {
			fmt.Println("       " + strings.Join(attrs, " "))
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
	a := app.New(configuration())
	defer func() {
		if err := a.Close(); err != nil {
			log.Println("close:", err)
		}
	}()
	for _, b := range []flam.IBundle{
		redis.NewBundle(), connections.NewBundle(),
		// The tracer provider, then the bundle decorating the creators of
		// the redis connections, so that each connection they create has
		// the hook. Without the bundle, the hook is added to a
		// connection, or any go-redis client, with:
		//
		//	conn.AddHook(tracingredis.NewHook(provider))
		tracing.NewBundle(), tracingredis.NewBundle(),
	} {
		if err := a.RegisterBundle(b); err != nil {
			log.Fatal(err)
		}
	}
	if err := a.Provide(func() flam.ITracingExporterCreator { return consoleCreator{} },
		dig.Group(tracing.ExporterCreatorGroup)); err != nil {
		log.Fatal(err)
	}
	if err := a.Boot(); err != nil {
		log.Fatal(err)
	}

	err := a.Invoke(func(provider trace.TracerProvider, conns flam.IRedisConnectionFactory) error {
		conn, err := conns.Get("cache")
		if err != nil {
			return err
		}
		tracer := provider.Tracer("example.com/shop/sessions")
		ctx, span := tracer.Start(context.Background(), "load session")

		// 1. Each command given the context of the span is its child.
		// The first command opens a connection of the pool, whose
		// handshake is traced too, as a child of that command.
		fmt.Println("1. commands run with the context of the \"load session\" span")
		if err := conn.Set(ctx, "session:ann", "token-secret", 0).Err(); err != nil {
			return err
		}
		if _, err := conn.Get(ctx, "session:ann").Result(); err != nil {
			return err
		}

		// 2. A missing key answers redis.Nil, which is not a failure:
		// the span keeps an unset status.
		fmt.Println("2. a missing key (redis.Nil) is not an error of the span")
		if err := conn.Get(ctx, "session:bob").Err(); !errors.Is(err, goredis.Nil) {
			return fmt.Errorf("unexpected: %w", err)
		}

		// 3. A pipeline sends its commands at once: one span for all of
		// them, holding their number.
		fmt.Println("3. a pipeline is one \"redis.pipeline\" span")
		if _, err := conn.Pipelined(ctx, func(pipe goredis.Pipeliner) error {
			pipe.Incr(ctx, "visits")
			pipe.Expire(ctx, "session:ann", 0)
			return nil
		}); err != nil {
			return err
		}

		// 4. A command of the wrong type fails: its span is an error.
		fmt.Println("4. a failing command sets the span status to an error")
		_ = conn.LPush(ctx, "visits", "x").Err()

		fmt.Println("5. the parent span ends last")
		span.End()
		fmt.Println("   (the value \"token-secret\" appears in no span)")
		return nil
	})
	if err != nil {
		log.Fatal(err)
	}
}

// configuration returns the configuration of the example. In YAML:
//
//	flam:
//	  redis:
//	    connections:
//	      cache: {driver: flam.redis.connections.driver.mini, protocol: 2, disable_identity: true}
//	  tracing:
//	    exporters:
//	      console: {driver: example.tracing.exporters.driver.console}
//	    export: [console]
//	    batch: false
func configuration() flam.IBag {
	values := container.Bag{}
	for path, value := range map[string]any{
		// The handshake go-redis runs when it opens a connection is
		// traced too, and miniredis does not know all of its commands:
		// protocol 2 (RESP2) leaves out CLIENT MAINT_NOTIFICATIONS, and
		// disable_identity leaves out CLIENT SETINFO, so that their
		// failures do not show as error spans. A real Redis server needs
		// neither.
		redis.ConnectionConfigPath + ".cache": container.Bag{
			factory.ConfigFieldDriver:        mini.Driver,
			redis.ConfigFieldProtocol:        2,
			redis.ConfigFieldDisableIdentity: true,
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
