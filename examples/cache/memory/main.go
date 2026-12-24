// Command memory shows the cache feature of flam with the memory adaptor,
// which caches objects in a map of the process: storing, checking, getting
// and removing objects, the keys they are stored under, ephemeral values
// expiring on the clock of the application, the eviction of the least
// recently used value once the adaptor is full, and the errors of the
// adaptor.
//
// Run it from the root of the repository:
//
//	go run ./examples/cache/memory
//
// It needs no external service. A memory adaptor holds its values in the
// process alone: the values are lost when it exits and not shared with
// other processes, which examples/cache/redis and examples/cache/invalidating
// address.
package main

import (
	"context"
	"errors"
	"fmt"
	"log"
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

// user is the cached object. The adaptor stores it under the key its key
// generator gives, by default the field generator keying it by its type
// and its Id field ("main.user:1"), as the string its serializer gives,
// by default the JSON one, so only its exported fields are cached.
type user struct {
	Id   int
	Name string
}

// shiftedClock is the clock of the application, moved forward on demand,
// so that the example shows values expiring without waiting for them. It
// embeds the real clock, a flam.IClock, and only changes Now, the method
// the memory adaptor reads the time with.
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

func main() {
	if err := run(); err != nil {
		log.Fatal(err)
	}
}

// run holds the whole example, so that its deferred cleanups run before
// main exits, even when a step fails.
func run() error {
	// The adaptors are configured under cache.AdaptorConfigPath
	// ("flam.cache.adaptors"), one entry per adaptor id. The equivalent
	// YAML is:
	//
	//	flam:
	//	  cache:
	//	    adaptors:
	//	      users:
	//	        driver: flam.cache.adaptors.driver.memory
	//	        max_entries: 2
	//	        sweep_period: 1m
	//
	// The serializer and key generator fields, left out, take the
	// defaults set by the json and field bundles: the "json" serializer
	// and the "field" key generator.
	values := container.Bag{}
	if err := values.Set(cache.AdaptorConfigPath+".users", container.Bag{
		factory.ConfigFieldDriver: memory.Driver,
		// the adaptor holds two values at most, evicting the least
		// recently used one to store another (memory.DefaultMaxEntries,
		// 10000, when left out)
		memory.ConfigFieldMaxEntries: 2,
		// the writes remove every expired value once per period, so that
		// the values never read again do not stay forever; zero disables
		// the sweep (memory.DefaultSweepPeriod, a minute, when left out)
		memory.ConfigFieldSweepPeriod: "1m",
	}); err != nil {
		return err
	}

	a := app.New(values)
	defer func() {
		// closes the cache bundle, and so the adaptor factory
		if err := a.Close(); err != nil {
			log.Println("close:", err)
		}
	}()

	// The core clock bundle provides the flam.IClock: decorate it, rather
	// than provide another, to replace it in the container. The memory
	// adaptors read the time of their ephemeral values from it.
	clock := &shiftedClock{}
	if err := a.Decorate(func(real flam.IClock) flam.IClock {
		clock.IClock = real
		return clock
	}); err != nil {
		return err
	}

	// cache.NewBundle provides the serializer, key generator and adaptor
	// factories; the driver bundles provide their creators and, for json
	// and field, a default serializer and key generator.
	fmt.Println("1. Register the cache bundle and its drivers")
	for _, b := range []flam.IBundle{
		cache.NewBundle(), json.NewBundle(), field.NewBundle(), memory.NewBundle(),
	} {
		if err := a.RegisterBundle(b); err != nil {
			return err
		}
	}

	return a.Invoke(func(adaptors flam.ICacheAdaptorFactory) error {
		ctx := context.Background()
		users, err := adaptors.Get("users")
		if err != nil {
			return err
		}

		// Every method takes any number of objects, handled in one go.
		fmt.Println("2. Set, Has and Get")
		if err := users.Set(ctx, &user{Id: 1, Name: "ann"}, &user{Id: 2, Name: "bob"}); err != nil {
			return err
		}
		has, err := users.Has(ctx, &user{Id: 1}, &user{Id: 3})
		if err != nil {
			return err
		}
		fmt.Println("   Has(1, 3) =", has)

		// Get fills the objects holding only their identity with the
		// cached values, and returns nil for those missing, left as they
		// are.
		ann, carl := &user{Id: 1}, &user{Id: 3, Name: "unchanged"}
		found, err := users.Get(ctx, ann, carl)
		if err != nil {
			return err
		}
		fmt.Printf("   Get(1, 3) = %+v, found %v; %+v, found %v\n", *ann, found[0] != nil, *carl, found[1] != nil)

		// The values are stored serialized: Get fills a copy, never the
		// object given to Set, so that changing one changes nothing else.
		ann.Name = "changed locally"
		again := &user{Id: 1}
		if _, err := users.Get(ctx, again); err != nil {
			return err
		}
		fmt.Println("   the cached name is still", again.Name)

		// The adaptors of flam are flam.ICacheKeyedAdaptor values too,
		// telling the keys of the objects and removing values by key.
		fmt.Println("3. Keys and DelKeys")
		keyed, ok := users.(flam.ICacheKeyedAdaptor)
		if !ok {
			return errors.New("not a keyed adaptor")
		}
		keys, err := keyed.Keys(&user{Id: 1}, &user{Id: 2})
		if err != nil {
			return err
		}
		fmt.Println("   Keys(1, 2) =", keys)
		if err := keyed.DelKeys(ctx, keys[1]); err != nil {
			return err
		}
		has, _ = users.Has(ctx, &user{Id: 2})
		fmt.Printf("   after DelKeys(%s) Has(2) = %v\n", keys[1], has)

		// A full adaptor evicts the least recently used value, set or
		// got: reading 1 makes 2 the one evicted when 3 is stored.
		fmt.Println("4. Eviction of the least recently used value")
		if err := users.Set(ctx, &user{Id: 2, Name: "bob"}); err != nil {
			return err
		}
		if _, err := users.Get(ctx, &user{Id: 1}); err != nil {
			return err
		}
		if err := users.Set(ctx, &user{Id: 3, Name: "carl"}); err != nil {
			return err
		}
		has, _ = users.Has(ctx, &user{Id: 1}, &user{Id: 2}, &user{Id: 3})
		fmt.Println("   Has(1, 2, 3) =", has)

		// SetEphemeral stores values expiring after the ttl, measured on
		// the clock of the container: moving it forward expires them.
		fmt.Println("5. Ephemeral values")
		if err := users.SetEphemeral(ctx, 30*time.Second, &user{Id: 4, Name: "dan"}); err != nil {
			return err
		}
		has, _ = users.Has(ctx, &user{Id: 4})
		fmt.Println("   just stored, Has(4) =", has)
		clock.Advance(31 * time.Second)
		has, _ = users.Has(ctx, &user{Id: 4})
		fmt.Println("   31s later, Has(4) =", has)

		// Del removes the values of the objects, if any.
		fmt.Println("6. Del")
		if err := users.Del(ctx, &user{Id: 1}, &user{Id: 99}); err != nil {
			return err
		}
		has, _ = users.Has(ctx, &user{Id: 1})
		fmt.Println("   after Del(1, 99) Has(1) =", has)

		// The errors wrap the sentinels of the cache package, shared by
		// every driver, or those of the driver.
		fmt.Println("7. Errors")
		if err := users.SetEphemeral(ctx, 0, &user{Id: 5}); errors.Is(err, memory.ErrInvalidTTL) {
			fmt.Println("   SetEphemeral with no ttl:", err)
		}
		// the field key generator needs a named type, keys holding it
		anonymous := &struct{ Id int }{Id: 6}
		if err := users.Set(ctx, anonymous); errors.Is(err, cache.ErrKey) {
			fmt.Println("   Set of an unnamed type:", err)
		}
		// a done context fails the call with cache.ErrStorage
		done, cancel := context.WithCancel(ctx)
		cancel()
		if _, err := users.Get(done, &user{Id: 3}); errors.Is(err, cache.ErrStorage) && errors.Is(err, context.Canceled) {
			fmt.Println("   Get with a done context:", err)
		}
		return nil
	})
}
