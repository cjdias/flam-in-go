// Command basics walks through the in-process publish/subscribe hub of
// flam, as provided by the application container: subscribing to topics
// with exact names and with the "*" and "**" wildcards, publishing
// messages, the asynchronous delivery in publication order, unsubscribing,
// and closing the hub, which waits for the queued messages to be handled.
//
// Run it from the root of the repository:
//
//	go run ./examples/pubsub/basics
//
// It needs no external service, and prints each delivery as it happens.
package main

import (
	"context"
	"fmt"
	"log"
	"sync"

	"github.com/cjdias/flam-in-go/pkg/flam"
	"github.com/cjdias/flam-in-go/pkg/flam/app"
)

func main() {
	// The pubsub bundle is a core bundle, registered by app.New: the
	// container holds a flam.IPubSub of string subscription ids and string
	// messages, shared by the whole application, so that its parts talk
	// to each other without knowing each other. It is closed when the
	// application closes.
	a := app.New(nil)
	defer func() {
		if err := a.Close(); err != nil {
			log.Println("close:", err)
		}
	}()

	if err := a.Invoke(run); err != nil {
		log.Fatal(err)
	}
}

// run uses the hub of the container.
func run(ps flam.IPubSub[string, string]) error {
	// The deliveries happen on goroutines of the hub, while main goes on:
	// the wait group lets main wait for the expected deliveries, rather
	// than sleeping and hoping they happened.
	var wg sync.WaitGroup
	var mu sync.Mutex // the handlers run concurrently: print one line at a time

	// handler returns the handler of a subscription, printing what it
	// receives. A handler receives the context given to Publish, the topic
	// the message was published on, and the message. The error it returns
	// goes to the error callback of the subscription, nil here: see the
	// errors example.
	handler := func(name string) func(context.Context, string, string) error {
		return func(_ context.Context, topic, msg string) error {
			mu.Lock()
			fmt.Printf("   %-8s got %-22q on %s\n", name, msg, topic)
			mu.Unlock()
			wg.Done()
			return nil
		}
	}

	// 1. Topics are segments separated by dots. A pattern is a topic in
	// which a segment may be "*", matching exactly one segment, and the
	// last segment may be "**", matching one or more segments.
	fmt.Println("1. Subscribing")
	subscriptions := []struct{ id, pattern string }{
		{"exact", "orders.eu.created"}, // this topic only
		{"star", "orders.*.created"},   // created orders of any region
		{"globstar", "orders.**"},      // every order event, at any depth
		{"payments", "payments.*"},     // every payment event
	}
	for _, s := range subscriptions {
		// The id identifies the subscription, to unsubscribe it later; it
		// must be unique among the subscriptions of the hub.
		if err := ps.Subscribe(s.id, s.pattern, handler(s.id), nil); err != nil {
			return err
		}
		fmt.Printf("   %-8s subscribed to %s\n", s.id, s.pattern)
	}

	// 2. Publish queues the message for every matching subscription and
	// returns at once, without waiting for the handlers. Each subscription
	// handles its messages one at a time, in publication order, while the
	// subscriptions run concurrently.
	fmt.Println("2. Publishing")
	ctx := context.Background()
	publications := []struct {
		topic, msg string
		matches    int
	}{
		{"orders.eu.created", "order 1 created in eu", 3}, // exact, star, globstar
		{"orders.us.created", "order 2 created in us", 2}, // star, globstar
		{"orders.eu", "orders of eu paused", 1},           // globstar
		{"payments.received", "payment of order 1", 1},    // payments
		{"payments.card.refused", "card refused", 0},      // "*" is one segment only
		{"orders", "all orders", 0},                       // "**" needs one segment at least
	}
	for _, p := range publications {
		wg.Add(p.matches)
		if err := ps.Publish(ctx, p.topic, p.msg); err != nil {
			return err
		}
		wg.Wait() // waiting after each, so that the output reads in order
	}

	// 3. Once Unsubscribe returns, the subscription receives no new
	// message; it still handles those queued before.
	fmt.Println("3. Unsubscribing globstar")
	if err := ps.Unsubscribe("globstar"); err != nil {
		return err
	}
	wg.Add(2) // exact and star
	if err := ps.Publish(ctx, "orders.eu.created", "order 3 created in eu"); err != nil {
		return err
	}
	wg.Wait()

	// 4. The messages of one subscription are handled in order, so a slow
	// handler delays the following messages of its subscription only.
	fmt.Println("4. Ordered delivery to one subscription")
	var received []string
	done := make(chan struct{})
	if err := ps.Subscribe("ordered", "events.tick", func(_ context.Context, _, msg string) error {
		received = append(received, msg) // a single goroutine per subscription: no lock needed
		if len(received) == 5 {
			close(done)
		}
		return nil
	}, nil); err != nil {
		return err
	}
	for i := range 5 {
		if err := ps.Publish(ctx, "events.tick", fmt.Sprint("tick ", i)); err != nil {
			return err
		}
	}
	<-done
	fmt.Println("   ordered received", received)

	// 5. The application closes the hub when it closes: Close stops every
	// subscription, after the messages already queued are handled. A hub
	// of your own, made with pubsub.New, is closed the same way.
	fmt.Println("5. The application closes the hub, when main returns")
	return nil
}
