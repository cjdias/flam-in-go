# metrics examples

Prometheus metrics with [`pkg/flam/metrics`](../../pkg/flam/metrics): a
registry of the application, collectors of its own and of the connection
pools, a REST middleware measuring the requests, and the `/metrics`
endpoint.

| Folder | What it shows | Needs |
|---|---|---|
| [registry](registry) | the registry as `prometheus.Registerer` and `prometheus.Gatherer`, collectors provided in `metrics.CollectorGroup` or registered later, the Go and process collectors | nothing |
| [endpoints](endpoints) | the `metrics` REST middleware on an `api` server, `/metrics` on a `metrics` server, scraped by the example | nothing |
| [collectors](collectors) | the `go_sql_*` and `go_redis_pool_*` metrics of the database (SQLite) and redis (`mini`) connection pools | nothing |

The client metrics are shown in [client/telemetry](../client/telemetry).
Run one with `go run ./examples/metrics/<folder>`.
