// Command typed shows a publish/subscribe hub of your own types, made
// with pubsub.New, and how it reports its failures: the errors of the
// handlers, their panics and the messages whose context ended before they
// were handled, all passed to the error callback of their subscription;
// the errors of the methods themselves, matched with errors.Is; and the
// closing of the hub. It also provides the hub to the application
// container, for the other parts of the application to take it.
//
// Run it from the root of the repository:
//
//	go run ./examples/pubsub/typed
//
// It needs no external service, and prints each step as it happens.
package main

import (
	"context"
	"errors"
	"fmt"
	"log"

	"github.com/cjdias/flam-in-go/pkg/flam"
	"github.com/cjdias/flam-in-go/pkg/flam/app"
	"github.com/cjdias/flam-in-go/pkg/flam/pubsub"
)

// orderEvent is the message of the hub: any Go type can be, as the hub is
// generic on its message type, and on its subscription id type.
type orderEvent struct {
	OrderId int
	Amount  float64
}

// errRejected is the error the billing handler returns for an order it
// refuses.
var errRejected = errors.New("amount rejected")

func main() {
	a := app.New(nil)
	defer func() {
		if err := a.Close(); err != nil {
			log.Println("close:", err)
		}
	}()

	// The container already holds the IPubSub[string, string] of the core
	// bundle; an IPubSub of other types is another type to the container,
	// so it can be provided next to it. The provider runs once, when the
	// hub is first needed, and the container keeps the hub.
	if err := a.Provide(func() flam.IPubSub[int, orderEvent] {
		return pubsub.New[int, orderEvent]()
	}); err != nil {
		log.Fatal(err)
	}

	if err := a.Invoke(run); err != nil {
		log.Fatal(err)
	}
}

// run uses the hub provided above, with int subscription ids.
func run(ps flam.IPubSub[int, orderEvent]) error {
	failures := make(chan string)

	// onError is the error callback of a subscription: the hub calls it,
	// on the goroutine of the subscription, with the topic and message of
	// each failed delivery and its error. Without it, nil, the failures
	// are dropped.
	onError := func(topic string, msg orderEvent, err error) {
		var detail string
		var flamErr *flam.Error
		switch {
		case errors.Is(err, errRejected):
			detail = "the handler returned: " + err.Error()
		case errors.Is(err, pubsub.ErrHandlerPanic) && errors.As(err, &flamErr):
			// a panic is recovered, and reported with its value at the
			// panic field, and the id and topic of the delivery
			detail = fmt.Sprintf("the handler panicked with %q (subscription %v)",
				flamErr.Context()[pubsub.ErrorFieldPanic], flamErr.Context()[pubsub.ErrorFieldID])
		case errors.Is(err, context.Canceled):
			detail = "skipped, its context was cancelled before it was handled"
		default:
			detail = err.Error()
		}
		failures <- fmt.Sprintf("order %d on %s: %s", msg.OrderId, topic, detail)
	}

	// 1. The failures of a handler go to the error callback.
	fmt.Println("1. Failures of the handlers")
	if err := ps.Subscribe(1, "orders.created", func(_ context.Context, _ string, e orderEvent) error {
		switch {
		case e.Amount < 0:
			return fmt.Errorf("order %d: %w", e.OrderId, errRejected)
		case e.Amount == 0:
			panic("zero amount")
		}
		failures <- fmt.Sprintf("order %d billed %.2f", e.OrderId, e.Amount)
		return nil
	}, onError); err != nil {
		return err
	}
	ctx := context.Background()
	for _, e := range []orderEvent{{1, 9.99}, {2, -5}, {3, 0}} {
		if err := ps.Publish(ctx, "orders.created", e); err != nil {
			return err
		}
		fmt.Println("  ", <-failures)
	}

	// 2. A message whose context is done before its handler takes it is
	// not handled: the context error goes to the error callback. The
	// first message keeps the handler busy until the gate opens, while the
	// context of the second one is cancelled.
	fmt.Println("2. A message whose context ends before it is handled")
	gate := make(chan struct{})
	if err := ps.Subscribe(2, "orders.shipped", func(_ context.Context, _ string, e orderEvent) error {
		<-gate
		failures <- fmt.Sprintf("order %d shipped", e.OrderId)
		return nil
	}, onError); err != nil {
		return err
	}
	if err := ps.Publish(ctx, "orders.shipped", orderEvent{OrderId: 4}); err != nil {
		return err
	}
	cancelled, cancel := context.WithCancel(ctx)
	defer cancel()
	if err := ps.Publish(cancelled, "orders.shipped", orderEvent{OrderId: 5}); err != nil {
		return err
	}
	cancel()
	close(gate)
	fmt.Println("  ", <-failures)
	fmt.Println("  ", <-failures)

	// 3. The methods fail with *flam.Error values wrapping the sentinel
	// errors of the pubsub package.
	fmt.Println("3. Errors of the methods")
	report := func(what string, err error, sentinel error) {
		fmt.Printf("   %-36s errors.Is(%v) = %v\n", what, sentinel, errors.Is(err, sentinel))
	}
	nop := func(context.Context, string, orderEvent) error { return nil }
	report("subscribing to a malformed pattern", ps.Subscribe(3, "orders.**.created", nop, nil), pubsub.ErrInvalidPattern)
	report("subscribing without handler", ps.Subscribe(3, "orders.*", nil, nil), pubsub.ErrNilHandler)
	report("subscribing with an id in use", ps.Subscribe(1, "orders.*", nop, nil), pubsub.ErrDuplicateID)
	report("unsubscribing an unknown id", ps.Unsubscribe(99), pubsub.ErrUnknownID)
	report("publishing on a malformed topic", ps.Publish(ctx, "orders..created", orderEvent{}), pubsub.ErrInvalidTopic)
	report("publishing with a cancelled context", ps.Publish(cancelled, "orders.created", orderEvent{}), context.Canceled)

	// 4. Close cannot be called from a handler, as it waits for the
	// handlers to return: it fails instead.
	fmt.Println("4. Closing")
	if err := ps.Subscribe(4, "admin.close", func(context.Context, string, orderEvent) error {
		err := ps.Close()
		failures <- fmt.Sprintf("Close from a handler fails: errors.Is(ErrCloseFromHandler) = %v",
			errors.Is(err, pubsub.ErrCloseFromHandler))
		return nil
	}, nil); err != nil {
		return err
	}
	if err := ps.Publish(ctx, "admin.close", orderEvent{}); err != nil {
		return err
	}
	fmt.Println("  ", <-failures)

	// The hub was made by our provider, so it is ours to close: Close
	// waits for the queued messages, then every method fails with
	// ErrClosed. Calling Close again is a no-op.
	if err := ps.Close(); err != nil {
		return err
	}
	report("publishing once closed", ps.Publish(ctx, "orders.created", orderEvent{}), pubsub.ErrClosed)
	return nil
}
