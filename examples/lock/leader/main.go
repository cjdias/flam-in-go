// Command leader shows the leader election of the lock/leader package:
// among the processes campaigning for the lock of a key, a single one,
// the leader, runs its function at a time. Two processes stand for two
// instances of an application; the watchdog runs them, and when the leader
// stops, the other one takes over.
//
// Run it from the root of the repository:
//
//	go run ./examples/lock/leader
//
// It needs no external service: both processes share a memory locker. In
// production each instance has its own redis locker over a shared Redis
// server, which only changes the configuration of the locker.
package main

import (
	"context"
	"errors"
	"fmt"
	"log"
	"sync"
	"time"

	"go.uber.org/dig"

	"github.com/cjdias/flam-in-go/pkg/flam"
	"github.com/cjdias/flam-in-go/pkg/flam/app"
	"github.com/cjdias/flam-in-go/pkg/flam/container"
	"github.com/cjdias/flam-in-go/pkg/flam/factory"
	"github.com/cjdias/flam-in-go/pkg/flam/lock"
	"github.com/cjdias/flam-in-go/pkg/flam/lock/leader"
	"github.com/cjdias/flam-in-go/pkg/flam/lock/lockers"
	"github.com/cjdias/flam-in-go/pkg/flam/lock/lockers/memory"
	"github.com/cjdias/flam-in-go/pkg/flam/watchdog"
)

// leadership is the event a process sends when it becomes the leader.
type leadership struct {
	id    string
	fence int64
}

// election holds the processes of the example by id, and the channel of
// their leadership events, so that main can watch the election and stop
// the leader. Real programs rarely need this: the watchdog runs the
// processes until the program is told to stop.
type election struct {
	mu        sync.Mutex
	processes map[string]flam.ILeaderProcess
	leaders   chan leadership
}

// lead returns the function a process runs while it leads. It is the
// work only one instance may do at a time, such as scheduling the jobs
// or consuming a queue in order.
func (e *election) lead(id string) func(ctx context.Context) error {
	return func(ctx context.Context) error {
		// The context of the function carries the fencing token of the
		// lock of the leadership: the writes of the leader should carry
		// it, as the fencing example shows, since a leader stalled past
		// the ttl may still act while another one leads.
		fence, _ := leader.FenceOf(ctx)
		e.leaders <- leadership{id: id, fence: fence}

		// The function works until its context is done: when the lock is
		// lost, the process is closed or the application stops. It must
		// then stop acting as the leader and return. Returning nil before
		// that would give the leadership up; returning another error would
		// end the process with it.
		<-ctx.Done()
		fmt.Printf("   %s: my context is done, I stop leading\n", id)
		return ctx.Err()
	}
}

// provide returns the provider of the process of the id, campaigning for
// the "scheduler" key of the "main" locker.
func (e *election) provide(id string) func(f flam.ILockerFactory) (flam.IWatchdogProcess, error) {
	return func(f flam.ILockerFactory) (flam.IWatchdogProcess, error) {
		locker, err := f.Get("main")
		if err != nil {
			return nil, err
		}
		// NewProcess takes the id of the process, its locker, the key of
		// the election, the ttl of the lock of the leadership, the
		// function, and options. The ttl bounds how long the others wait
		// for the lock of a leader that crashed: the locker refreshes it
		// while the leader lives.
		p, err := leader.NewProcess(id, locker, "scheduler", time.Second, e.lead(id),
			// the delays before campaigning again after an error of the
			// locker, such as when Redis cannot be reached: 50ms, doubling
			// up to 1s (100ms and 10s unless set)
			leader.WithBackoff(50*time.Millisecond, time.Second),
		)
		if err != nil {
			return nil, err
		}
		e.mu.Lock()
		e.processes[id] = p
		e.mu.Unlock()
		return p, nil
	}
}

// process returns the process of the id.
func (e *election) process(id string) flam.ILeaderProcess {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.processes[id]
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
	//	      main: {driver: flam.lock.lockers.driver.memory, retry_interval: 20ms}
	//	  watchdog:
	//	    signals: false
	bag := container.Bag{}
	for path, value := range map[string]any{
		lock.LockerConfigPath + ".main": container.Bag{
			factory.ConfigFieldDriver: memory.Driver,
			// how often a process waiting for the leadership tries again
			lock.ConfigFieldRetryInterval: "20ms",
			// the leadership lasts as long as its lock: keep the
			// automatic refresh, the default, so that the leader keeps it
			lock.ConfigFieldAutoRefresh: true,
		},
		// The kennel of the watchdog stops on an interrupt or a SIGTERM
		// unless told otherwise; the example stops its processes itself.
		watchdog.SignalsConfigPath: false,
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
	for _, b := range []flam.IBundle{lock.NewBundle(), lockers.NewBundle(), watchdog.NewBundle()} {
		if err := a.RegisterBundle(b); err != nil {
			return err
		}
	}

	// The processes are provided in the watchdog.ProcessGroup container
	// group: when the application runs, the kennel of the watchdog runs
	// each of them in a goroutine of its own, until they all end.
	e := &election{processes: map[string]flam.ILeaderProcess{}, leaders: make(chan leadership, 4)}
	for _, id := range []string{"instance-a", "instance-b"} {
		if err := a.Provide(e.provide(id), dig.Group(watchdog.ProcessGroup)); err != nil {
			return err
		}
	}

	// main watches the election while the application runs: it stops the
	// leader, so that the other process takes over, then stops that one.
	// Closing its processes is how a run of the kennel ends, without a
	// signal.
	watched := make(chan error, 1)
	go func() { watched <- watch(e) }()

	fmt.Println("1. the application runs both processes, campaigning for the scheduler key")
	if err := a.Run(); err != nil {
		return err
	}
	if err := <-watched; err != nil {
		return err
	}
	fmt.Println("4. both processes ended: the run of the application returned")
	return nil
}

// watch waits for each leader in turn and closes it.
func watch(e *election) error {
	next := func() (leadership, error) {
		select {
		case l := <-e.leaders:
			return l, nil
		case <-time.After(5 * time.Second):
			return leadership{}, errors.New("no process became the leader")
		}
	}

	first, err := next()
	if err != nil {
		return err
	}
	other := "instance-b"
	if first.id == other {
		other = "instance-a"
	}
	fmt.Printf("   %s leads, fence %d; IsLeader: %s=%v, %s=%v\n", first.id, first.fence,
		first.id, e.process(first.id).IsLeader(), other, e.process(other).IsLeader())

	// Closing the leader cancels the context of its function, releases
	// the lock and ends its Run: the other process, waiting for the lock,
	// gets it at its next retry.
	fmt.Println("2. closing", first.id, "as when its instance shuts down")
	if err := e.process(first.id).Close(); err != nil {
		return err
	}
	second, err := next()
	if err != nil {
		return err
	}
	fmt.Printf("   %s took over, fence %d: a new leadership, a higher fence\n", second.id, second.fence)

	fmt.Println("3. closing", second.id)
	return e.process(second.id).Close()
}
