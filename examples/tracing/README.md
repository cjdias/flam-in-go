# tracing examples

OpenTelemetry tracing with [`pkg/flam/tracing`](../../pkg/flam/tracing): the
tracer provider and its exporters, and the instrumentations of the REST
servers, the gorm connections and the redis connections. Most examples
print the spans with a small exporter driver of their own, provided in
`tracing.ExporterCreatorGroup`, so that no collector is needed.

| Folder | What it shows | Needs |
|---|---|---|
| [provider](provider) | configuration (service, resource, sampler, export, batch), spans started by the application, a custom exporter driver, the `none` exporter, the global provider | nothing |
| [logs](logs) | trace and span ids added to the log entries given a span context, with the `none` exporter | nothing |
| [middleware](middleware) | server spans of the `tracing` REST middleware, `traceparent` continuation, error status, unmatched routes, child spans in handlers | nothing |
| [database](database) | `gorm.*` spans of the gorm plugin on a SQLite connection, parented by the span of the context | nothing |
| [redis](redis) | `redis.*` spans of the go-redis hook on a `mini` connection, pipelines, `redis.Nil`, failing commands | nothing |
| [otlphttp](otlphttp) | the `otlphttp` exporter sending batches to a collector | `FLAM_EXAMPLE_OTLP_ENDPOINT` (such as `localhost:4318`); without it, prints how to run it and exits |

The client spans are shown in [client/telemetry](../client/telemetry).
Run one with `go run ./examples/tracing/<folder>`.
