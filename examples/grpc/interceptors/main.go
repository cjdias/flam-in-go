// Command interceptors shows the interceptors of the gRPC servers of
// flam: the tracing, metrics, log and recovery interceptors wrapping the
// calls served by a standard server, along with the standard logger
// adaptor reporting the lifecycle of the server. The example calls the
// server three times: a call that succeeds, within the trace sent by the
// client, a call that fails with an InvalidArgument status, and a call
// whose handler panics, recovered into an Internal status. It then prints
// the metrics the calls produced, and stops the server.
//
// Run it from the root of the repository:
//
//	go run ./examples/grpc/interceptors
//
// It needs no external service: the server listens on a free port of the
// loopback interface, the log entries are written to the standard output,
// the spans are recorded without being exported, and the metrics are read
// from the Prometheus registry of the application.
//
// The service is described by hand, with a grpc.ServiceDesc and the
// well-known StringValue message of protobuf, so that the example needs no
// protoc nor generated code.
package main

import (
	"context"
	"errors"
	"fmt"
	"log"
	"strings"
	"time"

	"github.com/prometheus/client_golang/prometheus"
	"go.opentelemetry.io/otel/trace"
	"go.uber.org/dig"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/types/known/wrapperspb"

	"github.com/cjdias/flam-in-go/pkg/flam"
	"github.com/cjdias/flam-in-go/pkg/flam/app"
	"github.com/cjdias/flam-in-go/pkg/flam/container"
	"github.com/cjdias/flam-in-go/pkg/flam/factory"
	flamgrpc "github.com/cjdias/flam-in-go/pkg/flam/grpc"
	"github.com/cjdias/flam-in-go/pkg/flam/grpc/interceptors"
	grpclog "github.com/cjdias/flam-in-go/pkg/flam/grpc/interceptors/log"
	grpcmetrics "github.com/cjdias/flam-in-go/pkg/flam/grpc/interceptors/metrics"
	"github.com/cjdias/flam-in-go/pkg/flam/grpc/interceptors/recovery"
	grpctracing "github.com/cjdias/flam-in-go/pkg/flam/grpc/interceptors/tracing"
	"github.com/cjdias/flam-in-go/pkg/flam/grpc/loggers"
	grpcloggerstandard "github.com/cjdias/flam-in-go/pkg/flam/grpc/loggers/standard"
	"github.com/cjdias/flam-in-go/pkg/flam/grpc/servers"
	"github.com/cjdias/flam-in-go/pkg/flam/grpc/servers/standard"
	flamlog "github.com/cjdias/flam-in-go/pkg/flam/log"
	"github.com/cjdias/flam-in-go/pkg/flam/log/streams/console"
	"github.com/cjdias/flam-in-go/pkg/flam/metrics"
	"github.com/cjdias/flam-in-go/pkg/flam/tracing"
	"github.com/cjdias/flam-in-go/pkg/flam/tracing/exporters/none"
	"github.com/cjdias/flam-in-go/pkg/flam/watchdog"
)

// serverId is the id of the gRPC server, and the group of its services.
const serverId = "api"

// clientTraceId is the id of the trace the client sends with its first
// call, in the W3C "traceparent" metadata entry, as a service calling
// another one does: the tracing interceptor continues that trace.
const clientTraceId = "4bf92f3577b34da6a3ce929d0e0e4736"

// greeterService is the interface of the implementation of the service,
// the HandlerType of its description.
type greeterService interface {
	Greet(ctx context.Context, name *wrapperspb.StringValue) (*wrapperspb.StringValue, error)
}

// greeterDesc describes the "example.Greeter" service, of a single unary
// method, Greet, as protoc would generate it from a .proto file.
var greeterDesc = grpc.ServiceDesc{
	ServiceName: "example.Greeter",
	HandlerType: (*greeterService)(nil),
	Methods:     []grpc.MethodDesc{{MethodName: "Greet", Handler: greetHandler}},
	Metadata:    "example/greeter.proto",
}

// greetHandler is the handler of the Greet method, as protoc would
// generate it. The interceptor it is given chains the interceptors of the
// server, in the order the server lists them.
func greetHandler(srv any, ctx context.Context, dec func(any) error, interceptor grpc.UnaryServerInterceptor) (any, error) {
	in := &wrapperspb.StringValue{}
	if err := dec(in); err != nil {
		return nil, err
	}
	handler := func(ctx context.Context, req any) (any, error) {
		return srv.(greeterService).Greet(ctx, req.(*wrapperspb.StringValue))
	}
	if interceptor == nil {
		return handler(ctx, in)
	}
	return interceptor(ctx, in, &grpc.UnaryServerInfo{Server: srv, FullMethod: "/example.Greeter/Greet"}, handler)
}

// greeter implements the service and registers it on the servers of the
// "api" group.
type greeter struct{}

// compile time checks that greeter implements the service and the register
var (
	_ greeterService            = greeter{}
	_ flam.IGrpcServiceRegister = greeter{}
)

// Greet answers "hello, <name>". It fails with an InvalidArgument status
// for an empty name, a failure of the call rather than of the server, and
// panics for the name "panic", which the recovery interceptor turns into
// an Internal status instead of letting it end the process.
func (greeter) Greet(ctx context.Context, name *wrapperspb.StringValue) (*wrapperspb.StringValue, error) {
	// The tracing interceptor gives the handler a context holding the
	// span of the call, so that the spans started from it are its
	// children, and the logs written with it carry its trace id.
	span := trace.SpanFromContext(ctx).SpanContext()
	fmt.Printf("   handler: Greet(%q) runs in trace %s\n", name.GetValue(), span.TraceID())

	switch name.GetValue() {
	case "":
		return nil, status.Error(codes.InvalidArgument, "the name is required")
	case "panic":
		panic("the greeter cannot greet a panic")
	}
	return wrapperspb.String("hello, " + name.GetValue()), nil
}

// Group returns the group of the servers to register the service on.
func (greeter) Group() string {
	return serverId
}

// Register registers the service on a server being created.
func (g greeter) Register(registrar grpc.ServiceRegistrar) error {
	registrar.RegisterService(&greeterDesc, g)
	return nil
}

func main() {
	// The equivalent YAML of the configuration below is:
	//
	//	flam:
	//	  log:
	//	    flusher: {period: 0s}
	//	    streams:
	//	      console:
	//	        driver: flam.log.streams.driver.console
	//	        channels: [flam.grpc]
	//	        level: info
	//	  tracing:
	//	    service: {name: greeter}
	//	    export: [none]
	//	  metrics:
	//	    collectors: {go: false, process: false}
	//	  grpc:
	//	    servers:
	//	      api:
	//	        driver: flam.grpc.servers.driver.standard
	//	        address: 127.0.0.1:0
	//	        logger: standard
	//	        interceptors: [tracing, metrics, log, recovery]
	a := app.New(container.Bag{
		// The log entries of the interceptors and of the logger adaptor
		// are signaled on the flamgrpc.LogChannel channel, "flam.grpc": a
		// console stream listening to it writes them to the standard
		// output, one line each. The periodic flush is disabled, the
		// example flushing the logger itself, so that the entries come
		// out next to the lines printed by the example.
		flamlog.FlusherPeriodConfigPath: "0s",
		flamlog.StreamConfigPath: container.Bag{
			"console": container.Bag{
				factory.ConfigFieldDriver:   console.Driver,
				console.ConfigFieldChannels: []any{flamgrpc.LogChannel},
				console.ConfigFieldLevel:    "info",
			},
		},
		// The tracing interceptor starts its spans with the tracer
		// provider of the tracing feature. Without an exporter to export
		// to, the provider would be the no-op one, recording nothing:
		// the "none" exporter, configured by its bundle, records the
		// spans and drops them, which is enough to see the trace ids.
		tracing.ServiceNameConfigPath: "greeter",
		tracing.ExportConfigPath:      []any{none.Id},
		// The metrics interceptor registers its metrics on the
		// Prometheus registry of the metrics feature; the collectors of
		// the Go runtime and of the process are disabled to keep the
		// output short.
		metrics.GoCollectorConfigPath:      false,
		metrics.ProcessCollectorConfigPath: false,
		flamgrpc.ServerConfigPath: container.Bag{
			serverId: container.Bag{
				factory.ConfigFieldDriver:   standard.Driver,
				standard.ConfigFieldAddress: "127.0.0.1:0",
				// The id of the logger adaptor reporting the start, the
				// failures, the shutdown and the end of the server: the
				// standard adaptor, configured by its bundle under that
				// id, and already the default of the servers.
				standard.ConfigFieldLogger: grpcloggerstandard.Id,
				// The ids of the interceptors of the server, each
				// configured by the bundle of its driver under its id,
				// the first one being the outermost. Unless set, the
				// servers take the list at
				// flamgrpc.DefaultInterceptorsConfigPath: the recovery
				// interceptor alone, once its bundle is registered.
				//
				// Tracing comes first, so that its span covers the
				// others; recovery last, so that the others see the
				// Internal status it answers a panic with. Listed first,
				// recovery would let the others see the panic itself,
				// the log entry then holding the "panic" code.
				standard.ConfigFieldInterceptors: []any{
					grpctracing.Id, grpcmetrics.Id, grpclog.Id, recovery.Id,
				},
			},
		},
	})
	defer func() {
		// Closing the application flushes the logger a last time, shuts
		// the tracer provider down and closes the factories.
		if err := a.Close(); err != nil {
			log.Println("close:", err)
		}
	}()

	// The bundles of the features the interceptors rely on, tracing and
	// metrics, then the gRPC feature and its drivers: the standard server,
	// the standard logger adaptor, and every interceptor driver, as
	// interceptors.NewBundle registers the recovery, log, tracing and
	// metrics bundles. The watchdog runs the server; without the bundle of
	// its logger adaptors, the kennel reports nothing itself, the gRPC
	// logger adaptor reporting the lifecycle of the server already.
	for _, b := range []flam.IBundle{
		tracing.NewBundle(), none.NewBundle(), metrics.NewBundle(),
		flamgrpc.NewBundle(), servers.NewBundle(), loggers.NewBundle(), interceptors.NewBundle(),
		watchdog.NewBundle(),
	} {
		if err := a.RegisterBundle(b); err != nil {
			log.Fatal(err)
		}
	}
	if err := a.Provide(func() flam.IGrpcServiceRegister { return greeter{} }, dig.Group(flamgrpc.ServiceGroup)); err != nil {
		log.Fatal(err)
	}
	fmt.Println("1. the bundles are registered and the greeter service is provided")

	// The values the client goroutine needs, taken from the container
	// before the run: the server, the kennel to stop it, the logger to
	// flush, and the Prometheus registry, as a Gatherer, to read the
	// metrics from.
	var (
		server   flam.IGrpcServer
		kennel   flam.IKennel
		logger   flam.ILogger
		gatherer prometheus.Gatherer
	)
	if err := a.Invoke(func(f flam.IGrpcServerFactory, k flam.IKennel, l flam.ILogger, g prometheus.Gatherer) error {
		var err error
		server, err = f.Get(serverId)
		kennel, logger, gatherer = k, l, g
		return err
	}); err != nil {
		log.Fatal(err)
	}

	clientErr := make(chan error, 1)
	go func() {
		err := client(server, logger)
		if err == nil {
			err = printMetrics(gatherer)
		}
		fmt.Println("6. the client closes the kennel, stopping the server")
		clientErr <- errors.Join(err, kennel.Close())
	}()

	fmt.Println("2. the application runs: the kennel starts the server")
	if err := a.Run(); err != nil {
		log.Fatal(err)
	}
	if err := <-clientErr; err != nil {
		log.Fatal(err)
	}
	// the shutdown and done reports of the logger adaptor
	_ = logger.Flush()
	fmt.Println("7. the run is over")
}

// client waits for the server to listen, then makes the three calls,
// flushing the logger after each so that its entries follow the call.
func client(server flam.IGrpcServer, logger flam.ILogger) error {
	address, err := listening(server)
	if err != nil {
		return err
	}
	// the entry of the logger adaptor reporting the start of the server
	_ = logger.Flush()
	fmt.Println("3. the server listens on", address)

	conn, err := grpc.NewClient(address, grpc.WithTransportCredentials(insecure.NewCredentials()))
	if err != nil {
		return err
	}
	defer func() { _ = conn.Close() }()

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	for i, name := range []string{"flam", "", "panic"} {
		callCtx := ctx
		if i == 0 {
			// The W3C trace context of a caller: version, trace id,
			// parent span id, and flags, 01 telling the trace sampled.
			// The propagator of the tracing feature extracts it from the
			// metadata, and the tracing interceptor continues the trace.
			callCtx = metadata.AppendToOutgoingContext(ctx,
				"traceparent", "00-"+clientTraceId+"-00f067aa0ba902b7-01")
			fmt.Println("4. the client calls Greet(\"flam\") within its trace", clientTraceId)
		} else {
			fmt.Printf("4. the client calls Greet(%q)\n", name)
		}

		out := &wrapperspb.StringValue{}
		if err := conn.Invoke(callCtx, "/example.Greeter/Greet", wrapperspb.String(name), out); err != nil {
			// A panic reaches the client as an Internal status of the
			// generic recovery.Message, telling it nothing of the panic.
			fmt.Printf("   client: code=%s message=%q\n", status.Code(err), status.Convert(err).Message())
		} else {
			fmt.Printf("   client: %q\n", out.GetValue())
		}
		// The log interceptor writes one entry per call, at the info
		// level, or at the error level for a server error, such as the
		// Internal status of a panic, which the recovery interceptor logs
		// too, with the value and the stack of the panic.
		_ = logger.Flush()
	}
	return nil
}

// printMetrics prints the series of the counter of the calls served,
// labelled by service, method and status code.
func printMetrics(gatherer prometheus.Gatherer) error {
	families, err := gatherer.Gather()
	if err != nil {
		return err
	}
	name := "flam_" + grpcmetrics.Subsystem + "_" + grpcmetrics.MetricHandled
	fmt.Println("5. the metrics of the calls, as a Prometheus scrape would read them:")
	for _, family := range families {
		if family.GetName() != name {
			continue
		}
		for _, m := range family.GetMetric() {
			var labels []string
			for _, l := range m.GetLabel() {
				labels = append(labels, l.GetName()+"="+l.GetValue())
			}
			fmt.Printf("   %s{%s} %v\n", name, strings.Join(labels, ","), m.GetCounter().GetValue())
		}
	}
	return nil
}

// listening waits, at most five seconds, for the server to listen, and
// returns the address it listens on.
func listening(server flam.IGrpcServer) (string, error) {
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if address := server.Address(); server.IsRunning() && !strings.HasSuffix(address, ":0") {
			return address, nil
		}
		time.Sleep(10 * time.Millisecond)
	}
	return "", errors.New("the server did not start listening in time")
}
