// Command telemetry shows the tracing and the metrics of the flam clients:
// when the container provides the tracer provider of the tracing feature
// and the Prometheus registry of the metrics feature, each attempt of a
// request runs within a client span, whose context is sent to the server
// in the "traceparent" header, so that the server continues the trace,
// and is counted and timed on the flam_client_* metrics.
//
// Run it from the root of the repository:
//
//	go run ./examples/client/telemetry
//
// It needs no external service: the service called is an httptest server
// started by the example. The spans are printed by an exporter driver of
// the example as they end.
package main

import (
	"context"
	"fmt"
	"log"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"

	"github.com/prometheus/client_golang/prometheus"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/trace"
	"go.uber.org/dig"

	"github.com/cjdias/flam-in-go/pkg/flam"
	"github.com/cjdias/flam-in-go/pkg/flam/app"
	"github.com/cjdias/flam-in-go/pkg/flam/client"
	"github.com/cjdias/flam-in-go/pkg/flam/client/clients"
	"github.com/cjdias/flam-in-go/pkg/flam/client/clients/standard"
	"github.com/cjdias/flam-in-go/pkg/flam/container"
	"github.com/cjdias/flam-in-go/pkg/flam/factory"
	"github.com/cjdias/flam-in-go/pkg/flam/metrics"
	"github.com/cjdias/flam-in-go/pkg/flam/tracing"
)

// consoleDriver is the driver name of the exporter driver of the example.
const consoleDriver = "example.tracing.exporters.driver.console"

// consoleExporter prints the spans as they end (see the tracing provider
// example for the details of an exporter driver).
type consoleExporter struct{ id string }

// Id returns the id of the exporter in the factory.
func (e *consoleExporter) Id() string { return e.id }

// ExportSpans prints each span with its ids, status and attributes.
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
	if err := run(); err != nil {
		log.Fatal(err)
	}
}

// run holds the body of the example, so that its deferred calls, such as
// stopping the server, run before the program exits.
func run() error {
	// The service prints the traceparent header it receives, and fails
	// its first request, so that the client retries it.
	var requests atomic.Int32
	service := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		fmt.Println("   server: received traceparent", req.Header.Get("traceparent"))
		if requests.Add(1) == 1 {
			w.WriteHeader(http.StatusBadGateway)
			return
		}
		w.WriteHeader(http.StatusOK)
	}))
	defer service.Close()

	a := app.New(configuration(service.URL))
	defer func() {
		if err := a.Close(); err != nil {
			log.Println("close:", err)
		}
	}()
	// With the tracing and metrics bundles registered, the clients find
	// the tracer provider, the propagator and the registerer in the
	// container, and use them unless their tracing or metrics field is
	// false.
	for _, b := range []flam.IBundle{
		client.NewBundle(), clients.NewBundle(),
		tracing.NewBundle(), metrics.NewBundle(),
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

	return a.Invoke(func(provider trace.TracerProvider, clientFactory flam.IClientFactory, gatherer prometheus.Gatherer) error {
		c, err := clientFactory.Get("inventory")
		if err != nil {
			return err
		}

		// The request is sent within a span of the application: the
		// spans of its attempts are its children, and the server
		// receives the trace id of that trace, with the span id of the
		// attempt.
		fmt.Println("1. a request, failing once then retried, within the \"restock\" span")
		ctx, span := provider.Tracer("example.com/shop/restock").Start(context.Background(), "restock")
		fmt.Println("   trace id:", span.SpanContext().TraceID())
		resp, err := c.Request(ctx, http.MethodGet, "/items/7", nil)
		if err != nil {
			return err
		}
		_ = resp.Body.Close()
		span.End()

		// Each attempt is counted, labelled by client, method and status,
		// and timed until its response headers arrive.
		fmt.Println("2. the flam_client_* metrics")
		families, err := gatherer.Gather()
		if err != nil {
			return err
		}
		for _, family := range families {
			if !strings.HasPrefix(family.GetName(), "flam_"+standard.Subsystem+"_") {
				continue
			}
			for _, m := range family.GetMetric() {
				var labels []string
				for _, l := range m.GetLabel() {
					labels = append(labels, l.GetName()+"="+l.GetValue())
				}
				value := m.GetCounter().GetValue()
				if h := m.GetHistogram(); h != nil {
					value = float64(h.GetSampleCount())
					fmt.Printf("   %s{%s} observations=%g\n", family.GetName(), strings.Join(labels, ","), value)
					continue
				}
				fmt.Printf("   %s{%s} %g\n", family.GetName(), strings.Join(labels, ","), value)
			}
		}
		return nil
	})
}

// configuration returns the configuration of the example. In YAML:
//
//	flam:
//	  client:
//	    clients:
//	      inventory:
//	        driver: flam.client.clients.driver.standard
//	        base_url: <server>
//	        retries: 1
//	        retry_delay: 10ms
//	        tracing: true
//	        metrics: true
//	        namespace: flam
//	  metrics:
//	    collectors: {go: false, process: false}
//	  tracing:
//	    exporters:
//	      console: {driver: example.tracing.exporters.driver.console}
//	    export: [console]
//	    batch: false
func configuration(baseURL string) flam.IBag {
	values := container.Bag{}
	for path, value := range map[string]any{
		client.ClientConfigPath + ".inventory": container.Bag{
			factory.ConfigFieldDriver:      standard.Driver,
			standard.ConfigFieldBaseURL:    baseURL,
			standard.ConfigFieldRetries:    1,
			standard.ConfigFieldRetryDelay: "10ms",
			// Both default to true; false turns them off for the client.
			standard.ConfigFieldTracing: true,
			standard.ConfigFieldMetrics: true,
			// The first part of the metric names.
			standard.ConfigFieldNamespace: "flam",
		},
		metrics.GoCollectorConfigPath:      false,
		metrics.ProcessCollectorConfigPath: false,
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
