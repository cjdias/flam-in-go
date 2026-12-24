// Command redis shows the redis locker: the locks held in a Redis server,
// so that the instances of an application sharing the server exclude each
// other. Two lockers stand for two instances; the example then looks into
// the server to show how a lock is stored, and what happens when the
// server loses it.
//
// Run it from the root of the repository:
//
//	go run ./examples/lock/redis
//
// It needs no external service: the Redis server is the in-memory one of
// the mini redis connection driver (miniredis). Against a real server,
// only the connection configuration changes, to the standard redis
// driver, as the redis examples show.
package main

import (
	"context"
	"errors"
	"fmt"
	"log"
	"time"

	"github.com/cjdias/flam-in-go/pkg/flam"
	"github.com/cjdias/flam-in-go/pkg/flam/app"
	"github.com/cjdias/flam-in-go/pkg/flam/container"
	"github.com/cjdias/flam-in-go/pkg/flam/factory"
	"github.com/cjdias/flam-in-go/pkg/flam/lock"
	"github.com/cjdias/flam-in-go/pkg/flam/lock/lockers"
	lockredis "github.com/cjdias/flam-in-go/pkg/flam/lock/lockers/redis"
	flamredis "github.com/cjdias/flam-in-go/pkg/flam/redis"
	"github.com/cjdias/flam-in-go/pkg/flam/redis/connections/mini"
)

func main() {
	if err := run(); err != nil {
		log.Fatal(err)
	}
}

// run holds the whole example, so that its deferred cleanups run before
// main reports an error.
func run() error {
	// The equivalent YAML:
	//
	//	flam:
	//	  redis:
	//	    connections:
	//	      main: {driver: flam.redis.connections.driver.mini}
	//	  lock:
	//	    lockers:
	//	      instance-a: {driver: flam.lock.lockers.driver.redis, connection: main, prefix: "orders:lock:", retry_interval: 20ms}
	//	      instance-b: {driver: flam.lock.lockers.driver.redis, connection: main, prefix: "orders:lock:", retry_interval: 20ms}
	bag := container.Bag{}
	// One Redis connection, of the mini driver: an in-memory server
	// started when the connection is created, on a free local port.
	if err := bag.Set(flamredis.ConnectionConfigPath+".main", container.Bag{
		factory.ConfigFieldDriver: mini.Driver,
	}); err != nil {
		return err
	}
	// Two lockers over that connection. In production each instance of
	// the application has a single locker; two lockers sharing a server
	// behave exactly as two instances would.
	for _, id := range []string{"instance-a", "instance-b"} {
		if err := bag.Set(lock.LockerConfigPath+"."+id, container.Bag{
			factory.ConfigFieldDriver: lockredis.Driver,
			// the id of the connection in the redis connection factory
			// ("default" unless set)
			lockredis.ConfigFieldConnection: "main",
			// the prefix of the Redis keys of the locks ("lock:" unless
			// set): the lockers sharing a prefix share their locks
			lockredis.ConfigFieldPrefix: "orders:lock:",
			// the shared fields of the lockers, as for the memory driver
			lock.ConfigFieldRetryInterval: "20ms",
			// no automatic refresh, so that the example decides when a
			// lock is refreshed (see the refresh example)
			lock.ConfigFieldAutoRefresh: false,
		}); err != nil {
			return err
		}
	}

	a := app.New(bag)
	defer func() {
		if err := a.Close(); err != nil {
			log.Println("close:", err)
		}
	}()

	// The bundles close in the reverse order of their registration:
	// register the redis bundles first, so that the lockers release their
	// locks before the connection closes.
	for _, b := range []flam.IBundle{
		flamredis.NewBundle(), mini.NewBundle(),
		lock.NewBundle(), lockers.NewBundle(),
	} {
		if err := a.RegisterBundle(b); err != nil {
			return err
		}
	}

	return a.Invoke(func(lf flam.ILockerFactory, rf flam.IRedisConnectionFactory) error {
		lockerA, err := lf.Get("instance-a")
		if err != nil {
			return err
		}
		lockerB, err := lf.Get("instance-b")
		if err != nil {
			return err
		}
		// mini.Server returns the miniredis server of a mini connection,
		// to look into its keys.
		conn, err := rf.Get("main")
		if err != nil {
			return err
		}
		server, _ := mini.Server(conn)
		ctx := context.Background()

		// 1. The two instances exclude each other.
		held, _, err := lockerA.TryAcquire(ctx, "order:7", 10*time.Second)
		if err != nil {
			return err
		}
		fmt.Println("1. instance-a holds order:7, fence", held.Fence())
		_, ok, err := lockerB.TryAcquire(ctx, "order:7", 10*time.Second)
		if err != nil {
			return err
		}
		fmt.Println("   instance-b TryAcquire(order:7) =", ok)

		// 2. How the lock is stored: the key of the prefix and the lock
		// key, holding the token of the acquisition, set with SET NX PX
		// so that it expires after the ttl; and the fence key, with the
		// ":fence" suffix, incremented at each acquisition and never
		// expiring, so that the fences keep increasing.
		value, _ := server.Get("orders:lock:order:7")
		fence, _ := server.Get("orders:lock:order:7" + lockredis.FenceSuffix)
		fmt.Println("2. the server holds:")
		fmt.Printf("   orders:lock:order:7       = token %s... (ttl %s), the token of the lock %s...\n",
			value[:8], server.TTL("orders:lock:order:7"), held.Token()[:8])
		fmt.Printf("   orders:lock:order:7%s = %s (no ttl)\n", lockredis.FenceSuffix, fence)

		// 3. Releasing it lets the other instance take it, with the next
		// fence. Acquire waits while instance-a still holds it.
		acquired := make(chan flam.ILock, 1)
		go func() {
			l, err := lockerB.Acquire(ctx, "order:7", 10*time.Second)
			if err != nil {
				log.Println("acquire:", err)
				close(acquired)
				return
			}
			acquired <- l
		}()
		if err := held.Release(ctx); err != nil {
			return err
		}
		heldB, ok := <-acquired
		if !ok {
			return errors.New("instance-b did not acquire the lock")
		}
		fmt.Println("3. instance-a released order:7; instance-b waited and got it, fence", heldB.Fence())

		// 4. A lock removed from the server, such as by an operator, or
		// expired while its holder stalled, is lost: the next refresh,
		// run by a Lua script extending the key only when it still holds
		// the token, fails with lock.ErrNotHeld, and the Lost channel of
		// the lock closes, telling the holder to stop.
		server.Del("orders:lock:order:7")
		err = heldB.Refresh(ctx, 10*time.Second)
		fmt.Println("4. the key was removed from the server: Refresh fails with ErrNotHeld =",
			errors.Is(err, lock.ErrNotHeld))
		select {
		case <-heldB.Lost():
			fmt.Println("   the Lost channel of the lock is closed")
		default:
			return errors.New("the lock is not lost")
		}

		// 5. A key ending with the fence suffix is refused, as its lock
		// would be the fence of another key.
		_, _, err = lockerA.TryAcquire(ctx, "order:7"+lockredis.FenceSuffix, time.Second)
		fmt.Println("5. TryAcquire(order:7:fence) fails with ErrInvalidKey =", errors.Is(err, lock.ErrInvalidKey))

		// 6. When the server cannot be reached, the lockers fail with
		// lock.ErrStorage, wrapping the error of Redis.
		server.SetError("server down")
		_, _, err = lockerA.TryAcquire(ctx, "order:8", time.Second)
		fmt.Println("6. with the server failing, TryAcquire fails with ErrStorage =", errors.Is(err, lock.ErrStorage))
		server.SetError("")
		return nil
	})
}
