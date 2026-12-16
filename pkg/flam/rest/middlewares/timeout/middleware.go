package timeout

import (
	"context"
	"log"
	"net/http"
	"runtime/debug"
	"time"

	"github.com/cjdias/flam-in-go/pkg/flam"
	"github.com/cjdias/flam-in-go/pkg/flam/container"
	"github.com/cjdias/flam-in-go/pkg/flam/envelope"
	"github.com/cjdias/flam-in-go/pkg/flam/rest"
)

// middleware is the timeout [flam.IRestMiddleware], bounding the time
// taken by the handlers to its timeout, and reporting the panics of the
// handlers raised once their request was answered on its channel of the
// logger, when not nil, or else to the standard logger.
type middleware struct {
	id      string
	timeout time.Duration
	logger  flam.ILogger
	channel string
	level   flam.LogLevel
}

// compile time check that *middleware implements IRestMiddleware
var _ flam.IRestMiddleware = (*middleware)(nil)

func (m *middleware) Id() string {
	return m.id
}

// Wrap returns the handler serving the requests through next, run in its
// own goroutine with a request whose context expires after the timeout,
// writing the response buffered once next returns, or a 503 envelope when
// the timeout passes before, or nothing when the context of the request
// is done before, such as when the client went away, and panicking with
// the value next panicked with before, while a panic of next raised once
// the request was answered is reported. A next returning as the timeout
// passes is taken for returning in time. When next runs on once the
// request is answered, it reports it by
// [github.com/cjdias/flam-in-go/pkg/flam/rest.Detach], with the channel
// closed once next returns. It returns next itself for a
// streaming endpoint, whose response is neither bounded nor buffered.
func (m *middleware) Wrap(
	endpoint flam.RestEndpoint,
	next http.Handler,
) http.Handler {
	if endpoint.Streaming {
		return next
	}
	return http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		parent := req.Context()
		ctx, cancel := context.WithTimeout(parent, m.timeout)
		defer cancel()
		req = req.WithContext(ctx)

		tw := &writer{header: w.Header().Clone()}
		done := make(chan struct{})
		go func() {
			defer close(done)
			defer func() {
				if recovered := recover(); recovered != nil && !tw.hand(recovered) {
					m.signal(endpoint, recovered)
				}
			}()
			next.ServeHTTP(rest.NewResponseWriter(tw), req)
		}()

		timedOut := false
		select {
		case <-done:
		case <-ctx.Done():
			// a handler returning as the timeout passes is not timed out:
			// select picks either of two ready cases at random
			select {
			case <-done:
			default:
				timedOut = true
			}
		}
		// the panic handed over before the writer expired goes on, as the
		// request is not answered yet, while a later one is reported
		if recovered, ok := tw.expire(); ok {
			panic(recovered)
		}
		if timedOut {
			// the middlewares listed before holding a resource for the time
			// of the handler, such as the idempotency middleware, hold it
			// until the handler really ends
			rest.Detach(parent, done)
		}
		switch {
		case !timedOut:
			tw.send(w)
		case parent.Err() != nil:
			// the client went away, or a middleware listed before ended
			// the request: no one awaits the answer
		default:
			_ = rest.WriteEnvelope(w, req, envelope.NewEnvelope().WithNewError(http.StatusServiceUnavailable, ErrTimeout))
		}
	})
}

// signal reports the panic of a handler of the endpoint raised once its
// request was answered, at the level on the channel, with the endpoint id
// and pattern, the value of the panic and the stack in the context, or
// with the standard logger, as the server reports the panics of its
// handlers, when the logger is nil.
func (m *middleware) signal(
	endpoint flam.RestEndpoint,
	recovered any,
) {
	stack := string(debug.Stack())
	if m.logger == nil {
		log.Printf("%s: endpoint %d %q: %v\n%s", middlewarePanicMessage, endpoint.Id, endpoint.Pattern, recovered, stack)
		return
	}
	m.logger.Signal(m.level, m.channel, middlewarePanicMessage, container.Bag{
		ContextFieldEndpoint: endpoint.Id,
		ContextFieldPattern:  endpoint.Pattern,
		ContextFieldPanic:    recovered,
		ContextFieldStack:    stack,
	})
}

// middlewarePanicMessage is the message of the entries reporting the
// panics of the handlers raised once their request was answered.
const middlewarePanicMessage = "rest handler panicked after timing out"
