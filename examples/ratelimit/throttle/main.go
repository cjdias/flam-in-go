// Command throttle shows the two ways to use the answer of a rate limit
// store, on the real clock: refusing the requests over the limit, telling
// the client when to retry, as an API does; and waiting for a token
// before each call, so that a worker never goes over the limit of the
// service it calls.
//
// Run it from the root of the repository:
//
//	go run ./examples/ratelimit/throttle
//
// It needs no external service: it uses the memory store configured by
// the memory bundle. It lasts under a second.
package main

import (
	"context"
	"fmt"
	"log"
	"math"
	"time"

	"github.com/cjdias/flam-in-go/pkg/flam"
	"github.com/cjdias/flam-in-go/pkg/flam/app"
	"github.com/cjdias/flam-in-go/pkg/flam/ratelimit"
	"github.com/cjdias/flam-in-go/pkg/flam/ratelimit/stores/memory"
)

// wait takes a token of the key, waiting for one while the bucket is
// empty, for as long as the store says, until the context is done. The
// store answers the exact time until the next token, so that a single
// wait usually suffices; the loop covers the other takers of the key
// taking that token first.
func wait(ctx context.Context, store flam.IRateLimitStore, key string, limit flam.RateLimit) error {
	for {
		allowed, retryIn, err := store.Take(ctx, key, limit)
		if err != nil || allowed {
			return err
		}
		select {
		case <-time.After(retryIn):
		case <-ctx.Done():
			return ctx.Err()
		}
	}
}

func main() {
	if err := run(); err != nil {
		log.Fatal(err)
	}
}

// run holds the whole example, so that its deferred cleanups run before
// main reports an error.
func run() error {
	// No configuration is needed: the memory bundle configures the store
	// memory.Id on its own, which is the same as the YAML:
	//
	//	flam:
	//	  ratelimit:
	//	    stores:
	//	      memory: {driver: flam.ratelimit.stores.driver.memory}
	a := app.New(nil)
	defer func() {
		if err := a.Close(); err != nil {
			log.Println("close:", err)
		}
	}()
	// Registering the memory driver alone, rather than every driver with
	// the stores bundle, links neither Redis nor the database drivers.
	for _, b := range []flam.IBundle{ratelimit.NewBundle(), memory.NewBundle()} {
		if err := a.RegisterBundle(b); err != nil {
			return err
		}
	}

	return a.Invoke(func(f flam.IRateLimitStoreFactory) error {
		store, err := f.Get(memory.Id)
		if err != nil {
			return err
		}
		ctx := context.Background()

		// 1. An API refusing the requests over the limit of a client: 5
		// requests in a burst, then 10 per second. The key is the client,
		// such as its API key or address, prefixed by the limit, so that
		// the different limits of a client never share a bucket. The REST
		// servers of flam have a middleware doing this, in
		// rest/middlewares/ratelimit.
		api := flam.RateLimit{Rate: 10, Burst: 5}
		fmt.Println("1. 7 requests of client-1 in a row, under 5 in a burst then 10/s")
		for i := range 7 {
			allowed, retryIn, err := store.Take(ctx, "api:client-1", api)
			if err != nil {
				return err
			}
			if allowed {
				fmt.Printf("   request %d: 200 OK\n", i+1)
				continue
			}
			// A refused request answers 429 Too Many Requests, telling the
			// client, in whole seconds rounded up, when to retry.
			fmt.Printf("   request %d: 429 Too Many Requests, Retry-After: %d (exactly %s)\n",
				i+1, int(math.Ceil(retryIn.Seconds())), retryIn.Round(time.Millisecond))
		}

		// 2. A worker calling a service allowing 20 calls per second,
		// with a burst of 2: waiting for a token before each call spreads
		// the calls at the rate of the limit once the burst is spent.
		service := flam.RateLimit{Rate: 20, Burst: 2}
		fmt.Println("2. a worker making 8 calls, waiting for a token before each, under 2 in a burst then 20/s")
		start := time.Now()
		for i := range 8 {
			if err := wait(ctx, store, "service:geocoder", service); err != nil {
				return err
			}
			fmt.Printf("   call %d at +%3dms\n", i+1, time.Since(start).Round(10*time.Millisecond).Milliseconds())
		}
		fmt.Println("   the first 2 calls went at once, the others every 50ms")

		// 3. A deadline bounds the wait: a context done before a token
		// comes back ends it with the error of the context.
		slow := flam.RateLimit{Rate: 0.5, Burst: 1} // a token every 2s
		if err := wait(ctx, store, "service:slow", slow); err != nil {
			return err
		}
		waitCtx, cancel := context.WithTimeout(ctx, 100*time.Millisecond)
		defer cancel()
		err = wait(waitCtx, store, "service:slow", slow)
		fmt.Println("3. waiting for a token due in 2s, with a deadline of 100ms:", err)
		return nil
	})
}
