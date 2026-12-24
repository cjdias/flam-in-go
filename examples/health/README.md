# health examples

Health probes for Kubernetes and load balancers, with
[`pkg/flam/health`](../../pkg/flam/health): a registry of checks run by the
liveness and readiness probes, a check driver per resource, and the REST
endpoints serving the probes.

| Folder | What it shows | Needs |
|---|---|---|
| [registry](registry) | custom checks with `health.NewCheck`, provided in `health.CheckGroup` or added with `Add`; check kinds; liveness and readiness reports; timeout, panic and cache of the results | nothing |
| [checks](checks) | every check driver from configuration: database (SQLite), redis (`mini`), disk (memory), http (plain and through a client), broker (redis broker), kennel | nothing |
| [endpoints](endpoints) | `/health/live` and `/health/ready` served by a REST server of the `health` group, 200 envelopes and 503 problems, HEAD requests | nothing |
| [draining](draining) | graceful shutdown: on an interrupt the kennel drains for `drain_delay`, the readiness probe failing while the server still serves | a platform able to signal its own process (not Windows) |

Run one with `go run ./examples/health/<folder>`.
