// Command memory shows the token buckets of the rate limit feature with
// the in-process memory store: the burst of a bucket, the wait reported
// once it is empty, its refill over time, the independent buckets of the
// keys, the bound on the number of buckets held, and the errors of the
// stores.
//
// Run it from the root of the repository:
//
//	go run ./examples/ratelimit/memory
//
// It needs no external service. The stores read the time from the clock of
// the container, which the example replaces with a clock it moves by
// hand, so that the refills are exact and instant; the throttle example
// shows the stores on the real clock.
package main

import (
	"context"
	"errors"
	"fmt"
	"log"
	"sync"
	"time"

	"github.com/cjdias/flam-in-go/pkg/flam"
	"github.com/cjdias/flam-in-go/pkg/flam/app"
	"github.com/cjdias/flam-in-go/pkg/flam/container"
	"github.com/cjdias/flam-in-go/pkg/flam/factory"
	"github.com/cjdias/flam-in-go/pkg/flam/ratelimit"
	"github.com/cjdias/flam-in-go/pkg/flam/ratelimit/stores"
	"github.com/cjdias/flam-in-go/pkg/flam/ratelimit/stores/memory"
)

// manualClock is the clock of the container, but for Now, which returns a
// time moved forward by Advance only. Embedding the clock of the container
// keeps its other methods, which the stores do not use.
type manualClock struct {
	flam.IClock

	mu  sync.Mutex
	now time.Time
}

// Now returns the time of the clock.
func (c *manualClock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.now
}

// Advance moves the time of the clock forward by d.
func (c *manualClock) Advance(d time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.now = c.now.Add(d)
}

func main() {
	if err := run(); err != nil {
		log.Fatal(err)
	}
}

// run holds the whole example, so that its deferred cleanups run before
// main reports an error.
func run() error {
	// The memory bundle configures a store of id memory.Id ("memory") on
	// its own, holding up to 10000 buckets. The example adds a "small"
	// one, holding two buckets at most. The equivalent YAML:
	//
	//	flam:
	//	  ratelimit:
	//	    stores:
	//	      small: {driver: flam.ratelimit.stores.driver.memory, max_keys: 2}
	bag := container.Bag{}
	if err := bag.Set(ratelimit.StoreConfigPath+".small", container.Bag{
		factory.ConfigFieldDriver: memory.Driver,
		// the maximum number of buckets held: over it, the least recently
		// taken bucket is dropped
		memory.ConfigFieldMaxKeys: 2,
	}); err != nil {
		return err
	}

	a := app.New(bag)
	defer func() {
		if err := a.Close(); err != nil {
			log.Println("close:", err)
		}
	}()

	// ratelimit.NewBundle provides the flam.IRateLimitStoreFactory, and
	// stores.NewBundle registers every store driver: memory, redis and
	// database. A program may register memory.NewBundle alone instead.
	for _, b := range []flam.IBundle{ratelimit.NewBundle(), stores.NewBundle()} {
		if err := a.RegisterBundle(b); err != nil {
			return err
		}
	}

	// The clock is provided by a core bundle: decorate it, rather than
	// provide another one, to replace it, here with the manual clock.
	clock := &manualClock{now: time.Date(2026, 12, 24, 10, 0, 0, 0, time.UTC)}
	if err := a.Decorate(func(c flam.IClock) flam.IClock {
		clock.IClock = c
		return clock
	}); err != nil {
		return err
	}

	return a.Invoke(func(f flam.IRateLimitStoreFactory) error {
		fmt.Println("1. the stores available:", f.Available())
		store, err := f.Get(memory.Id)
		if err != nil {
			return err
		}
		ctx := context.Background()

		// A limit is a token bucket: Burst tokens when full, refilled at
		// Rate tokens per second, one token taken per request. This one
		// allows bursts of 3 requests, then 2 per second.
		limit := flam.RateLimit{Rate: 2, Burst: 3}

		// take takes a token of the key and prints the outcome: whether
		// there was one, or else the time until there is.
		take := func(key string) error {
			allowed, wait, err := store.Take(ctx, key, limit)
			if err != nil {
				return err
			}
			if allowed {
				fmt.Printf("   %s: take %-5s allowed\n", clock.Now().Format("15:04:05.000"), key)
			} else {
				fmt.Printf("   %s: take %-5s refused, retry in %s\n", clock.Now().Format("15:04:05.000"), key, wait)
			}
			return nil
		}

		// 2. A full bucket allows a burst, then refuses until it refills.
		fmt.Println("2. the burst of 3 of alice, then an empty bucket")
		for range 4 {
			if err := take("alice"); err != nil {
				return err
			}
		}

		// 3. At 2 tokens per second, a token comes back every 500ms.
		fmt.Println("3. 500ms later, one token came back")
		clock.Advance(500 * time.Millisecond)
		for range 2 {
			if err := take("alice"); err != nil {
				return err
			}
		}

		// 4. The buckets of the keys are independent: bob, such as
		// another client, has a full bucket of his own.
		fmt.Println("4. bob has a bucket of his own")
		if err := take("bob"); err != nil {
			return err
		}

		// 5. A bucket fills up again, up to its burst, never beyond: a
		// store drops the bucket of a key once full, a missing bucket
		// being a full one.
		fmt.Println("5. 10s later the bucket of alice is full again, and holds 3 tokens, not 20")
		clock.Advance(10 * time.Second)
		for range 4 {
			if err := take("alice"); err != nil {
				return err
			}
		}

		// 6. The bound of the store: the small store holds 2 buckets, so
		// that taking from a third key drops the least recently taken
		// bucket, whose key then finds it full, as a refill: no clock
		// move here, so that only the drop refills a bucket. The bound
		// keeps the memory of a store under a flood of keys.
		small, err := f.Get("small")
		if err != nil {
			return err
		}
		one := flam.RateLimit{Rate: 1, Burst: 1}
		fmt.Println("6. the small store holds 2 buckets of 1 token")
		for _, key := range []string{"k1", "k2", "k1", "k3", "k2"} {
			allowed, _, err := small.Take(ctx, key, one)
			if err != nil {
				return err
			}
			fmt.Printf("   take %s allowed=%v\n", key, allowed)
		}
		fmt.Println("   k1 was refused, its bucket being empty; k3 then dropped the bucket of k2,")
		fmt.Println("   the least recently taken, so that k2 found it full again")

		// 7. The errors of the stores wrap the sentinels of the ratelimit
		// package, whatever the driver.
		fmt.Println("7. the errors of the stores")
		_, _, err = store.Take(ctx, "", limit)
		fmt.Println("   empty key:   errors.Is(err, ratelimit.ErrInvalidKey) =", errors.Is(err, ratelimit.ErrInvalidKey))
		bad := flam.RateLimit{Rate: 0, Burst: 3}
		_, _, err = store.Take(ctx, "alice", bad)
		fmt.Println("   rate of 0:   errors.Is(err, ratelimit.ErrInvalidLimit) =", errors.Is(err, ratelimit.ErrInvalidLimit))
		// ratelimit.IsValid checks a limit beforehand, such as one read
		// from the configuration.
		fmt.Println("   ratelimit.IsValid(rate 0) =", ratelimit.IsValid(bad), "; IsValid(rate 2, burst 3) =", ratelimit.IsValid(limit))
		return nil
	})
}
