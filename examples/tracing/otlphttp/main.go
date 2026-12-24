// Command otlphttp sends the spans of a flam application to an
// OpenTelemetry collector, or any backend receiving OTLP over HTTP, such
// as Jaeger, Grafana Tempo or an observability vendor, with the otlphttp
// exporter driver.
//
// Run it from the root of the repository, with the host and port of the
// OTLP/HTTP receiver of a collector in FLAM_EXAMPLE_OTLP_ENDPOINT:
//
//	FLAM_EXAMPLE_OTLP_ENDPOINT=localhost:4318 go run ./examples/tracing/otlphttp
//
// A local Jaeger, whose UI then shows the trace at http://localhost:16686,
// receives OTLP/HTTP on port 4318:
//
//	docker run --rm -p 16686:16686 -p 4318:4318 jaegertracing/jaeger:latest
//
// Without the variable, the example prints these instructions and exits.
package main

import (
	"context"
	"fmt"
	"log"
	"os"
	"time"

	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/trace"

	"github.com/cjdias/flam-in-go/pkg/flam"
	"github.com/cjdias/flam-in-go/pkg/flam/app"
	"github.com/cjdias/flam-in-go/pkg/flam/container"
	"github.com/cjdias/flam-in-go/pkg/flam/factory"
	"github.com/cjdias/flam-in-go/pkg/flam/tracing"
	"github.com/cjdias/flam-in-go/pkg/flam/tracing/exporters"
	"github.com/cjdias/flam-in-go/pkg/flam/tracing/exporters/otlphttp"
)

// endpointEnv is the environment variable holding the host and port of
// the collector.
const endpointEnv = "FLAM_EXAMPLE_OTLP_ENDPOINT"

func main() {
	endpoint := os.Getenv(endpointEnv)
	if endpoint == "" {
		fmt.Println("This example sends spans to an OpenTelemetry collector over OTLP/HTTP.")
		fmt.Println("Set " + endpointEnv + " to the host and port of its receiver, such as:")
		fmt.Println()
		fmt.Println("  docker run --rm -p 16686:16686 -p 4318:4318 jaegertracing/jaeger:latest")
		fmt.Println("  " + endpointEnv + "=localhost:4318 go run ./examples/tracing/otlphttp")
		fmt.Println()
		fmt.Println("then look for the \"shop\" service at http://localhost:16686.")
		return
	}

	a := app.New(configuration(endpoint))
	// Closing the application shuts the provider down, exporting the
	// spans still in the batch, within the shutdown timeout. An export
	// failing, such as when the collector cannot be reached, is retried
	// within the timeout of the exporter, then reported to the error
	// handler of OpenTelemetry: it never fails the application.
	defer func() {
		fmt.Println("3. closing: the spans left in the batch are exported")
		if err := a.Close(); err != nil {
			log.Println("close:", err)
		}
	}()
	// The exporters bundle registers the otlphttp driver, along with the
	// none one.
	for _, b := range []flam.IBundle{tracing.NewBundle(), exporters.NewBundle()} {
		if err := a.RegisterBundle(b); err != nil {
			log.Fatal(err)
		}
	}
	if err := a.Boot(); err != nil {
		log.Fatal(err)
	}

	err := a.Invoke(func(provider trace.TracerProvider) {
		tracer := provider.Tracer("example.com/shop/checkout")
		fmt.Println("1. recording a trace of three spans")
		ctx, span := tracer.Start(context.Background(), "checkout",
			trace.WithAttributes(attribute.String("order.id", "A-17")))
		for _, step := range []string{"reserve stock", "charge card"} {
			_, child := tracer.Start(ctx, step)
			time.Sleep(10 * time.Millisecond)
			child.End()
		}
		span.End()
		fmt.Println("2. trace id:", span.SpanContext().TraceID())
	})
	if err != nil {
		log.Fatal(err)
	}
}

// configuration returns the configuration of the example. In YAML:
//
//	flam:
//	  tracing:
//	    service: {name: shop, version: 1.2.0}
//	    exporters:
//	      collector:
//	        driver: flam.tracing.exporters.driver.otlphttp
//	        endpoint: <endpoint>
//	        insecure: true
//	        timeout: 5s
//	        compression: gzip
//	    export: [collector]
//	    batch: true
//	    shutdown_timeout: 5s
func configuration(endpoint string) flam.IBag {
	values := container.Bag{}
	for path, value := range map[string]any{
		tracing.ServiceNameConfigPath:    "shop",
		tracing.ServiceVersionConfigPath: "1.2.0",
		tracing.ExporterConfigPath + ".collector": container.Bag{
			factory.ConfigFieldDriver: otlphttp.Driver,
			// The host and port of the collector; the path of the URL
			// defaults to /v1/traces. Left empty, the endpoint is read
			// from OTEL_EXPORTER_OTLP_ENDPOINT, as the headers are.
			otlphttp.ConfigFieldEndpoint: endpoint,
			// Plain HTTP, as a local collector serves; production sends
			// over HTTPS, with a headers bag for its authentication.
			otlphttp.ConfigFieldInsecure:    true,
			otlphttp.ConfigFieldTimeout:     "5s",
			otlphttp.ConfigFieldCompression: otlphttp.CompressionGzip,
		},
		tracing.ExportConfigPath: []any{"collector"},
		// Batches, sent in the background: the production setting.
		tracing.BatchConfigPath:           true,
		tracing.ShutdownTimeoutConfigPath: "5s",
	} {
		if err := values.Set(path, value); err != nil {
			log.Fatal(err)
		}
	}
	return values
}
