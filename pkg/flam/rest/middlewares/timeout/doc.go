// Package timeout is the REST middleware driver bounding the time taken by
// the handlers of the endpoints, as [net/http.TimeoutHandler] does, but
// answering with an envelope.
//
// The handler runs in its own goroutine, with a request whose context
// expires once the timeout of the middleware, [ConfigFieldTimeout], has
// passed, writing its response in a buffer. Once the handler returns, the
// response buffered is written as it is. When the timeout passes before,
// the response buffered is dropped, and the request is answered at once
// with a 503 envelope, written by
// [github.com/cjdias/flam-in-go/pkg/flam/rest.WriteEnvelope], holding
// [ErrTimeout], while the writes of the handler, still running, fail from
// then on with [net/http.ErrHandlerTimeout]: the handler should stop once
// the context of its request is done. When the context of the request
// received is done before, such as when the client went away, the
// response buffered is dropped too, but nothing is written, as no one
// awaits it, so that the middlewares listed before, such as the log
// middleware, do not take it for a failure of the server.
//
// A handler returning as the timeout passes is taken for returning in
// time, its response being sent. When the request is answered while the
// handler runs on, by the 503 envelope or by nothing, the middleware
// reports it by [github.com/cjdias/flam-in-go/pkg/flam/rest.Detach], with
// the channel closed once the handler returns, so that the middlewares
// listed before holding a resource for the time of the handler hold it
// until the handler really ends: the idempotency middleware of
// [github.com/cjdias/flam-in-go/pkg/flam/rest/middlewares/idempotency],
// listed before this one, keeps the key of the request locked until then,
// so that a retry answered with its 409 envelope never runs the handler a
// second time alongside the first.
//
// The writer given to the handler is a
// [github.com/cjdias/flam-in-go/pkg/flam.IRestResponseWriter], so that
// the middlewares listed after this one record the status and the size of
// the response. As every response is buffered whole, the streaming
// responses are only sent once the handler returns, their flushes doing
// nothing, and the informational statuses, such as 103, are dropped.
//
// The middleware passes the requests of a streaming endpoint, one whose
// [github.com/cjdias/flam-in-go/pkg/flam.RestEndpoint] Streaming field is
// set, such as one sending Server-Sent Events with
// [github.com/cjdias/flam-in-go/pkg/flam/rest.NewEventStream], or taking
// its connection over for a WebSocket, through as they are: their
// handlers are neither bounded by the timeout nor buffered, and should
// end once the context of their request is done.
//
// A panic of the handler before the context is done goes on in the
// goroutine serving the request, so that the middlewares listed before
// this one, such as the envelope middleware of
// [github.com/cjdias/flam-in-go/pkg/flam/rest/middlewares/envelope], can
// answer it. A later one cannot go on there, as the request is answered,
// nor in the goroutine of the handler, as it would end the process: it
// is reported to the [github.com/cjdias/flam-in-go/pkg/flam.ILogger] of
// the container, when provided, as an entry signaled on the channel of
// the middleware, [ConfigFieldChannel], at its level, [ConfigFieldLevel],
// with the endpoint id and pattern, the value of the panic and the stack
// in its context, at [ContextFieldEndpoint], [ContextFieldPattern],
// [ContextFieldPanic] and [ContextFieldStack], or else to the standard
// logger of the [log] package, as the server reports the panics of its
// handlers by default.
package timeout
