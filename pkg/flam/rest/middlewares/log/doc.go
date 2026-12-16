// Package log is the REST middleware driver logging the requests served by
// the endpoints to the
// [github.com/cjdias/flam-in-go/pkg/flam.ILogger] of the container, on
// the channel of the middleware, with two entries per request.
//
// The first entry is signaled when the request is received, at the
// request level, with the bag describing the request at
// [ContextFieldRequest]: its method, path, endpoint pattern, id and
// service id, remote address, headers and query parameters, its id, when
// its context holds one, and its body, up to the maximum body size. Reading the body leaves it whole for the
// handler. The body of a request expecting a "100-continue" is not read,
// as reading it would have the client send it at once, before the
// handler may reject it.
//
// The second entry is signaled once the request is served, even when the
// handler panicked, whose panic then goes on, at the error level for a
// response of a 5xx status or a handler that panicked, and at the
// response level otherwise. It holds the request bag again, the bag
// describing the response at [ContextFieldResponse], its status, size and
// headers, and its body, up to the maximum body size, when the status is
// not the one of the endpoint, the body being kept only then, the duration measured with the
// [github.com/cjdias/flam-in-go/pkg/flam.IClock] of the container at
// [ContextFieldDuration], and [ContextFieldPanicked] for a handler that
// panicked.
//
// The values of the headers listed by [ConfigFieldRedactHeaders], and of
// the query parameters listed by [ConfigFieldRedactParams], are logged as
// [RedactedValue], as the headers and query parameters may hold private
// data. The defaults cover the headers and query parameters of the
// credentials by their usual names only: the API key header or query
// parameter of the apikey middleware of
// [github.com/cjdias/flam-in-go/pkg/flam/rest/middlewares/apikey] is
// redacted by default as "X-Api-Key", "api_key" or "apikey" only, as this
// middleware logs the request before the apikey middleware sees it, and
// reads no configuration of it: when the apikey middleware is given
// another name, add it to the lists, along with the defaults, as a list
// given replaces them.
//
// The bodies are left out by default, with a maximum body size,
// [ConfigFieldMaxBody], of 0, as they may hold private data: logging them
// is opted into with a positive maximum. The JSON bodies are also
// logged decoded with [ConfigFieldParseJSON], the values of the keys of
// their objects listed by [ConfigFieldRedactParams], at any depth, such
// as "password", being logged as [RedactedValue], in the decoding as in
// the body logged. A body longer than the maximum is logged truncated, as
// it is, as it cannot be decoded: keep the maximum above the size of the
// bodies holding private data, or leave the bodies out.
//
// The id of the request is the one stored in its context by the request
// id middleware of
// [github.com/cjdias/flam-in-go/pkg/flam/rest/middlewares/requestid], read
// by [github.com/cjdias/flam-in-go/pkg/flam/rest.RequestIdOf], at
// [ContextFieldRequestId]: list the request id middleware before the log
// middleware, as the middlewares are applied in the order the server
// lists them, the first one being the outermost, so that the requests
// reach the log middleware holding their id.
//
// When the logger is a
// [github.com/cjdias/flam-in-go/pkg/flam.IContextLogger], as the one of
// the log bundle is, both entries are given with the context of the
// request, so that they also hold the fields its extractors extract from
// it, such as the ids of the OpenTelemetry trace and span of the request,
// and its id and principal with the bundle of
// [github.com/cjdias/flam-in-go/pkg/flam/rest/logcontext].
package log
