# client examples

Outgoing HTTP clients with [`pkg/flam/client`](../../pkg/flam/client):
clients configured by id, with a base URL, default headers, a timeout,
retries and a circuit breaker, traced and measured when the tracing and
metrics features are registered.

| Folder | What it shows | Needs |
|---|---|---|
| [requests](requests) | `Request` and `Do`, base URL resolution, default headers, timeout, cancelled contexts, the default `standard` client | nothing |
| [retries](retries) | retries of idempotent requests on 5xx answers and connection failures, doubling delays, POST sent once | nothing |
| [breaker](breaker) | the standard circuit breaker opening after consecutive failures, failing fast with `ErrOpen`, half open trials, reopening and closing | nothing |
| [telemetry](telemetry) | a client span per attempt, `traceparent` sent to the server, `flam_client_*` metrics | nothing |

The services called are `httptest` servers started by the examples.
Run one with `go run ./examples/client/<folder>`.
