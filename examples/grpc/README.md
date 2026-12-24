# gRPC examples

Programs showing the gRPC feature of flam: servers created from the
configuration, run by the kennel of the watchdog feature, serving the
services the application provides in the `flam.grpc.services` group. The
services are described by hand with a `grpc.ServiceDesc` and the
well-known `StringValue` message of protobuf, so that no protoc nor
generated code is needed; a real service registers its generated
`RegisterXxxServer` function in the same place.

Each example starts its server on a free port of the loopback interface,
calls it with a gRPC client, then closes the kennel, which stops the server
gracefully and ends the run of the application. None needs an external
service.

| Example | Shows |
|---|---|
| [server](server) | a standard server configured inline, a service registered through an `IGrpcServiceRegister`, the standard health service and the reflection service, a client calling them, and the shutdown of the server by closing the kennel |
| [interceptors](interceptors) | the tracing, metrics, log and recovery interceptors and their order, the standard logger adaptor reporting the lifecycle of the server, a trace continued from the `traceparent` sent by the client, an InvalidArgument status, a handler panic recovered into an Internal status, and the resulting Prometheus metrics |

Run them from the root of the repository:

```
go run ./examples/grpc/server
go run ./examples/grpc/interceptors
```
