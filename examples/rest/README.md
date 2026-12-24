# REST examples

Runnable programs showing the REST feature of flam: servers configured by
id and run by the watchdog, endpoints registered by the endpoint registers
of their group, responses written as envelopes and errors as RFC 9457
`application/problem+json` documents, every middleware, the OpenAPI
document, Server-Sent Events, HTTPS and the graceful shutdown.

Each program starts its servers on free local ports, calls them with
`net/http`, printing the requests and the responses, then closes them and
exits. Run one from the root of the repository:

```
go run ./examples/rest/hello
```

## Middleware order

The middlewares of a server are listed by id, the first being the
outermost. The recommended order is:

```
requestid, cors, secure, etag, compress, log, envelope, jwt|apikey, authz, ratelimit, idempotency, bodylimit, timeout
```

with `tracing` and `metrics` near the outside. Endpoints marked
`Streaming` bypass the buffering middlewares (`etag`, `compress`,
`idempotency`, `timeout`). The [stack](stack) example runs them all in
that order.

## Examples

| Folder | What it shows |
|---|---|
| [hello](hello) | a first server: an endpoint register, path, query and JSON decoding, envelope responses, problem errors with service and endpoint ids, 404 and 405 answers |
| [validation](validation) | bodies validated by a flam validator, answered as envelope errors per param and rule; paginated collections with prev/next links |
| [servers](servers) | several servers in one application, groups shared or apart, default and per server middlewares |
| [headers](headers) | `requestid`, `cors` (simple and preflight requests) and `secure` |
| [etagcompress](etagcompress) | `etag` (strong tags, 304 answers) and `compress` (gzip, deflate, minimum size) |
| [log](log) | the `log` middleware with redacted headers, query parameters and JSON bodies, `logcontext`, the REST logger adaptor |
| [recovery](recovery) | the `envelope` middleware answering panics, with errors hidden or exposed |
| [jwt](jwt) | the `jwt` middleware with an HMAC secret, a PEM public key and a JSON Web Key Set served over TLS, fetched with a flam client stored in the client factory (`jwks_client`) |
| [apikey](apikey) | the `apikey` middleware, keys per principal, key rotation, header and query |
| [authz](authz) | the `authz` middleware: public rules, scopes, roles, patterns, roles of API key principals, deny policy |
| [ratelimit](ratelimit) | the `ratelimit` middleware with a memory store, buckets per principal or IP, `Retry-After` |
| [idempotency](idempotency) | the `idempotency` middleware with a memory cache: replays, reused keys |
| [limits](limits) | `bodylimit` (announced and chunked bodies) and `timeout` (503, streaming endpoints unbounded) |
| [stack](stack) | a production-like stack of every middleware, in the recommended order |
| [openapi](openapi) | the OpenAPI 3.1 document generated from the endpoints, and the Swagger UI page |
| [sse](sse) | a streaming endpoint sending Server-Sent Events, ending when the server shuts down |
| [https](https) | HTTPS with a self-signed certificate generated in memory, HTTP/2, HSTS over TLS |
| [shutdown](shutdown) | the graceful shutdown by the watchdog on a signal: drain delay, requests under way finishing |
