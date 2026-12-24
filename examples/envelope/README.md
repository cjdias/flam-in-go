# envelope

The `envelope` package holds the wrapper of the responses of a REST API:
an `Envelope` carries the data of a response, the `Pagination` (or other
filter) that selected it, and the `Error` values it reports, each
identified by the ids of the service, the endpoint, the param and the error
code, such as `s:7.e:2.p:1.c:20`. A response reporting errors is written
as the RFC 9457 problem details of its first error, built by `NewProblem`.
Envelopes are values: every `With` method returns a changed copy.

| Folder | What it shows | Needs |
|---|---|---|
| [responses](responses) | an HTTP server answering envelopes: the data of a resource, a paginated collection whose client follows the next links, a filtered collection, envelopes as values | nothing (local HTTP server) |
| [errors](errors) | an HTTP server answering problems: an error carrying the context of a `*flam.Error`, several validation errors each naming its param, extra context, the composed ids, envelope errors as errors | nothing (local HTTP server) |
