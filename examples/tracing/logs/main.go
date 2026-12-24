// Command logs correlates the logs of a flam application with its traces:
// an entry logged with the context of a span carries the ids of its trace
// and span, so that a log backend links it to the trace, and a trace
// backend shows the logs of a span.
//
// Run it from the root of the repository:
//
//	go run ./examples/tracing/logs
//
// It needs no external service. The spans are recorded with the "none"
// exporter, which exports them nowhere: the trace ids written to the logs
// are the reason to record them.
package main

import (
	"context"
	"fmt"
	"log"

	"go.opentelemetry.io/otel/trace"

	"github.com/cjdias/flam-in-go/pkg/flam"
	"github.com/cjdias/flam-in-go/pkg/flam/app"
	"github.com/cjdias/flam-in-go/pkg/flam/container"
	"github.com/cjdias/flam-in-go/pkg/flam/factory"
	flamlog "github.com/cjdias/flam-in-go/pkg/flam/log"
	"github.com/cjdias/flam-in-go/pkg/flam/log/serializers/json"
	"github.com/cjdias/flam-in-go/pkg/flam/log/streams/console"
	"github.com/cjdias/flam-in-go/pkg/flam/tracing"
	"github.com/cjdias/flam-in-go/pkg/flam/tracing/exporters"
	"github.com/cjdias/flam-in-go/pkg/flam/tracing/exporters/none"
)

func main() {
	a := app.New(configuration())
	defer func() {
		if err := a.Close(); err != nil {
			log.Println("close:", err)
		}
	}()
	for _, b := range []flam.IBundle{tracing.NewBundle(), exporters.NewBundle()} {
		if err := a.RegisterBundle(b); err != nil {
			log.Fatal(err)
		}
	}
	// Booting creates the console stream of the configuration.
	if err := a.Boot(); err != nil {
		log.Fatal(err)
	}

	// The logger of the container is also a flam.IContextLogger: its
	// *Context methods take the context of the entry, and add to it the
	// fields extracted from the context. The log bundle provides the
	// extractor of the ids of the OpenTelemetry span of the context.
	err := a.Invoke(func(provider trace.TracerProvider, logger flam.IContextLogger) error {
		tracer := provider.Tracer("example.com/shop/orders")

		fmt.Println("1. an entry logged outside of any span has no trace id")
		logger.SignalInfoContext(context.Background(), "shop", "shop opened")
		if err := logger.Flush(); err != nil {
			return err
		}

		fmt.Println("2. entries logged within a span carry its trace and span ids")
		ctx, span := tracer.Start(context.Background(), "place order")
		sc := span.SpanContext()
		fmt.Printf("   (the span: trace id %s, span id %s)\n", sc.TraceID(), sc.SpanID())
		logger.SignalInfoContext(ctx, "shop", "order placed", container.Bag{"order": "A-17"})

		// A child span shares the trace id, with a span id of its own.
		child, childSpan := tracer.Start(ctx, "charge card")
		logger.SignalWarningContext(child, "shop", "payment retried")
		childSpan.End()
		span.End()

		// The logger keeps its entries until flushed, every second by
		// default, and when the application closes: flush now, so that
		// they print here.
		return logger.Flush()
	})
	if err != nil {
		log.Fatal(err)
	}
}

// configuration returns the configuration of the example. In YAML:
//
//	flam:
//	  log:
//	    streams:
//	      console: {driver: flam.log.streams.driver.console, serializer: json, level: info, channels: ["*"]}
//	    context:
//	      trace_id: trace_id
//	      span_id: span_id
//	  tracing:
//	    service: {name: shop}
//	    export: [none]
func configuration() flam.IBag {
	values := container.Bag{}
	for path, value := range map[string]any{
		// A console stream writing JSON to the standard output.
		flamlog.StreamConfigPath + ".console": container.Bag{
			factory.ConfigFieldDriver:     console.Driver,
			console.ConfigFieldSerializer: json.Id,
			console.ConfigFieldLevel:      "info",
			// A stream writes the entries of the channels it lists
			// only, "*" listing them all.
			console.ConfigFieldChannels: []any{flamlog.AllChannels},
		},
		// The fields the ids are written at, here their defaults; an
		// empty field leaves its id out.
		flamlog.TraceIdFieldConfigPath: flamlog.ContextFieldTraceId,
		flamlog.SpanIdFieldConfigPath:  flamlog.ContextFieldSpanId,
		// The spans must be recorded for their ids to be valid: listing
		// no exporter would leave the provider the noop one, whose spans
		// have no ids. The "none" exporter records them, and drops them.
		tracing.ServiceNameConfigPath: "shop",
		tracing.ExportConfigPath:      []any{none.Id},
	} {
		if err := values.Set(path, value); err != nil {
			log.Fatal(err)
		}
	}
	return values
}
