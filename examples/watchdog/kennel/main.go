// Command kennel shows the kennel of the watchdog feature of flam: the
// holder of the long running processes of an application, such as its
// servers and workers. The example provides its own processes in the
// process group, configures them (active or not, and their logger
// adaptor), adds one more to the kennel at run time, activates and
// deactivates them, and runs the application: the kennel runs the active
// processes, each in its goroutine, until they all end, the run of the
// application returning the errors they returned, joined.
//
// Run it from the root of the repository:
//
//	go run ./examples/watchdog/kennel
//
// It needs no external service. The standard logger adaptor reports the
// lifecycle of the processes to the flam logger, written to the console
// by the stream the example configures.
package main

import (
	"context"
	"errors"
	"fmt"
	"log"
	"sync/atomic"
	"time"

	"go.uber.org/dig"

	"github.com/cjdias/flam-in-go/pkg/flam"
	"github.com/cjdias/flam-in-go/pkg/flam/app"
	"github.com/cjdias/flam-in-go/pkg/flam/container"
	"github.com/cjdias/flam-in-go/pkg/flam/factory"
	flamlog "github.com/cjdias/flam-in-go/pkg/flam/log"
	"github.com/cjdias/flam-in-go/pkg/flam/log/streams/console"
	"github.com/cjdias/flam-in-go/pkg/flam/watchdog"
	"github.com/cjdias/flam-in-go/pkg/flam/watchdog/loggers"
	"github.com/cjdias/flam-in-go/pkg/flam/watchdog/loggers/standard"
)

// errSync is the error the sync process fails with.
var errSync = errors.New("remote unreachable")

// job is a process of the example: it works for a while, then ends,
// returning the error it is given. A process is a flam.IWatchdogProcess:
//   - Id, its id in the kennel;
//   - Run, running it until it ends, or until its context is done or it is
//     closed;
//   - Close, stopping a Run under way, from another goroutine;
//   - IsRunning, telling whether Run is under way, such as for the health
//     checks of the application.
type job struct {
	id      string
	work    time.Duration
	err     error
	running atomic.Bool
	stop    chan struct{}
	stopped atomic.Bool
}

// compile time check that job implements IWatchdogProcess
var _ flam.IWatchdogProcess = (*job)(nil)

// newJob returns the job of the id, working for the duration.
func newJob(id string, work time.Duration, err error) *job {
	return &job{id: id, work: work, err: err, stop: make(chan struct{})}
}

func (j *job) Id() string { return j.id }

func (j *job) IsRunning() bool { return j.running.Load() }

// Run works until done, unless the kennel cancels its context or closes
// it first, as it does when the program is told to stop.
func (j *job) Run(ctx context.Context) error {
	j.running.Store(true)
	defer j.running.Store(false)
	fmt.Printf("   [%s] working for %s\n", j.id, j.work)

	select {
	case <-time.After(j.work):
		fmt.Printf("   [%s] done\n", j.id)
		return j.err
	case <-ctx.Done():
		fmt.Printf("   [%s] context cancelled\n", j.id)
		return nil
	case <-j.stop:
		fmt.Printf("   [%s] closed\n", j.id)
		return nil
	}
}

// Close stops a Run under way. The kennel closes every process when it
// closes, whether it ran or not, so Close must be safe to call more than
// once and without a Run.
func (j *job) Close() error {
	if j.stopped.CompareAndSwap(false, true) {
		close(j.stop)
	}
	return nil
}

// config is the configuration of the example, given to app.New. It is
// the equivalent of this YAML:
//
//	flam:
//	  log:
//	    streams:
//	      console: {driver: flam.log.streams.driver.console, channels: [flam.watchdog]}
//	    flusher:
//	      period: 20ms
//	  watchdog:
//	    processes:
//	      report: {}
//	      sync: {logger: standard}
//	      cleanup: {active: false}
//	      audit: {active: false, logger: ""}
func config() container.Bag {
	return container.Bag{
		// A console stream for the flam logger, so that the entries of the
		// standard logger adaptor are printed. The logger keeps its
		// entries and writes them at each flush: flushing often keeps them
		// close to the output of the example.
		flamlog.StreamConfigPath: container.Bag{
			"console": container.Bag{
				factory.ConfigFieldDriver: console.Driver,
				// The channels the stream listens to: the standard
				// adaptor logs on the "flam.watchdog" channel (its
				// standard.ConfigFieldChannel field). Without channels,
				// a stream keeps the broadcast entries only.
				console.ConfigFieldChannels: []any{"flam.watchdog"},
			},
		},
		flamlog.FlusherPeriodConfigPath: "20ms",
		// The processes of the process group are configured by their id.
		watchdog.ProcessConfigPath: container.Bag{
			// No field: the process is active, and reports to the default
			// logger adaptor, at watchdog.DefaultLoggerConfigPath, which
			// the standard driver bundle sets to its adaptor.
			"report": container.Bag{},
			// watchdog.ConfigFieldLogger names the logger adaptor, by its
			// id in the logger adaptor factory.
			"sync": container.Bag{watchdog.ConfigFieldLogger: standard.Id},
			// watchdog.ConfigFieldActive set to false keeps the process
			// from running, until activated.
			"cleanup": container.Bag{watchdog.ConfigFieldActive: false},
			// An empty logger id leaves the process without adaptor.
			"audit": container.Bag{
				watchdog.ConfigFieldActive: false,
				watchdog.ConfigFieldLogger: "",
			},
		},
	}
}

func main() {
	a := app.New(config())
	defer func() {
		if err := a.Close(); err != nil {
			log.Println("close:", err)
		}
	}()

	// watchdog.NewBundle provides the kennel and the logger adaptor
	// factory; loggers.NewBundle registers the standard logger adaptor
	// driver, configuring the "standard" adaptor and making it the
	// default of the processes. The watchdog bundle is runnable: when the
	// application runs, it runs the kennel. Register it last, as the run
	// blocks while the processes run.
	if err := a.RegisterBundle(watchdog.NewBundle()); err != nil {
		log.Fatal(err)
	}
	if err := a.RegisterBundle(loggers.NewBundle()); err != nil {
		log.Fatal(err)
	}

	// The processes are provided in the watchdog.ProcessGroup container
	// group: the kennel adds them all when it is created, with their
	// configuration. This is how the flam features add their servers.
	for _, p := range []*job{
		newJob("report", 50*time.Millisecond, nil),
		newJob("sync", 30*time.Millisecond, errSync),
		newJob("cleanup", 10*time.Millisecond, nil),
		newJob("audit", 10*time.Millisecond, nil),
	} {
		if err := a.Provide(func() flam.IWatchdogProcess { return p }, dig.Group(watchdog.ProcessGroup)); err != nil {
			log.Fatal(err)
		}
	}

	// The kennel is taken from the container to change it before it runs:
	// as the run takes the active processes when it starts, adding,
	// activating and deactivating fail while it runs.
	if err := a.Invoke(prepare); err != nil {
		log.Fatal(err)
	}

	// Run runs the kennel until every active process ended: "report",
	// "sync", "cleanup" (activated) and "warmup" (added). The error of
	// "sync" is returned, joined with the others, if any.
	fmt.Println("3. running the application")
	err := a.Run()
	fmt.Println("4. the run ended, returning:", err)
	fmt.Println("   errors.Is(err, errSync) =", errors.Is(err, errSync))

	// The processes are closed when the kennel closes, with the
	// application.
}

// prepare shows the kennel before it runs.
func prepare(k flam.IKennel) error {
	fmt.Println("1. processes of the kennel:", k.Available())
	for _, id := range k.Available() {
		fmt.Printf("   %-8s active=%v\n", id, k.IsActive(id))
	}

	// Add adds a process at run time: its id, whether it is active, the
	// id of its logger adaptor, and the process, whose Id must be the id.
	if err := k.Add("warmup", true, standard.Id, newJob("warmup", 20*time.Millisecond, nil)); err != nil {
		return err
	}
	// Adding an id twice fails.
	if err := k.Add("warmup", true, "", newJob("warmup", 0, nil)); err != nil {
		fmt.Println("2. adding warmup again fails:", err)
	}
	// Activate makes an inactive process run with the next run of the
	// kennel, Deactivate does the opposite.
	if err := k.Activate("cleanup"); err != nil {
		return err
	}
	if err := k.Deactivate("audit"); err != nil {
		return err
	}
	fmt.Println("   after Add and Activate:")
	for _, id := range k.Available() {
		fmt.Printf("   %-8s active=%v\n", id, k.IsActive(id))
	}
	// Process returns a process by its id, such as for a health check.
	if p, ok := k.Process("report"); ok {
		fmt.Println("   report is running:", p.IsRunning())
	}
	return nil
}
