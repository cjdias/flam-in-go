package base

import (
	"context"
	"runtime/debug"

	"github.com/cjdias/flam-in-go/pkg/flam"
)

// handleMessage is the message of the errors of the panicking handlers.
const handleMessage = "unable to handle broker message"

// call calls the handler with the message, returning whether it panicked
// and its error: the one it returned, or, when it panicked, the error
// wrapping broker.ErrHandlerPanic, joined with the panic value when it is
// an error, with the id, topic, message, panic and stack context fields,
// so that the subscription takes the message as failed instead of
// crashing the program.
func call(
	ctx context.Context,
	id string,
	handler flam.BrokerHandler,
	msg flam.IBrokerMessage,
) (panicked bool, err error) {
	defer func() {
		if value := recover(); value != nil {
			panicErr, _ := value.(error)
			err = newErrHandlerPanic(handleMessage, id, msg.Topic(), msg.Id(), value, string(debug.Stack()), panicErr)
			panicked = true
		}
	}()
	return false, handler(ctx, msg)
}
