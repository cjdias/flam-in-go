// Command loader shows the cache-aside Loader of flam: reading objects
// through a cache adaptor, loading those missing from their source of
// truth and caching them. It covers the hits and misses, the single
// flight sharing one load among the concurrent readers of a key, the ttl
// and its jitter, the negative cache of the objects not found, the load
// timeout, a panicking load function, and the fail open and fail closed
// handling of a failing cache.
//
// Run it from the root of the repository:
//
//	go run ./examples/cache/loader
//
// It needs no external service: the cache is a memory adaptor and the
// source of truth a map standing for a database. The clock of the
// application is moved forward by the example, so that the expirations
// happen without waiting.
package main

import (
	"context"
	"errors"
	"fmt"
	"log"
	"sync"
	"sync/atomic"
	"time"

	"github.com/cjdias/flam-in-go/pkg/flam"
	"github.com/cjdias/flam-in-go/pkg/flam/app"
	"github.com/cjdias/flam-in-go/pkg/flam/cache"
	"github.com/cjdias/flam-in-go/pkg/flam/cache/adaptors/memory"
	"github.com/cjdias/flam-in-go/pkg/flam/cache/key_generators/field"
	"github.com/cjdias/flam-in-go/pkg/flam/cache/serializers/json"
	"github.com/cjdias/flam-in-go/pkg/flam/container"
	"github.com/cjdias/flam-in-go/pkg/flam/factory"
)

// user is the object read through the cache, keyed by its Id.
type user struct {
	Id   int
	Name string
}

// repository stands for the source of truth, such as a database table,
// counting its loads so that the example shows when the cache spares
// them.
type repository struct {
	rows  map[int]string
	loads atomic.Int32
	// gate, when not nil, holds every load until closed, so that the
	// concurrent readers of a key pile up on the single flight
	gate chan struct{}
}

// Load is the load function of the loaders, a cache.LoadFunc[user]: it
// sets the user holding its Id to its whole value, or fails with an error
// wrapping cache.ErrNotFound when no such user exists, which the negative
// cache recognises.
func (r *repository) Load(ctx context.Context, u *user) error {
	r.loads.Add(1)
	if r.gate != nil {
		select {
		case <-r.gate:
		case <-ctx.Done():
			return ctx.Err()
		}
	}
	name, ok := r.rows[u.Id]
	if !ok {
		return fmt.Errorf("user %d: %w", u.Id, cache.ErrNotFound)
	}
	u.Name = name
	return nil
}

// shiftedClock is the clock of the application, moved forward on demand.
// It embeds the real clock and only changes Now, the method the memory
// adaptor and the negative cache of the loader read the time with.
type shiftedClock struct {
	flam.IClock

	offset atomic.Int64 // the duration added to the time, in nanoseconds
}

// Now returns the time of the real clock moved forward by the offset.
func (c *shiftedClock) Now() time.Time {
	return c.IClock.Now().Add(time.Duration(c.offset.Load()))
}

// Advance moves the clock forward by d.
func (c *shiftedClock) Advance(d time.Duration) {
	c.offset.Add(int64(d))
}

// failingAdaptor is a cache adaptor whose reads fail, as a cache server
// down would, to show how a loader handles a failing cache. It embeds a
// keyed adaptor, as the loader needs the keys of the objects.
type failingAdaptor struct {
	flam.ICacheKeyedAdaptor
}

// Get fails with an error wrapping cache.ErrStorage, as the adaptors of
// flam do when their store fails.
func (failingAdaptor) Get(context.Context, ...any) ([]any, error) {
	return nil, fmt.Errorf("%w: connection refused", cache.ErrStorage)
}

func main() {
	if err := run(); err != nil {
		log.Fatal(err)
	}
}

// run holds the whole example, so that its deferred cleanups run before
// main exits, even when a step fails.
func run() error {
	// The equivalent YAML of the configuration is:
	//
	//	flam:
	//	  cache:
	//	    adaptors:
	//	      users: {driver: flam.cache.adaptors.driver.memory}
	values := container.Bag{}
	if err := values.Set(cache.AdaptorConfigPath+".users", container.Bag{
		factory.ConfigFieldDriver: memory.Driver,
	}); err != nil {
		return err
	}

	a := app.New(values)
	defer func() {
		if err := a.Close(); err != nil {
			log.Println("close:", err)
		}
	}()

	// the clock of the container, decorated so that the example moves it
	clock := &shiftedClock{}
	if err := a.Decorate(func(real flam.IClock) flam.IClock {
		clock.IClock = real
		return clock
	}); err != nil {
		return err
	}

	for _, b := range []flam.IBundle{
		cache.NewBundle(), json.NewBundle(), field.NewBundle(), memory.NewBundle(),
	} {
		if err := a.RegisterBundle(b); err != nil {
			return err
		}
	}

	return a.Invoke(func(adaptors flam.ICacheAdaptorFactory) error {
		ctx := context.Background()
		adaptor, err := adaptors.Get("users")
		if err != nil {
			return err
		}
		repo := &repository{rows: map[int]string{1: "ann", 2: "bob", 3: "carl"}}

		// NewLoader takes the adaptor, the load function and options.
		// Share one loader per adaptor and type: the single flight works
		// within a loader.
		users, err := cache.NewLoader(adaptor, repo.Load,
			// the objects loaded expire after a minute...
			cache.WithTTL(time.Minute),
			// ...plus up to 10s, at random, so that the objects loaded
			// together do not expire, and are not loaded again, together
			cache.WithJitter(10*time.Second),
			// the users not found are remembered for 5s, sparing their
			// source the reads of a user that does not exist
			cache.WithNegativeTTL(5*time.Second),
			// the time of the negative cache is read from the clock of
			// the container, as the adaptor does, rather than time.Now
			cache.WithClock(clock),
		)
		if err != nil {
			return err
		}

		fmt.Println("1. A miss loads the object and caches it, a hit does not")
		for range 2 {
			u := &user{Id: 1}
			if err := users.Get(ctx, u); err != nil {
				return err
			}
			fmt.Printf("   Get(1) = %+v, loads so far: %d\n", *u, repo.loads.Load())
		}

		// The concurrent readers missing the same key share one load:
		// the load is held until every reader is started, the readers
		// missing the key meanwhile waiting for it, and a reader coming
		// once it ended finding the object cached: the source is read
		// once.
		fmt.Println("2. Concurrent readers of a key share one load")
		repo.loads.Store(0)
		repo.gate = make(chan struct{})
		var wg sync.WaitGroup
		names := make([]string, 20)
		for i := range names {
			wg.Go(func() {
				u := &user{Id: 2}
				if err := users.Get(ctx, u); err == nil {
					names[i] = u.Name
				}
			})
		}
		close(repo.gate)
		wg.Wait()
		repo.gate = nil
		fmt.Printf("   20 readers got %q, with %d load\n", names[0], repo.loads.Load())

		// Once the ttl and its jitter elapsed, the object is loaded again,
		// picking the changes of its source.
		fmt.Println("3. The ttl bounds the life of a cached object")
		repo.rows[1] = "ann (renamed)"
		u := &user{Id: 1}
		if err := users.Get(ctx, u); err != nil {
			return err
		}
		fmt.Printf("   before the ttl: %q\n", u.Name)
		clock.Advance(71 * time.Second)
		if err := users.Get(ctx, u); err != nil {
			return err
		}
		fmt.Printf("   71s later:      %q\n", u.Name)

		// A user not found fails with the error of the load function;
		// the next reads fail at once, without loading, until the
		// negative ttl elapsed.
		fmt.Println("4. The negative cache of the objects not found")
		repo.loads.Store(0)
		for range 2 {
			err := users.Get(ctx, &user{Id: 9})
			fmt.Printf("   Get(9): not found %v, loads so far: %d\n", errors.Is(err, cache.ErrNotFound), repo.loads.Load())
		}
		repo.rows[9] = "ivy" // created meanwhile
		clock.Advance(6 * time.Second)
		ivy := &user{Id: 9}
		if err := users.Get(ctx, ivy); err != nil {
			return err
		}
		fmt.Printf("   6s later Get(9) = %+v, loads so far: %d\n", *ivy, repo.loads.Load())

		// WithLoadTimeout bounds every load, whatever the deadline of
		// the readers: a load past it fails them with the error of its
		// context.
		fmt.Println("5. The load timeout")
		slow, err := cache.NewLoader(adaptor, func(ctx context.Context, u *user) error {
			<-ctx.Done() // a source that never answers
			return ctx.Err()
		}, cache.WithLoadTimeout(50*time.Millisecond))
		if err != nil {
			return err
		}
		if err := slow.Get(ctx, &user{Id: 50}); errors.Is(err, context.DeadlineExceeded) {
			fmt.Println("   Get(50):", err)
		}

		// A panic of the load function is recovered, and fails the
		// readers with cache.ErrLoadPanic.
		fmt.Println("6. A panicking load function")
		panicky, err := cache.NewLoader(adaptor, func(context.Context, *user) error {
			panic("source corrupted")
		})
		if err != nil {
			return err
		}
		if err := panicky.Get(ctx, &user{Id: 60}); errors.Is(err, cache.ErrLoadPanic) {
			fmt.Println("   Get(60):", err)
		}

		// By default a loader fails open: a failing cache makes it load
		// from the source, the errors of the cache going to the handler
		// of WithErrorHandler: twice here, as the loader reads the cache
		// again before loading, in case another reader stored the object
		// meanwhile. WithFailClosed makes it fail instead.
		fmt.Println("7. A failing cache: fail open, or fail closed")
		broken := failingAdaptor{ICacheKeyedAdaptor: adaptor.(flam.ICacheKeyedAdaptor)}
		open, err := cache.NewLoader[user](broken, repo.Load,
			cache.WithErrorHandler(func(_ context.Context, err error) {
				fmt.Println("   error handler:", err)
			}))
		if err != nil {
			return err
		}
		bob := &user{Id: 2}
		if err := open.Get(ctx, bob); err != nil {
			return err
		}
		fmt.Printf("   fail open:   Get(2) = %+v, from the source\n", *bob)
		closed, err := cache.NewLoader[user](broken, repo.Load, cache.WithFailClosed())
		if err != nil {
			return err
		}
		if err := closed.Get(ctx, &user{Id: 2}); errors.Is(err, cache.ErrStorage) {
			fmt.Println("   fail closed: Get(2):", err)
		}

		// An invalid option fails NewLoader.
		if _, err := cache.NewLoader(adaptor, repo.Load, cache.WithTTL(-time.Second)); errors.Is(err, cache.ErrInvalidOption) {
			fmt.Println("8. An invalid option:", err)
		}
		return nil
	})
}
