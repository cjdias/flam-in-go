// Command registry walks through the health registry of flam: the checks
// an application writes itself, how they are added to the registry, and
// how the liveness and readiness probes run them, with their timeout,
// their panics and the cache of their results.
//
// Run it from the root of the repository:
//
//	go run ./examples/health/registry
//
// It needs no external service. The registry is called directly, from the
// main function, so that the reports of the probes are printed as they
// are; the endpoints example serves the same reports over HTTP.
package main

import (
	"context"
	"errors"
	"fmt"
	"log"
	"strings"
	"sync/atomic"
	"time"

	"go.uber.org/dig"

	"github.com/cjdias/flam-in-go/pkg/flam"
	"github.com/cjdias/flam-in-go/pkg/flam/app"
	"github.com/cjdias/flam-in-go/pkg/flam/container"
	"github.com/cjdias/flam-in-go/pkg/flam/health"
)

// errDatabaseDown is the error of the readiness check that fails on
// purpose, so that the probe reports what a failing check looks like.
var errDatabaseDown = errors.New("orders database refused the connection")

func main() {
	// The health configuration lives under "flam.health". In YAML:
	//
	//	flam:
	//	  health:
	//	    timeout: 200ms
	//	    cache: 300ms
	//
	// timeout is the longest a probe waits for each check: a check still
	// running then is reported down with an error wrapping
	// health.ErrTimeout. cache is how long the result of a check is reused
	// by the following probes, so that a probe called often, such as by a
	// load balancer every second, does not hammer what it checks.
	values := container.Bag{}
	for path, value := range map[string]any{
		health.TimeoutConfigPath: "200ms",
		health.CacheConfigPath:   "300ms",
	} {
		if err := values.Set(path, value); err != nil {
			log.Fatal(err)
		}
	}

	// app.New registers the core bundles, among them the clock the
	// registry reads the time from. The health bundle is opt-in: it
	// provides the flam.IHealthRegistry and the factory of the configured
	// checks (see the checks example), and adds the checks to the registry
	// when the application boots.
	a := app.New(values)
	defer func() {
		if err := a.Close(); err != nil {
			log.Println("close:", err)
		}
	}()
	if err := a.RegisterBundle(health.NewBundle()); err != nil {
		log.Fatal(err)
	}

	// runs counts the runs of the "orders" check, to show the cache.
	var runs atomic.Int32

	// 1. Checks provided in the health.CheckGroup container group are
	// added to the registry when the application boots. This is how a
	// program contributes its own checks without holding the registry:
	// each provider returns one flam.IHealthCheck, made with
	// health.NewCheck from an id, a kind and a function.
	//
	// The kind tells which probe counts the check:
	//   - flam.HealthLiveness: is the program working at all? A failing
	//     liveness probe makes an orchestrator, such as Kubernetes,
	//     restart the program, so only put there what a restart fixes.
	//   - flam.HealthReadiness: can the program serve right now? A failing
	//     readiness probe only takes it out of the load balancer, such as
	//     while a database it needs does not answer.
	//   - flam.HealthBoth: counts for both probes.
	fmt.Println("1. providing checks in the health.CheckGroup group")
	for _, provider := range []any{
		// "heartbeat" counts for the liveness probe, and always succeeds.
		func() (flam.IHealthCheck, error) {
			return health.NewCheck("heartbeat", flam.HealthLiveness, func(context.Context) error {
				return nil
			})
		},
		// "orders" counts for the readiness probe, and fails, as if its
		// database were down. The function is given the context of the
		// run, ended at the timeout of the registry.
		func() (flam.IHealthCheck, error) {
			return health.NewCheck("orders", flam.HealthReadiness, func(context.Context) error {
				runs.Add(1)
				return errDatabaseDown
			})
		},
	} {
		if err := a.Provide(provider, dig.Group(health.CheckGroup)); err != nil {
			log.Fatal(err)
		}
	}

	// Boot adds the checks of the group to the registry, in id order,
	// then the checks of the configuration, of which this example has
	// none. A check that cannot be added, such as one of an id in use,
	// fails the boot, so a broken health setup never reaches production.
	if err := a.Boot(); err != nil {
		log.Fatal(err)
	}

	err := a.Invoke(func(registry flam.IHealthRegistry) error {
		fmt.Println("   checks after boot:", registry.Available())

		// 2. Checks can also be added at any time with Add, such as by a
		// bundle while it boots. These two show how the registry protects
		// the probes from misbehaving checks: each runs on a goroutine of
		// its own, so a check that blocks or panics cannot block or crash
		// the probe.
		fmt.Println("2. adding checks directly with Add")
		slow, err := health.NewCheck("slow", flam.HealthBoth, func(ctx context.Context) error {
			// A check should end once its context is done: the registry
			// stops waiting for it at its timeout anyway, but a check
			// ignoring its context keeps running in the background.
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-time.After(5 * time.Second):
				return nil
			}
		})
		if err != nil {
			return err
		}
		broken, err := health.NewCheck("broken", flam.HealthLiveness, func(context.Context) error {
			panic("nil map write")
		})
		if err != nil {
			return err
		}
		for _, check := range []flam.IHealthCheck{slow, broken} {
			if err := registry.Add(check); err != nil {
				return err
			}
		}
		fmt.Println("   checks now:", registry.Available())

		// Adding a check of an id already in use fails, as does a kind
		// that is none of the three.
		if err := registry.Add(slow); err != nil {
			fmt.Println("   adding \"slow\" again fails:", err)
		}

		// 3. The probes run their checks concurrently and report each.
		// The probe is down when one of its checks is down.
		fmt.Println("3. running the probes")
		ctx := context.Background()
		printReport("liveness", registry.Liveness(ctx))
		printReport("readiness", registry.Readiness(ctx))

		// 4. The cache: the "orders" check ran once for the readiness
		// probe above. Running the probe again within the cache time
		// reuses its result rather than running it again.
		fmt.Println("4. the cache reuses the results for 300ms")
		fmt.Println("   runs of \"orders\" so far:", runs.Load())
		registry.Readiness(ctx)
		fmt.Println("   runs after a second probe at once:", runs.Load())

		// Once the cache time is over, the check runs again. Polling,
		// bounded, rather than sleeping a fixed time.
		deadline := time.Now().Add(2 * time.Second)
		for runs.Load() < 2 && time.Now().Before(deadline) {
			time.Sleep(50 * time.Millisecond)
			registry.Readiness(ctx)
		}
		fmt.Println("   runs once the cache expired:", runs.Load())

		// 5. The errors of the reports are plain text, ready for a log or
		// a response; the sentinels are matched in the errors the checks
		// return instead, wrapped by the registry.
		fmt.Println("5. telling a timeout from a panic")
		for _, c := range registry.Liveness(ctx).Checks {
			switch {
			case strings.Contains(c.Error, health.ErrTimeout.Error()):
				fmt.Printf("   %q timed out\n", c.Id)
			case strings.Contains(c.Error, health.ErrPanic.Error()):
				fmt.Printf("   %q panicked\n", c.Id)
			}
		}
		return nil
	})
	if err != nil {
		log.Fatal(err)
	}
}

// printReport prints the report of a probe: its status, then the status,
// duration and error of each of its checks, in id order.
func printReport(probe string, report flam.HealthReport) {
	fmt.Printf("   %s: %s (healthy=%v)\n", probe, report.Status, report.Healthy())
	for _, c := range report.Checks {
		line := fmt.Sprintf("     - %-9s %-4s %8s", c.Id, c.Status, c.Duration.Round(time.Millisecond))
		if c.Error != "" {
			line += "  error: " + c.Error
		}
		fmt.Println(line)
	}
}
