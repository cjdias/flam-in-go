// Command restart shows the watchdog of the watchdog feature of flam:
// each process of the kennel runs under a watchdog running it again when
// it panics, after a delay doubled at each following panic, while a
// process returning, with or without an error, ends. The example also
// writes its own logger adaptor driver, printing the lifecycle of the
// processes, plugged into the watchdog the way the flam drivers are: a
// creator provided in the logger creator group, selected by the driver
// field of the adaptor configuration.
//
// Run it from the root of the repository:
//
//	go run ./examples/watchdog/restart
//
// It needs no external service.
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
	"github.com/cjdias/flam-in-go/pkg/flam/watchdog"
)

// start is the time the program started, so that the output shows when
// each restart happens.
var start = time.Now()

// elapsed returns the time since the start of the program, rounded.
func elapsed() string {
	return fmt.Sprintf("%4dms", time.Since(start).Milliseconds())
}

// stdoutDriver is the driver name of the logger adaptor of the example,
// held by the factory.ConfigFieldDriver field of its configuration.
const stdoutDriver = "example.watchdog.loggers.driver.stdout"

// stdoutAdaptor is a watchdog logger adaptor printing the lifecycle of
// the processes: a flam.IWatchdogLoggerAdaptor, told of the start of a
// process, of each failure (a panic or the error it returned), and of its
// end. The flam standard adaptor writes them to the flam logger instead.
type stdoutAdaptor struct {
	id     string
	prefix string
}

// compile time check that stdoutAdaptor implements IWatchdogLoggerAdaptor
var _ flam.IWatchdogLoggerAdaptor = stdoutAdaptor{}

func (a stdoutAdaptor) Id() string { return a.id }

// Start is called once, when the process first runs, not on restarts.
func (a stdoutAdaptor) Start(id string) {
	fmt.Printf("%s %s %s started\n", elapsed(), a.prefix, id)
}

// Error is called on each failure. A panic is an error wrapping
// watchdog.ErrPanic, holding the value of the panic and the stack of the
// process at watchdog.ErrorFieldPanic and watchdog.ErrorFieldStack in its
// context.
func (a stdoutAdaptor) Error(id string, err error) {
	var flamErr *flam.Error
	if errors.Is(err, watchdog.ErrPanic) && errors.As(err, &flamErr) {
		fmt.Printf("%s %s %s panicked with %q, restarting\n", elapsed(), a.prefix, id, flamErr.Context()[watchdog.ErrorFieldPanic])
		return
	}
	fmt.Printf("%s %s %s failed: %v\n", elapsed(), a.prefix, id, err)
}

// Done is called once, when the process ended for good.
func (a stdoutAdaptor) Done(id string) {
	fmt.Printf("%s %s %s done\n", elapsed(), a.prefix, id)
}

// stdoutCreator creates the stdout adaptors for the logger adaptor
// factory, which asks each creator of the watchdog.LoggerCreatorGroup
// group, in turn, whether it accepts a configuration.
type stdoutCreator struct{}

// compile time check that stdoutCreator implements the creator interface
var _ flam.IWatchdogLoggerAdaptorCreator = stdoutCreator{}

// Accept accepts the configurations naming the stdout driver.
func (stdoutCreator) Accept(bag flam.IBag) bool {
	return bag.String(factory.ConfigFieldDriver) == stdoutDriver
}

// Create creates the adaptor from a copy of its configuration, in which
// factory.ConfigFieldId holds its id.
func (stdoutCreator) Create(bag flam.IBag) (flam.IWatchdogLoggerAdaptor, error) {
	return stdoutAdaptor{id: bag.String(factory.ConfigFieldId), prefix: bag.String("prefix", ">")}, nil
}

// flaky is a process panicking on its first runs, then working. The
// watchdog runs the same value again: the process keeps its state across
// restarts.
type flaky struct {
	id     string
	panics int32
	runs   atomic.Int32
}

func (f *flaky) Id() string      { return f.id }
func (f *flaky) IsRunning() bool { return false }
func (f *flaky) Close() error    { return nil }

func (f *flaky) Run(context.Context) error {
	if run := f.runs.Add(1); run <= f.panics {
		panic(fmt.Sprintf("run %d failed", run))
	}
	return nil
}

// failing is a process returning an error: it is not restarted, as an
// error is a decision of the process, while a panic is a bug the
// watchdog survives.
type failing struct{}

func (failing) Id() string                { return "failing" }
func (failing) IsRunning() bool           { return false }
func (failing) Close() error              { return nil }
func (failing) Run(context.Context) error { return errConfig }

// errConfig is the error the failing process returns.
var errConfig = errors.New("configuration missing")

// doomed is a process panicking on every run: the watchdog would restart
// it forever, so the example closes the kennel once it panicked enough.
type doomed struct {
	runs atomic.Int32
}

func (d *doomed) Id() string      { return "doomed" }
func (d *doomed) IsRunning() bool { return false }
func (d *doomed) Close() error    { return nil }

func (d *doomed) Run(context.Context) error {
	d.runs.Add(1)
	panic("always broken")
}

// config is the configuration of the example, given to app.New. It is
// the equivalent of this YAML:
//
//	flam:
//	  watchdog:
//	    restart_delay: 20ms
//	    restart_max_delay: 80ms
//	    loggers:
//	      stdout: {driver: example.watchdog.loggers.driver.stdout, prefix: "[watchdog]"}
//	    defaults:
//	      processes:
//	        logger: stdout
func config() container.Bag {
	return container.Bag{
		// The delay before the first restart (100ms unless set), doubled
		// at each following panic up to the maximum delay (30s unless
		// set), and back to the first delay after a run lasting the
		// maximum delay at least.
		watchdog.RestartDelayConfigPath:    "20ms",
		watchdog.RestartMaxDelayConfigPath: "80ms",
		// The logger adaptors, by id, as for every flam factory.
		watchdog.LoggerConfigPath: container.Bag{
			"stdout": container.Bag{
				factory.ConfigFieldDriver: stdoutDriver,
				"prefix":                  "[watchdog]",
			},
		},
		// The adaptor of the processes without a logger field. The
		// standard driver bundle, not registered here, would set it to
		// its own adaptor.
		watchdog.DefaultLoggerConfigPath: "stdout",
	}
}

func main() {
	a := app.New(config())
	defer func() {
		if err := a.Close(); err != nil {
			log.Println("close:", err)
		}
	}()

	if err := a.RegisterBundle(watchdog.NewBundle()); err != nil {
		log.Fatal(err)
	}

	// The creator of the adaptor driver goes in the logger creator group,
	// and the processes in the process group.
	if err := a.Provide(func() flam.IWatchdogLoggerAdaptorCreator { return stdoutCreator{} },
		dig.Group(watchdog.LoggerCreatorGroup)); err != nil {
		log.Fatal(err)
	}
	d := &doomed{}
	for _, p := range []flam.IWatchdogProcess{&flaky{id: "flaky", panics: 3}, failing{}, d} {
		if err := a.Provide(func() flam.IWatchdogProcess { return p }, dig.Group(watchdog.ProcessGroup)); err != nil {
			log.Fatal(err)
		}
	}

	// The application is not safe for concurrent use, so the kennel is
	// taken before the run, for the goroutine closing it.
	var kennel flam.IKennel
	if err := a.Invoke(func(k flam.IKennel) { kennel = k }); err != nil {
		log.Fatal(err)
	}

	// The doomed process is restarted after 20ms, 40ms, 80ms, 80ms...
	// Once it ran 6 times, closing the kennel ends the run: the kennel
	// cancels the context of the processes, closes them, and the
	// watchdogs stop restarting them. Closing the kennel, or one of the
	// processes, is the way to end a run from another goroutine, as the
	// application cannot be closed while it runs.
	go func() {
		deadline := time.Now().Add(5 * time.Second)
		for d.runs.Load() < 6 && time.Now().Before(deadline) {
			time.Sleep(5 * time.Millisecond)
		}
		fmt.Println(elapsed(), "closing the kennel")
		if err := kennel.Close(); err != nil {
			log.Println("close kennel:", err)
		}
	}()

	// The run returns the errors of the processes joined: the error the
	// failing process returned, and, for the doomed process, panicking
	// when the kennel got closed, the error of its last panic.
	err := a.Run()
	fmt.Println(elapsed(), "the run ended")
	fmt.Println("   with the error of the failing process:", errors.Is(err, errConfig))
	fmt.Println("   with the panic of the doomed process: ", errors.Is(err, watchdog.ErrPanic))
}
