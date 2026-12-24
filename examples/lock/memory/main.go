// Command memory shows the basics of the lock feature with the in-process
// memory locker: configuring a locker, acquiring a lock with TryAcquire
// and Acquire, contention between goroutines, giving up waiting with a
// context deadline, releasing, and the errors the lockers return.
//
// Run it from the root of the repository:
//
//	go run ./examples/lock/memory
//
// It needs no external service. The memory locker only excludes the
// goroutines sharing it, which suits tests and applications running a
// single instance; the redis example shows the locker shared by several
// instances.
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
	"github.com/cjdias/flam-in-go/pkg/flam/lock"
	"github.com/cjdias/flam-in-go/pkg/flam/lock/lockers"
	"github.com/cjdias/flam-in-go/pkg/flam/lock/lockers/memory"
)

func main() {
	if err := run(); err != nil {
		log.Fatal(err)
	}
}

// run holds the whole example, so that its deferred cleanups run before
// main reports an error.
func run() error {
	// The configuration of the lockers lives at lock.LockerConfigPath
	// ("flam.lock.lockers"), one entry per locker id. The equivalent YAML:
	//
	//	flam:
	//	  lock:
	//	    lockers:
	//	      main:
	//	        driver: flam.lock.lockers.driver.memory
	//	        retry_interval: 20ms
	//	        retry_jitter: 5ms
	//	        auto_refresh: true
	bag := container.Bag{}
	if err := bag.Set(lock.LockerConfigPath+".main", container.Bag{
		// the driver picks the creator of the locker: memory.Driver keeps
		// the locks in a map of this process
		factory.ConfigFieldDriver: memory.Driver,
		// the time Acquire waits before trying again to take a lock
		// another holds (100ms unless set)
		lock.ConfigFieldRetryInterval: "20ms",
		// a random time, up to this, added to each wait, so that the
		// waiters of a key do not all try again at the same instant
		// (50ms unless set)
		lock.ConfigFieldRetryJitter: "5ms",
		// the locker refreshes the locks it holds every third of their
		// ttl, so that a lock stays held while its holder lives (true
		// unless set); the refresh example shows both settings
		lock.ConfigFieldAutoRefresh: true,
	}); err != nil {
		return err
	}

	a := app.New(bag)
	// Closing the application closes the locker factory, and so its
	// lockers, which release the locks they still hold.
	defer func() {
		if err := a.Close(); err != nil {
			log.Println("close:", err)
		}
	}()

	// lock.NewBundle provides the flam.ILockerFactory; lockers.NewBundle
	// registers every locker driver, memory and redis. A program may
	// register memory.NewBundle alone instead, but never both.
	for _, b := range []flam.IBundle{lock.NewBundle(), lockers.NewBundle()} {
		if err := a.RegisterBundle(b); err != nil {
			return err
		}
	}

	// The locker is taken from its factory by id: it is created on first
	// use, from its configuration, then kept.
	return a.Invoke(func(f flam.ILockerFactory) error {
		locker, err := f.Get("main")
		if err != nil {
			return err
		}
		fmt.Println("1. got the locker", locker.Id(), "from the factory, among", f.Available())
		ctx := context.Background()

		if err := tryAcquire(ctx, locker); err != nil {
			return err
		}
		if err := contend(ctx, locker); err != nil {
			return err
		}
		if err := deadline(ctx, locker); err != nil {
			return err
		}
		return failures(ctx, locker)
	})
}

// tryAcquire shows TryAcquire, which never waits: it takes the lock when
// free and returns false at once when another holds it.
func tryAcquire(ctx context.Context, locker flam.ILocker) error {
	// A lock is taken on a string key, for a ttl: should the holder crash
	// without releasing it, the lock expires once the ttl elapsed, so that
	// the others are not blocked forever.
	held, ok, err := locker.TryAcquire(ctx, "invoice:42", 5*time.Second)
	if err != nil {
		return err
	}
	// Each acquisition gets a random token, the proof of the holder, and
	// a fence, a number increasing with every acquisition of the key.
	fmt.Printf("2. TryAcquire(invoice:42) = %v, token %s..., fence %d\n", ok, held.Token()[:8], held.Fence())

	// The key is held: a second TryAcquire, as by another goroutine,
	// returns false with no error.
	_, ok, err = locker.TryAcquire(ctx, "invoice:42", 5*time.Second)
	if err != nil {
		return err
	}
	fmt.Println("   TryAcquire(invoice:42) again =", ok, "(held by the first acquisition)")

	// Other keys are independent locks.
	other, ok, err := locker.TryAcquire(ctx, "invoice:43", 5*time.Second)
	if err != nil {
		return err
	}
	fmt.Println("   TryAcquire(invoice:43) =", ok, "(another key, another lock)")

	// Release frees the key. It only removes the lock still held under the
	// token of this acquisition, so that a holder whose lock expired never
	// releases the lock of the next holder.
	if err := held.Release(ctx); err != nil {
		return err
	}
	if err := other.Release(ctx); err != nil {
		return err
	}
	// The Lost channel of a lock is closed once it is no longer held:
	// released, expired, or ended by the closing of its locker.
	<-held.Lost()
	fmt.Println("   released both locks: their Lost channel is closed")

	again, _, err := locker.TryAcquire(ctx, "invoice:42", 5*time.Second)
	if err != nil {
		return err
	}
	fmt.Println("   acquired invoice:42 again, with the next fence:", again.Fence())
	return again.Release(ctx)
}

// contend shows Acquire, which waits while another holds the lock: three
// goroutines increment a counter, each under the lock, so that they run
// their critical sections one at a time.
func contend(ctx context.Context, locker flam.ILocker) error {
	fmt.Println("3. three workers contend for the lock of report:daily with Acquire")
	var (
		wg      sync.WaitGroup
		mu      sync.Mutex // guards the slices below, not the critical section
		order   []string
		errs    []error
		running int // the workers in their critical section, at most 1
	)
	for _, name := range []string{"worker-a", "worker-b", "worker-c"} {
		wg.Go(func() {
			// Acquire tries, then waits the retry interval and tries again,
			// until it holds the lock or its context is done.
			held, err := locker.Acquire(ctx, "report:daily", time.Second)
			if err != nil {
				mu.Lock()
				errs = append(errs, err)
				mu.Unlock()
				return
			}
			mu.Lock()
			running++
			order = append(order, fmt.Sprintf("%s (fence %d, %d running)", name, held.Fence(), running))
			mu.Unlock()

			time.Sleep(30 * time.Millisecond) // the work done under the lock

			mu.Lock()
			running--
			mu.Unlock()
			if err := held.Release(ctx); err != nil {
				mu.Lock()
				errs = append(errs, err)
				mu.Unlock()
			}
		})
	}
	wg.Wait()
	if err := errors.Join(errs...); err != nil {
		return err
	}
	for _, line := range order {
		fmt.Println("   held by", line)
	}
	return nil
}

// deadline shows how a waiting Acquire gives up: when its context is done
// before the lock is free, it fails with lock.ErrNotAcquired, along with
// the error of the context.
func deadline(ctx context.Context, locker flam.ILocker) error {
	held, err := locker.Acquire(ctx, "export", time.Minute)
	if err != nil {
		return err
	}
	defer func() { _ = held.Release(ctx) }()

	waitCtx, cancel := context.WithTimeout(ctx, 100*time.Millisecond)
	defer cancel()
	start := time.Now()
	_, err = locker.Acquire(waitCtx, "export", time.Minute)
	fmt.Printf("4. Acquire(export) while held, with a 100ms deadline, gave up after ~%dms\n",
		time.Since(start).Round(50*time.Millisecond).Milliseconds())
	fmt.Println("   errors.Is(err, lock.ErrNotAcquired) =", errors.Is(err, lock.ErrNotAcquired))
	fmt.Println("   errors.Is(err, context.DeadlineExceeded) =", errors.Is(err, context.DeadlineExceeded))
	return nil
}

// failures shows the other errors of the lockers. Every error is a
// *flam.Error wrapping a sentinel of the lock package, the same whatever
// the driver, and holding the locker id and the key in its context.
func failures(ctx context.Context, locker flam.ILocker) error {
	fmt.Println("5. the errors of the lockers")

	_, _, err := locker.TryAcquire(ctx, "", time.Second)
	fmt.Println("   empty key:       errors.Is(err, lock.ErrInvalidKey) =", errors.Is(err, lock.ErrInvalidKey))

	_, _, err = locker.TryAcquire(ctx, "job", time.Microsecond)
	fmt.Println("   ttl under 1ms:   errors.Is(err, lock.ErrInvalidTTL) =", errors.Is(err, lock.ErrInvalidTTL))

	held, _, err := locker.TryAcquire(ctx, "job", time.Second)
	if err != nil {
		return err
	}
	if err := held.Release(ctx); err != nil {
		return err
	}
	err = held.Release(ctx)
	fmt.Println("   release twice:   errors.Is(err, lock.ErrNotHeld) =", errors.Is(err, lock.ErrNotHeld))
	err = held.Refresh(ctx, time.Second)
	fmt.Println("   refresh after:   errors.Is(err, lock.ErrNotHeld) =", errors.Is(err, lock.ErrNotHeld))

	var flamErr *flam.Error
	if errors.As(err, &flamErr) {
		fmt.Println("   error context:", flamErr.Context())
	}

	// A closed locker releases its locks and refuses new ones. Here the
	// locker is closed by hand; usually the application closes it.
	if err := locker.Close(); err != nil {
		return err
	}
	_, _, err = locker.TryAcquire(ctx, "job", time.Second)
	fmt.Println("   closed locker:   errors.Is(err, lock.ErrClosed) =", errors.Is(err, lock.ErrClosed))
	return nil
}
