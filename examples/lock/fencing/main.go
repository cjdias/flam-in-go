// Command fencing shows why the writes guarded by a lock should carry its
// fencing token: a holder that stalls past the ttl of its lock loses it
// without knowing, and another holder takes it meanwhile. When the stalled
// holder wakes up and writes, only the fence lets the resource tell its
// write is stale and refuse it.
//
// Run it from the root of the repository:
//
//	go run ./examples/lock/fencing
//
// It needs no external service: it uses the memory locker, whose fences
// behave as those of the redis locker.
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

// errStaleFence is the error of a write carrying a fence lower than the
// last one the resource saw.
var errStaleFence = errors.New("stale fence")

// fencedFile is the resource the lock guards, such as a file in a bucket
// or a row of a database. It remembers the highest fence it saw and
// refuses the writes of a lower one: the check lives in the resource, as
// only the resource sees the writes in the order they really happen.
// With a database, the same check is a conditional update, such as
// "UPDATE reports SET body = ?, fence = ? WHERE id = ? AND fence < ?".
type fencedFile struct {
	mu        sync.Mutex
	lastFence int64
	content   string
}

// Write stores the content when the fence is not lower than the last one
// seen, and fails with errStaleFence otherwise.
func (f *fencedFile) Write(fence int64, content string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if fence < f.lastFence {
		return fmt.Errorf("%w: %d < %d", errStaleFence, fence, f.lastFence)
	}
	f.lastFence, f.content = fence, content
	return nil
}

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
	//	    lockers:
	//	      main: {driver: flam.lock.lockers.driver.memory, retry_interval: 10ms, retry_jitter: 0s, auto_refresh: false}
	bag := container.Bag{}
	if err := bag.Set(lock.LockerConfigPath+".main", container.Bag{
		factory.ConfigFieldDriver:     memory.Driver,
		lock.ConfigFieldRetryInterval: "10ms",
		lock.ConfigFieldRetryJitter:   "0s",
		// Without automatic refresh, a lock expires once its ttl elapsed,
		// as it would for a holder stalled by a long garbage collection
		// pause or a network partition, its refreshes never running.
		lock.ConfigFieldAutoRefresh: false,
	}); err != nil {
		return err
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
		locker, err := f.Get("main")
		if err != nil {
			return err
		}
		ctx := context.Background()
		file := &fencedFile{}
		const ttl = 150 * time.Millisecond

		// 1. Holder A takes the lock, then stalls.
		heldA, err := locker.Acquire(ctx, "report", ttl)
		if err != nil {
			return err
		}
		fmt.Println("1. holder A acquired the lock, fence", heldA.Fence(), "- and stalls")

		// 2. Holder B waits for the lock, which it gets once the lock of
		// A expired, with a higher fence, and writes.
		doneB := make(chan error, 1)
		go func() {
			heldB, err := locker.Acquire(ctx, "report", ttl)
			if err != nil {
				doneB <- err
				return
			}
			defer func() { _ = heldB.Release(ctx) }()
			fmt.Println("2. the lock of A expired: holder B acquired it, fence", heldB.Fence())
			if err := file.Write(heldB.Fence(), "report written by B"); err != nil {
				doneB <- err
				return
			}
			fmt.Println("   B wrote the report with fence", heldB.Fence())
			doneB <- nil
		}()
		if err := <-doneB; err != nil {
			return err
		}

		// 3. A wakes up. Its Lost channel was closed when its ttl
		// elapsed: a holder checking it, or the context derived from it,
		// before each write would stop here. A holder that does not, as a
		// write already on its way, reaches the resource, which refuses
		// it thanks to its fence.
		select {
		case <-heldA.Lost():
			fmt.Println("3. A wakes up: its Lost channel is closed, it should stop, but writes anyway")
		case <-time.After(time.Second):
			return errors.New("the lock of A is not lost")
		}
		err = file.Write(heldA.Fence(), "report written by A")
		fmt.Println("   the write of A is refused:", err)
		if !errors.Is(err, errStaleFence) {
			return errors.New("the stale write was accepted")
		}

		// 4. The release of A fails with lock.ErrNotHeld: it never
		// removes the lock of B, as it holds another token.
		err = heldA.Release(ctx)
		fmt.Println("4. A releases its lost lock: errors.Is(err, lock.ErrNotHeld) =", errors.Is(err, lock.ErrNotHeld))
		fmt.Printf("   the file holds %q, fence %d\n", file.content, file.lastFence)
		return nil
	})
}
