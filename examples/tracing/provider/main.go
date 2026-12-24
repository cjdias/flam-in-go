// Command provider walks through the OpenTelemetry tracer provider of
// flam: its configuration (service, resource, sampler, exporters), the
// spans an application starts with it, and an exporter driver written by
// the application, which prints the spans as they end, so that what the
// provider records is visible without a collector.
//
// Run it from the root of the repository:
//
//	go run ./examples/tracing/provider
//
// It needs no external service. The otlphttp example sends the same
// spans to an OpenTelemetry collector instead.
package main

import (
	"context"
	"errors"
	"fmt"
	"log"
	"strings"
	"time"

	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/trace"
	"go.uber.org/dig"

	"github.com/cjdias/flam-in-go/pkg/flam"
	"github.com/cjdias/flam-in-go/pkg/flam/app"
	"github.com/cjdias/flam-in-go/pkg/flam/container"
	"github.com/cjdias/flam-in-go/pkg/flam/factory"
	"github.com/cjdias/flam-in-go/pkg/flam/tracing"
	"github.com/cjdias/flam-in-go/pkg/flam/tracing/exporters"
	"github.com/cjdias/flam-in-go/pkg/flam/tracing/exporters/none"
)

// consoleDriver is the driver name of the exporter driver of the example,
// held by the driver field of the exporter configurations it creates.
const consoleDriver = "example.tracing.exporters.driver.console"

// errCardDeclined is the error recorded on the span of the failed
// payment.
var errCardDeclined = errors.New("card declined")

// consoleExporter is a flam.ITracingExporter: an OpenTelemetry span
// exporter with the id it has in the exporter factory. The provider calls
// ExportSpans with the spans it ended, then Shutdown when the application
// closes.
type consoleExporter struct {
	id string
}

// compile time check that *consoleExporter implements ITracingExporter
var _ flam.ITracingExporter = (*consoleExporter)(nil)

// Id returns the id of the exporter in the factory.
func (e *consoleExporter) Id() string { return e.id }

// ExportSpans prints each span: its name, its trace, its own id and the
// id of its parent, so that the tree can be followed, then its duration,
// status, attributes and events.
func (e *consoleExporter) ExportSpans(_ context.Context, spans []sdktrace.ReadOnlySpan) error {
	for _, s := range spans {
		parent := "none (root)"
		if s.Parent().IsValid() {
			parent = s.Parent().SpanID().String()
		}
		fmt.Printf("   [%s] span %q trace=%s… id=%s parent=%s %s status=%s\n",
			e.id, s.Name(), s.SpanContext().TraceID().String()[:8], s.SpanContext().SpanID(), parent,
			s.EndTime().Sub(s.StartTime()).Round(time.Millisecond), s.Status().Code)
		var attrs []string
		for _, kv := range s.Attributes() {
			attrs = append(attrs, string(kv.Key)+"="+kv.Value.String())
		}
		if len(attrs) > 0 {
			fmt.Println("        attributes:", strings.Join(attrs, " "))
		}
		for _, event := range s.Events() {
			fmt.Println("        event:", event.Name)
		}
	}
	return nil
}

// Shutdown is called once, when the provider shuts down.
func (e *consoleExporter) Shutdown(context.Context) error {
	fmt.Printf("   [%s] exporter shut down\n", e.id)
	return nil
}

// consoleCreator is the flam.ITracingExporterCreator of the driver: the
// exporter factory asks each creator of the tracing.ExporterCreatorGroup
// group whether it accepts a configuration, and has the first that does
// create the exporter.
type consoleCreator struct{}

// Accept reports whether the configuration names the driver.
func (consoleCreator) Accept(bag flam.IBag) bool {
	return bag.String(factory.ConfigFieldDriver) == consoleDriver
}

// Create returns the exporter of the configuration, whose id field holds
// the id of the exporter.
func (consoleCreator) Create(bag flam.IBag) (flam.ITracingExporter, error) {
	return &consoleExporter{id: bag.String(factory.ConfigFieldId)}, nil
}

func main() {
	a := app.New(configuration())
	defer func() {
		// Closing the application shuts the provider down, exporting the
		// spans left, then shutting the exporters down.
		fmt.Println("4. closing: the provider shuts down")
		if err := a.Close(); err != nil {
			log.Println("close:", err)
		}
	}()
	// The tracing bundle provides the trace.TracerProvider and the
	// propagation.TextMapPropagator; the exporters bundle registers the
	// otlphttp and none drivers, each configuring an exporter of its
	// own name.
	for _, b := range []flam.IBundle{tracing.NewBundle(), exporters.NewBundle()} {
		if err := a.RegisterBundle(b); err != nil {
			log.Fatal(err)
		}
	}
	// The driver of the example is provided in the creator group, as the
	// driver bundles of flam do.
	if err := a.Provide(func() flam.ITracingExporterCreator { return consoleCreator{} },
		dig.Group(tracing.ExporterCreatorGroup)); err != nil {
		log.Fatal(err)
	}

	// Booting sets the provider and the propagator as the global ones of
	// OpenTelemetry, for the libraries using otel.Tracer.
	if err := a.Boot(); err != nil {
		log.Fatal(err)
	}

	err := a.Invoke(func(provider trace.TracerProvider) error {
		// A tracer is named after the instrumentation scope, usually the
		// import path of the package starting the spans.
		tracer := provider.Tracer("example.com/shop/checkout")

		fmt.Println("1. a trace of three spans: the children end, and print, first")
		ctx, span := tracer.Start(context.Background(), "checkout",
			trace.WithAttributes(attribute.String("order.id", "A-17")))
		reserve(ctx, tracer)
		charge(ctx, tracer)
		span.End()

		// The global provider is the one of the container, so the spans
		// of a library using otel.Tracer are recorded alike.
		fmt.Println("2. a span started from the global provider of OpenTelemetry")
		_, global := otel.Tracer("example.com/library").Start(context.Background(), "library work")
		global.End()

		// A span that is not recording, such as from the noop provider of
		// a disabled tracing, costs close to nothing, and is never
		// exported. Here every span records, as the sampler is "always".
		fmt.Println("3. the context holds the span, so logs and calls can carry its ids:")
		sc := trace.SpanContextFromContext(ctx)
		fmt.Printf("   trace id %s, span id %s, sampled=%v\n", sc.TraceID(), sc.SpanID(), sc.IsSampled())
		return nil
	})
	if err != nil {
		log.Fatal(err)
	}
}

// reserve is a step of the checkout: a child span of the span of ctx.
func reserve(ctx context.Context, tracer trace.Tracer) {
	_, span := tracer.Start(ctx, "reserve stock")
	defer span.End()
	span.SetAttributes(attribute.Int("items", 3))
	time.Sleep(5 * time.Millisecond)
}

// charge is a failing step: the error is recorded as an event, and the
// status of the span set to an error.
func charge(ctx context.Context, tracer trace.Tracer) {
	_, span := tracer.Start(ctx, "charge card")
	defer span.End()
	span.RecordError(errCardDeclined)
	span.SetStatus(codes.Error, errCardDeclined.Error())
}

// configuration returns the configuration of the example. In YAML:
//
//	flam:
//	  tracing:
//	    enabled: true
//	    service: {name: shop, version: 1.2.0}
//	    resource:
//	      deployment.environment.name: example
//	    sampler: {type: always, parent_based: true}
//	    exporters:
//	      console: {driver: example.tracing.exporters.driver.console}
//	    export: [console, none]
//	    batch: false
func configuration() flam.IBag {
	values := container.Bag{}
	for path, value := range map[string]any{
		// enabled false provides the noop provider instead: no span is
		// recorded, nor exported.
		tracing.EnabledConfigPath: true,
		// The resource describes the program the spans come from.
		tracing.ServiceNameConfigPath:    "shop",
		tracing.ServiceVersionConfigPath: "1.2.0",
		tracing.ResourceConfigPath:       container.Bag{"deployment": container.Bag{"environment": container.Bag{"name": "example"}}},
		// The sampler decides at the start of a trace whether it is
		// recorded: always, never, or ratio with sampler.ratio. A span of
		// a sampled parent is sampled, as parent_based is true, so that a
		// trace is recorded whole across the services.
		tracing.SamplerConfigPath:            tracing.SamplerAlways,
		tracing.SamplerParentBasedConfigPath: true,
		// The exporter of the example, by the driver it provides.
		tracing.ExporterConfigPath + ".console": container.Bag{
			factory.ConfigFieldDriver: consoleDriver,
		},
		// The exporters the provider sends its spans to. Listing none
		// leaves the provider the noop one; "none" records the spans,
		// for the trace ids of the logs, but exports them nowhere.
		tracing.ExportConfigPath: []any{"console", none.Id},
		// batch false exports each span as it ends, so that they print
		// in order; production keeps the default, true, exporting in
		// batches in the background.
		tracing.BatchConfigPath: false,
	} {
		if err := values.Set(path, value); err != nil {
			log.Fatal(err)
		}
	}
	return values
}
