// Command middleware traces the requests served by a flam REST server
// with the tracing middleware: each request runs within a server span
// named by the pattern of its endpoint, continuing the trace of the
// caller when the request carries a W3C "traceparent" header, and the
// handler starts its own spans as children of it, from the context of
// the request.
//
// Run it from the root of the repository:
//
//	go run ./examples/tracing/middleware
//
// It needs no external service: the server listens on a free local port,
// the example calls it itself, then closes the kennel, which stops the
// server and ends the run. The spans are printed by an exporter driver of
// the example as they end.
package main

import (
	"context"
	"fmt"
	"log"
	"net"
	"net/http"
	"strings"
	"time"

	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/trace"
	"go.uber.org/dig"

	"github.com/cjdias/flam-in-go/pkg/flam"
	"github.com/cjdias/flam-in-go/pkg/flam/app"
	"github.com/cjdias/flam-in-go/pkg/flam/container"
	"github.com/cjdias/flam-in-go/pkg/flam/envelope"
	"github.com/cjdias/flam-in-go/pkg/flam/factory"
	"github.com/cjdias/flam-in-go/pkg/flam/rest"
	"github.com/cjdias/flam-in-go/pkg/flam/rest/servers"
	"github.com/cjdias/flam-in-go/pkg/flam/rest/servers/standard"
	"github.com/cjdias/flam-in-go/pkg/flam/tracing"
	"github.com/cjdias/flam-in-go/pkg/flam/tracing/middleware"
	"github.com/cjdias/flam-in-go/pkg/flam/watchdog"
)

// consoleDriver is the driver name of the exporter driver of the example.
const consoleDriver = "example.tracing.exporters.driver.console"

// upstreamTraceparent is the "traceparent" header a calling service
// would send: version 00, the trace id, the id of its own span, and the
// sampled flag 01.
const upstreamTraceparent = "00-4bf92f3577b34da6a3ce929d0e0e4736-00f067aa0ba902b7-01"

// consoleExporter prints the spans as they end (see the provider example
// for the details of an exporter driver).
type consoleExporter struct{ id string }

// Id returns the id of the exporter in the factory.
func (e *consoleExporter) Id() string { return e.id }

// ExportSpans prints each span: its name and kind (server for the spans
// of the middleware), its trace, its id, its parent, marked remote when
// it comes from a traceparent header, its status and its attributes.
func (e *consoleExporter) ExportSpans(_ context.Context, spans []sdktrace.ReadOnlySpan) error {
	for _, s := range spans {
		parent := "none (root)"
		if s.Parent().IsValid() {
			parent = s.Parent().SpanID().String()
			if s.Parent().IsRemote() {
				parent += " (remote)"
			}
		}
		var attrs []string
		for _, kv := range s.Attributes() {
			attrs = append(attrs, string(kv.Key)+"="+kv.Value.String())
		}
		fmt.Printf("     span %q kind=%s trace=%s id=%s parent=%s status=%s\n",
			s.Name(), s.SpanKind(), s.SpanContext().TraceID(), s.SpanContext().SpanID(), parent, s.Status().Code)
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

// orders registers the endpoints of the "api" servers. It takes the
// tracer provider from the container, to start the spans of its own work.
type orders struct {
	tracer trace.Tracer
}

// Group returns the group of the servers serving the endpoints.
func (o *orders) Group() string { return "api" }

// Register registers the endpoints on the router of a server.
func (o *orders) Register(router flam.IRestRouter) error {
	if err := router.Handle(
		flam.RestEndpoint{Id: 1, Pattern: "GET /orders/{id}"},
		http.HandlerFunc(o.get)); err != nil {
		return err
	}
	return router.Handle(
		flam.RestEndpoint{Id: 2, Pattern: "GET /fail"},
		http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			// A 5xx status sets the status of the span to an error.
			w.WriteHeader(http.StatusInternalServerError)
		}))
}

// get answers an order. Its span is started from the context of the
// request, which holds the span of the middleware: it is its child. The
// database and redis instrumentations work alike, given that context.
func (o *orders) get(w http.ResponseWriter, req *http.Request) {
	_, span := o.tracer.Start(req.Context(), "load order")
	time.Sleep(2 * time.Millisecond)
	span.End()
	_ = rest.WriteEnvelope(w, req, envelope.NewEnvelope(map[string]string{"id": req.PathValue("id")}))
}

// httpClient is the client calling the servers of the example. It keeps
// no idle connection: a connection the transport opened but left unused
// would delay the shutdown of the server by up to 5 seconds, as
// http.Server.Shutdown waits that long for a new connection to send its
// request.
var httpClient = &http.Client{Transport: &http.Transport{DisableKeepAlives: true}}

func main() {
	if err := run(); err != nil {
		log.Fatal(err)
	}
}

// run holds the body of the example, so that its deferred calls run
// before the program exits.
func run() error {
	address, err := freeAddress()
	if err != nil {
		return err
	}

	a := app.New(configuration(address))
	defer func() {
		if err := a.Close(); err != nil {
			log.Println("close:", err)
		}
	}()
	for _, b := range []flam.IBundle{
		rest.NewBundle(), servers.NewBundle(), watchdog.NewBundle(),
		// The tracer provider, and the middleware driver, configuring a
		// middleware of id "tracing".
		tracing.NewBundle(), middleware.NewBundle(),
	} {
		if err := a.RegisterBundle(b); err != nil {
			return err
		}
	}
	for _, p := range []struct {
		provider any
		group    string
	}{
		{func() flam.ITracingExporterCreator { return consoleCreator{} }, tracing.ExporterCreatorGroup},
		{func(provider trace.TracerProvider) flam.IRestEndpointRegister {
			return &orders{tracer: provider.Tracer("example.com/shop/orders")}
		}, rest.EndpointGroup},
	} {
		if err := a.Provide(p.provider, dig.Group(p.group)); err != nil {
			return err
		}
	}

	if err := a.Boot(); err != nil {
		return err
	}
	var kennel flam.IKennel
	if err := a.Invoke(func(k flam.IKennel) { kennel = k }); err != nil {
		return err
	}

	done := make(chan error, 1)
	go func() {
		defer func() { _ = kennel.Close() }()
		done <- calls("http://" + address)
	}()

	fmt.Println("1. running the \"api\" server on", address, "(the spans of the request polling for it follow)")
	if err := a.Run(); err != nil {
		return err
	}
	fmt.Println("6. the kennel closed, so the run returned")
	return <-done
}

// calls sends the requests, the spans of each printing as they end.
func calls(base string) error {
	if err := waitFor(base + "/orders/0"); err != nil {
		return err
	}
	for i, c := range []struct {
		title, path, traceparent string
	}{
		{"a request without trace context starts a new trace", "/orders/7", ""},
		{"a request with a traceparent header continues the trace of the caller", "/orders/8", upstreamTraceparent},
		{"a 5xx response sets the span status to an error", "/fail", ""},
		{"a path matching no endpoint is traced as \"unmatched\"", "/nowhere", ""},
	} {
		fmt.Printf("%d. %s\n", i+2, c.title)
		req, err := http.NewRequest(http.MethodGet, base+c.path, nil)
		if err != nil {
			return err
		}
		if c.traceparent != "" {
			req.Header.Set("traceparent", c.traceparent)
			fmt.Println("   traceparent:", c.traceparent)
		}
		resp, err := httpClient.Do(req)
		if err != nil {
			return err
		}
		_ = resp.Body.Close()
		fmt.Printf("   GET %s -> %d\n", c.path, resp.StatusCode)
	}
	return nil
}

// configuration returns the configuration of the example. In YAML:
//
//	flam:
//	  rest:
//	    service_id: 7
//	    servers:
//	      api: {driver: flam.rest.servers.driver.standard, address: <address>, middlewares: [tracing]}
//	  tracing:
//	    exporters:
//	      console: {driver: example.tracing.exporters.driver.console}
//	    export: [console]
//	    batch: false
func configuration(address string) flam.IBag {
	values := container.Bag{}
	for path, value := range map[string]any{
		rest.ServiceIdConfigPath: 7,
		// The middleware is listed first, so that its span covers the
		// other middlewares of the server.
		rest.ServerConfigPath + ".api": container.Bag{
			factory.ConfigFieldDriver:       standard.Driver,
			standard.ConfigFieldAddress:     address,
			standard.ConfigFieldMiddlewares: []any{middleware.Id},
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

// waitFor polls the URL until it answers, for 5 seconds at most. The
// spans of the polling request are printed too.
func waitFor(url string) error {
	deadline := time.Now().Add(5 * time.Second)
	for {
		resp, err := httpClient.Get(url)
		if err == nil {
			_ = resp.Body.Close()
			return nil
		}
		if time.Now().After(deadline) {
			return fmt.Errorf("server not answering: %w", err)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

// freeAddress returns a local address on a port free at the time of the
// call, picked by the system.
func freeAddress() (string, error) {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return "", err
	}
	defer func() { _ = l.Close() }()
	return l.Addr().String(), nil
}
