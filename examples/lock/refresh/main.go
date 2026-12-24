// Command refresh shows the ttl of the locks and how they stay held: the
// automatic refresh of the lockers, the manual Refresh of a lock, a lock
// expiring when nobody refreshes it, and the pattern of a long work
// cancelled as soon as its lock is lost.
//
// Run it from the root of the repository:
//
//	go run ./examples/lock/refresh
//
// It needs no external service: it uses memory lockers, whose ttl and
// refreshes behave as those of the redis lockers. It lasts about a
// second, as it lets short ttls elapse.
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
	"github.com/cjdias/flam-in-go/pkg/flam/lock/lockers/memory"
)

// ttl is the ttl of the locks of the example, short so that it elapses
// quickly. Real ttls are of seconds: the longest a crashed holder keeps a
// lock, and the longest a holder may be cut from its backend before its
// lock is lost.
const ttl = 150 * time.Millisecond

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
	//	  lock:
	//	    defaults:
	//	      lockers:
	//	        retry_interval: 10ms
	//	    lockers:
	//	      auto:   {driver: flam.lock.lockers.driver.memory, auto_refresh: true}
	//	      manual: {driver: flam.lock.lockers.driver.memory, auto_refresh: false}
	bag := container.Bag{}
	for path, value := range map[string]any{
		// The fields shared by the locker drivers take their defaults
		// from lock.LockerDefaultsConfigPath when a locker leaves them
		// out, such as the retry interval of every locker here.
		lock.DefaultRetryIntervalConfigPath: "10ms",
		// auto refreshes its locks every third of their ttl, with that
		// ttl, so that they stay held until released.
		lock.LockerConfigPath + ".auto": container.Bag{
			factory.ConfigFieldDriver:   memory.Driver,
			lock.ConfigFieldAutoRefresh: true,
		},
		// manual leaves its locks expire unless refreshed by hand.
		lock.LockerConfigPath + ".manual": container.Bag{
			factory.ConfigFieldDriver:   memory.Driver,
			lock.ConfigFieldAutoRefresh: false,
		},
	} {
		if err := bag.Set(path, value); err != nil {
			return err
		}
	}

	a := app.New(bag)
	defer func() {
		if err := a.Close(); err != nil {
			log.Println("close:", err)
		}
	}()
	for _, b := range []flam.IBundle{lock.NewBundle(), lockers.NewBundle()} {
		if err := a.RegisterBundle(b); err != nil {
			return err
		}
	}

	return a.Invoke(func(f flam.ILockerFactory) error {
		auto, err := f.Get("auto")
		if err != nil {
			return err
		}
		manual, err := f.Get("manual")
		if err != nil {
			return err
		}
		ctx := context.Background()

		// 1. Both lockers take a lock of the same ttl; the one of the
		// manual locker expires once it elapsed, as nobody refreshes it,
		// while the automatic refreshes keep the other one held.
		autoLock, err := auto.Acquire(ctx, "job", ttl)
		if err != nil {
			return err
		}
		manualLock, err := manual.Acquire(ctx, "job", ttl)
		if err != nil {
			return err
		}
		start := time.Now()
		fmt.Println("1. both lockers hold a lock of job for", ttl)
		select {
		case <-manualLock.Lost():
			fmt.Printf("   the lock of manual is lost after ~%dms: nobody refreshed it\n",
				time.Since(start).Round(50*time.Millisecond).Milliseconds())
		case <-time.After(5 * time.Second):
			return errors.New("the lock of manual did not expire")
		}
		// wait a few more ttls: the lock of auto is still held
		select {
		case <-autoLock.Lost():
			return errors.New("the lock of auto was lost")
		case <-time.After(3 * ttl):
		}
		_, held, err := auto.TryAcquire(ctx, "job", ttl)
		if err != nil {
			return err
		}
		fmt.Printf("   after %s, the lock of auto is still held (TryAcquire = %v): it is refreshed every %s\n",
			4*ttl, held, ttl/3)
		if err := autoLock.Release(ctx); err != nil {
			return err
		}

		// 2. Without automatic refresh, the holder refreshes the lock
		// itself, before its ttl elapses. Refresh may also change the ttl:
		// the following refreshes, automatic ones included, keep it.
		lk, err := manual.Acquire(ctx, "batch", ttl)
		if err != nil {
			return err
		}
		fmt.Println("2. manual holds batch, refreshing it by hand every", ttl/2)
		for i := range 4 {
			time.Sleep(ttl / 2) // a step of the work
			if err := lk.Refresh(ctx, ttl); err != nil {
				return err
			}
			fmt.Printf("   step %d done, lock refreshed\n", i+1)
		}
		fmt.Printf("   the lock is still held after %s, beyond its ttl of %s\n", 2*ttl, ttl)
		if err := lk.Release(ctx); err != nil {
			return err
		}

		// 3. A long work should stop as soon as its lock is lost, as
		// another holder may take it then: derive its context from the
		// Lost channel. Here nobody refreshes the lock, so that it is lost
		// during the work, which notices it through its context.
		lk, err = manual.Acquire(ctx, "migration", ttl)
		if err != nil {
			return err
		}
		workCtx, cancel := context.WithCancel(ctx)
		defer cancel()
		go func() {
			select {
			case <-lk.Lost():
				cancel()
			case <-workCtx.Done():
			}
		}()
		fmt.Println("3. a long work runs under the lock of migration, with no refresh")
		steps := 0
	work:
		for {
			select {
			case <-workCtx.Done():
				break work
			case <-time.After(ttl / 3):
				steps++
			}
		}
		fmt.Printf("   the work stopped after %d steps, as its context was cancelled when the lock was lost\n", steps)
		err = lk.Refresh(ctx, ttl)
		fmt.Println("   refreshing the lost lock fails with ErrNotHeld =", errors.Is(err, lock.ErrNotHeld))
		return nil
	})
}
