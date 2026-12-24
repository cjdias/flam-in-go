// Command server shows the gRPC feature of flam: a standard gRPC server,
// configured inline, serving a service of the application along with the
// standard health and reflection services, run by the kennel of the
// watchdog feature, called by a client made by the example itself, then
// stopped by closing the kennel.
//
// Run it from the root of the repository:
//
//	go run ./examples/grpc/server
//
// It needs no external service: the server listens on a free port of the
// loopback interface, and the example stops it once its calls are done.
//
// The service is described by hand, with a grpc.ServiceDesc and the
// well-known StringValue message of protobuf, so that the example needs no
// protoc nor generated code. A real service registers its generated
// RegisterXxxServer function instead, in the same place.
package main

import (
	"context"
	"errors"
	"fmt"
	"log"
	"strings"
	"time"

	"go.uber.org/dig"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/health/grpc_health_v1"
	"google.golang.org/grpc/reflection/grpc_reflection_v1"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/types/known/wrapperspb"

	"github.com/cjdias/flam-in-go/pkg/flam"
	"github.com/cjdias/flam-in-go/pkg/flam/app"
	"github.com/cjdias/flam-in-go/pkg/flam/container"
	"github.com/cjdias/flam-in-go/pkg/flam/factory"
	flamgrpc "github.com/cjdias/flam-in-go/pkg/flam/grpc"
	"github.com/cjdias/flam-in-go/pkg/flam/grpc/servers"
	"github.com/cjdias/flam-in-go/pkg/flam/grpc/servers/standard"
	"github.com/cjdias/flam-in-go/pkg/flam/watchdog"
)

// serverId is the id of the gRPC server in the configuration, in the
// server factory and in the kennel. Unless its configuration sets the
// "group" field, it is also the group of the services the server serves.
const serverId = "api"

// greeterService is the interface of the implementation of the service,
// the HandlerType of its description: gRPC checks, when the service is
// registered, that the implementation given implements it, as flam does
// too, failing the creation of the server rather than the process.
type greeterService interface {
	Greet(ctx context.Context, name *wrapperspb.StringValue) (*wrapperspb.StringValue, error)
}

// greeterDesc describes the "example.Greeter" service, of a single unary
// method, Greet, taking and returning a StringValue. It is what protoc
// would generate as Greeter_ServiceDesc from a .proto file.
var greeterDesc = grpc.ServiceDesc{
	ServiceName: "example.Greeter",
	HandlerType: (*greeterService)(nil),
	Methods:     []grpc.MethodDesc{{MethodName: "Greet", Handler: greetHandler}},
	Metadata:    "example/greeter.proto",
}

// greetHandler is the handler of the Greet method, as protoc would
// generate it: it decodes the request, then calls the implementation,
// through the interceptors of the server when it has some.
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

// greeter implements the service, and registers it on the servers of its
// group: it is a flam.IGrpcServiceRegister, provided to the container in
// the flamgrpc.ServiceGroup group, which the gRPC bundle hands to every
// server it creates.
type greeter struct{}

// compile time checks that greeter implements the service and the register
var (
	_ greeterService            = greeter{}
	_ flam.IGrpcServiceRegister = greeter{}
)

// Greet answers "hello, <name>", or an InvalidArgument status for an
// empty name, which the client receives as a gRPC error.
func (greeter) Greet(_ context.Context, name *wrapperspb.StringValue) (*wrapperspb.StringValue, error) {
	if name.GetValue() == "" {
		return nil, status.Error(codes.InvalidArgument, "the name is required")
	}
	return wrapperspb.String("hello, " + name.GetValue()), nil
}

// Group returns the group of the servers to register the service on: the
// servers whose "group" field, or id when unset, is "api".
func (greeter) Group() string {
	return serverId
}

// Register registers the service on a server being created, as a
// generated RegisterGreeterServer(registrar, impl) function would. The
// registrar must not be kept: once created, a server takes no service.
func (g greeter) Register(registrar grpc.ServiceRegistrar) error {
	registrar.RegisterService(&greeterDesc, g)
	return nil
}

func main() {
	// The configuration of the server, at flamgrpc.ServerConfigPath, by
	// server id. The equivalent YAML is:
	//
	//	flam:
	//	  grpc:
	//	    servers:
	//	      api:
	//	        driver: flam.grpc.servers.driver.standard
	//	        address: 127.0.0.1:0
	//	        reflection: true
	//	        health: true
	//	        health_interval: 1s
	//	        shutdown_timeout: 5s
	//
	// Every field but the driver is optional, the standard bundle giving
	// the defaults at the standard.Default*ConfigPath paths, such as
	// ":9090" for the address.
	a := app.New(container.Bag{
		flamgrpc.ServerConfigPath: container.Bag{
			serverId: container.Bag{
				// The driver picks the creator of the server: the
				// standard one, over the server of google.golang.org/grpc.
				factory.ConfigFieldDriver: standard.Driver,
				// Port 0 asks the system for a free port of the loopback
				// interface, so that the example never clashes with
				// another program; Address tells the port chosen once the
				// server listens.
				standard.ConfigFieldAddress: "127.0.0.1:0",
				// The reflection service describes the services of the
				// server to the clients such as grpcurl. It is off unless
				// set.
				standard.ConfigFieldReflection: true,
				// The standard health service, grpc.health.v1.Health, is
				// on unless set to false. Without a health registry in the
				// container, it tells SERVING as long as the server runs;
				// with the health feature registered, it follows the
				// readiness probe, polled at this interval.
				standard.ConfigFieldHealth:         true,
				standard.ConfigFieldHealthInterval: "1s",
				// The time given to the calls under way to end when the
				// server stops, after which their connections are closed.
				standard.ConfigFieldShutdownTimeout: "5s",
			},
		},
	})
	defer func() {
		if err := a.Close(); err != nil {
			log.Println("close:", err)
		}
	}()

	// The gRPC feature is opt-in: its bundle provides the factories of the
	// servers, of their logger adaptors and of their interceptors, and
	// adds every configured server to the kennel. The drivers come in
	// bundles of their own: servers.NewBundle registers the standard
	// server driver. The watchdog bundle provides the kennel, which runs
	// the servers when the application runs. No logger adaptor nor
	// interceptor driver is registered here, so the server has none: the
	// interceptors example shows them.
	for _, b := range []flam.IBundle{flamgrpc.NewBundle(), servers.NewBundle(), watchdog.NewBundle()} {
		if err := a.RegisterBundle(b); err != nil {
			log.Fatal(err)
		}
	}
	fmt.Println("1. the grpc, standard server and watchdog bundles are registered")

	// The service is provided in the service group: the gRPC bundle hands
	// every register of the group to the servers it creates, each
	// registering its services on the servers of its own group.
	if err := a.Provide(func() flam.IGrpcServiceRegister { return greeter{} }, dig.Group(flamgrpc.ServiceGroup)); err != nil {
		log.Fatal(err)
	}
	fmt.Println("2. the greeter service is provided in the", flamgrpc.ServiceGroup, "group")

	// Taking the server factory and the kennel from the container creates
	// the server from its configuration, and adds it to the kennel, as a
	// process of the id of the server.
	var server flam.IGrpcServer
	var kennel flam.IKennel
	if err := a.Invoke(func(f flam.IGrpcServerFactory, k flam.IKennel) error {
		var err error
		server, err = f.Get(serverId)
		kennel = k
		return err
	}); err != nil {
		log.Fatal(err)
	}
	fmt.Printf("3. the server %q is created, the kennel holds the processes %v\n", server.Id(), kennel.Available())

	// Run blocks while the kennel runs its processes, until they all end:
	// an interrupt or SIGTERM signal would close the kennel, and so stop
	// the server gracefully. The application cannot be closed from another
	// goroutine while it runs, so the client below runs in a goroutine,
	// and closes the kennel once done, which ends the run.
	clientErr := make(chan error, 1)
	go func() {
		err := client(server)
		// closing the kennel cancels the context of the server, then
		// closes it: it stops gracefully and Run returns
		fmt.Println("8. the client closes the kennel, stopping the server")
		clientErr <- errors.Join(err, kennel.Close())
	}()

	fmt.Println("4. the application runs: the kennel starts the server")
	if err := a.Run(); err != nil {
		log.Fatal(err)
	}
	if err := <-clientErr; err != nil {
		log.Fatal(err)
	}
	fmt.Println("9. the run is over; the server is running:", server.IsRunning())
}

// client waits for the server to listen, then calls the greeter, the
// health and the reflection services, as any gRPC client would.
func client(server flam.IGrpcServer) error {
	address, err := listening(server)
	if err != nil {
		return err
	}
	fmt.Println("5. the server listens on", address)

	// A client connection of google.golang.org/grpc, without TLS, as the
	// server has no certificate (see standard.ConfigFieldCertFile).
	conn, err := grpc.NewClient(address, grpc.WithTransportCredentials(insecure.NewCredentials()))
	if err != nil {
		return err
	}
	defer func() { _ = conn.Close() }()

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	// The health service tells SERVING once the server runs; polling it
	// is the way a client, or a Kubernetes gRPC probe, waits for it.
	healthClient := grpc_health_v1.NewHealthClient(conn)
	for _, service := range []string{"", greeterDesc.ServiceName} {
		resp, err := waitServing(ctx, healthClient, service)
		if err != nil {
			return err
		}
		fmt.Printf("6. health of %q: %s\n", service, resp)
	}

	// Without generated code, a unary call is made with Invoke, naming the
	// full method, "/<service>/<method>".
	for _, name := range []string{"flam", ""} {
		out := &wrapperspb.StringValue{}
		err := conn.Invoke(ctx, "/example.Greeter/Greet", wrapperspb.String(name), out)
		if err != nil {
			// the status sent by the service reaches the client as is
			fmt.Printf("7. Greet(%q) failed: code=%s message=%q\n", name, status.Code(err), status.Convert(err).Message())
			continue
		}
		fmt.Printf("7. Greet(%q) = %q\n", name, out.GetValue())
	}

	// The reflection service lists the services of the server, as
	// grpcurl -plaintext <address> list does.
	services, err := listServices(ctx, conn)
	if err != nil {
		return err
	}
	fmt.Println("7. reflection lists the services:", strings.Join(services, ", "))
	return nil
}

// listening waits, at most five seconds, for the server to listen, and
// returns the address it listens on: until then, Address returns the
// configured address, of port 0.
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

// waitServing polls the health service until the service is SERVING, or
// the context ends.
func waitServing(ctx context.Context, c grpc_health_v1.HealthClient, service string) (grpc_health_v1.HealthCheckResponse_ServingStatus, error) {
	for {
		resp, err := c.Check(ctx, &grpc_health_v1.HealthCheckRequest{Service: service})
		if err == nil && resp.GetStatus() == grpc_health_v1.HealthCheckResponse_SERVING {
			return resp.GetStatus(), nil
		}
		select {
		case <-ctx.Done():
			return 0, fmt.Errorf("health of %q: %w", service, errors.Join(err, ctx.Err()))
		case <-time.After(20 * time.Millisecond):
		}
	}
}

// listServices asks the reflection service for the names of the services
// of the server.
func listServices(ctx context.Context, conn *grpc.ClientConn) ([]string, error) {
	stream, err := grpc_reflection_v1.NewServerReflectionClient(conn).ServerReflectionInfo(ctx)
	if err != nil {
		return nil, err
	}
	defer func() { _ = stream.CloseSend() }()
	if err := stream.Send(&grpc_reflection_v1.ServerReflectionRequest{
		MessageRequest: &grpc_reflection_v1.ServerReflectionRequest_ListServices{},
	}); err != nil {
		return nil, err
	}
	resp, err := stream.Recv()
	if err != nil {
		return nil, err
	}
	var names []string
	for _, s := range resp.GetListServicesResponse().GetService() {
		names = append(names, s.GetName())
	}
	return names, nil
}
