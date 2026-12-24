// Command endpoints serves the liveness and readiness probes of a flam
// application over HTTP, as Kubernetes or a load balancer calls them: a
// REST server of the "health" group serves GET /health/live and GET
// /health/ready, answering 200 with the report of the probe while it is
// up, and 503 with an RFC 9457 problem holding the report once it is
// down.
//
// Run it from the root of the repository:
//
//	go run ./examples/health/endpoints
//
// It needs no external service: the server listens on a free local port,
// the example calls its endpoints itself, then closes the kennel, which
// stops the server and ends the run of the application.
package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"sync/atomic"
	"time"

	"go.uber.org/dig"

	"github.com/cjdias/flam-in-go/pkg/flam"
	"github.com/cjdias/flam-in-go/pkg/flam/app"
	"github.com/cjdias/flam-in-go/pkg/flam/container"
	"github.com/cjdias/flam-in-go/pkg/flam/factory"
	"github.com/cjdias/flam-in-go/pkg/flam/health"
	"github.com/cjdias/flam-in-go/pkg/flam/health/checks"
	checkkennel "github.com/cjdias/flam-in-go/pkg/flam/health/checks/kennel"
	"github.com/cjdias/flam-in-go/pkg/flam/health/endpoints"
	"github.com/cjdias/flam-in-go/pkg/flam/rest"
	"github.com/cjdias/flam-in-go/pkg/flam/rest/servers"
	"github.com/cjdias/flam-in-go/pkg/flam/rest/servers/standard"
	"github.com/cjdias/flam-in-go/pkg/flam/watchdog"
)

// errMaintenance is the error of the "maintenance" check while the
// example has it fail.
var errMaintenance = errors.New("maintenance mode is on")

// httpClient is the client calling the servers of the example. It keeps
// no idle connection: a connection the transport opened but left unused
// would delay the shutdown of the server by up to 5 seconds, as
// http.Server.Shutdown waits that long for a new connection to send its
// request.
var httpClient = &http.Client{Transport: &http.Transport{DisableKeepAlives: true}}

func main() {
	if err := run(); err != nil {
		log.Fatal(err)
	}
}

// run holds the body of the example, so that its deferred calls run
// before the program exits.
func run() error {
	address, err := freeAddress()
	if err != nil {
		return err
	}
	base := "http://" + address

	a := app.New(configuration(address))
	defer func() {
		if err := a.Close(); err != nil {
			log.Println("close:", err)
		}
	}()
	for _, b := range []flam.IBundle{
		// The REST feature and its server drivers: the servers it
		// configures are added to the kennel of the watchdog, which runs
		// them when the application runs.
		rest.NewBundle(), servers.NewBundle(), watchdog.NewBundle(),
		// The health registry, the check drivers, and the endpoints
		// serving the probes on the servers of the "health" group.
		health.NewBundle(), checks.NewBundle(), endpoints.NewBundle(),
	} {
		if err := a.RegisterBundle(b); err != nil {
			return err
		}
	}

	// maintenance switches the "maintenance" readiness check: the
	// program sets it to take the application out of the load balancer,
	// such as before a long migration, while it keeps running.
	var maintenance atomic.Bool
	if err := a.Provide(func() (flam.IHealthCheck, error) {
		return health.NewCheck("maintenance", flam.HealthReadiness, func(context.Context) error {
			if maintenance.Load() {
				return errMaintenance
			}
			return nil
		})
	}, dig.Group(health.CheckGroup)); err != nil {
		return err
	}

	// Boot, so that the kennel can be taken from the container before the
	// application runs: closing it is how the example ends the run, as an
	// interrupt or a SIGTERM would.
	if err := a.Boot(); err != nil {
		return err
	}
	var kennel flam.IKennel
	if err := a.Invoke(func(k flam.IKennel) { kennel = k }); err != nil {
		return err
	}

	// The calls run on a goroutine of their own, as Run blocks until the
	// kennel ends: done receives their error, if any.
	done := make(chan error, 1)
	go func() {
		// closing the kennel stops the server, so that Run returns
		defer func() { _ = kennel.Close() }()
		done <- probe(base, &maintenance)
	}()

	fmt.Println("1. running: the kennel starts the \"health\" server on", address)
	if err := a.Run(); err != nil {
		return err
	}
	fmt.Println("5. the kennel closed, so the run returned")
	return <-done
}

// probe calls the endpoints of the probes as an orchestrator would.
func probe(base string, maintenance *atomic.Bool) error {
	// The server starts listening on a goroutine of the kennel: poll the
	// liveness endpoint, bounded, until it answers.
	if err := waitFor(base + "/health/live"); err != nil {
		return err
	}

	// The responses are envelopes: the report is the "data" of a 200
	// response. The "servers" kennel check is up, as the kennel now runs
	// the "health" server.
	fmt.Println("2. both probes are up")
	for _, path := range []string{"/health/live", "/health/ready"} {
		if err := call(http.MethodGet, base+path); err != nil {
			return err
		}
	}

	// Once a readiness check fails, the readiness endpoint answers 503,
	// with an application/problem+json body whose "report" extension is
	// the report of the probe. The error of the failed check is left out,
	// as it may tell internal details: set expose_errors to show it.
	// The liveness probe stays up, so the program is not restarted.
	fmt.Println("3. maintenance on: readiness is down, liveness stays up")
	maintenance.Store(true)
	for _, path := range []string{"/health/ready", "/health/live"} {
		if err := call(http.MethodGet, base+path); err != nil {
			return err
		}
	}

	// The endpoints answer HEAD too, with the status alone, as some
	// probes send.
	fmt.Println("4. maintenance off, probed with HEAD")
	maintenance.Store(false)
	return call(http.MethodHead, base+"/health/ready")
}

// configuration returns the configuration of the example. In YAML:
//
//	flam:
//	  rest:
//	    servers:
//	      health: {driver: flam.rest.servers.driver.standard, address: 127.0.0.1:<port>}
//	  health:
//	    checks:
//	      servers: {driver: flam.health.checks.driver.kennel}
//	    endpoints:
//	      group: health
//	      liveness: /health/live
//	      readiness: /health/ready
//	      expose_errors: false
func configuration(address string) flam.IBag {
	values := container.Bag{}
	for path, value := range map[string]any{
		// The server of id "health" serves the endpoints of the "health"
		// group, its group defaulting to its id. Serving the probes on a
		// port of their own keeps them away from the clients of the API.
		rest.ServerConfigPath + ".health": container.Bag{
			factory.ConfigFieldDriver:   standard.Driver,
			standard.ConfigFieldAddress: address,
		},
		// The kennel check fails when the server stops running, or the
		// kennel drains on a shutdown signal.
		health.CheckConfigPath + ".servers": container.Bag{
			factory.ConfigFieldDriver: checkkennel.Driver,
		},
		// The endpoints, here with their defaults written out: the group
		// of the servers serving them (set it to "api" to serve them
		// along with the API), their paths, and whether the errors of
		// the failed checks are written in the reports.
		endpoints.GroupConfigPath:        "health",
		endpoints.LivenessConfigPath:     "/health/live",
		endpoints.ReadinessConfigPath:    "/health/ready",
		endpoints.ExposeErrorsConfigPath: false,
	} {
		if err := values.Set(path, value); err != nil {
			log.Fatal(err)
		}
	}
	return values
}

// call sends the request and prints its status and body.
func call(method, url string) error {
	req, err := http.NewRequest(method, url, nil)
	if err != nil {
		return err
	}
	resp, err := httpClient.Do(req)
	if err != nil {
		return err
	}
	defer func() { _ = resp.Body.Close() }()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return err
	}
	fmt.Printf("   %s %s -> %s (%s)\n", method, req.URL.Path, resp.Status, resp.Header.Get("Content-Type"))
	if len(body) > 0 {
		fmt.Println("     ", string(body))
	}
	return nil
}

// waitFor polls the URL until it answers, for 5 seconds at most.
func waitFor(url string) error {
	deadline := time.Now().Add(5 * time.Second)
	for {
		resp, err := httpClient.Get(url)
		if err == nil {
			_ = resp.Body.Close()
			return nil
		}
		if time.Now().After(deadline) {
			return fmt.Errorf("server not answering: %w", err)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

// freeAddress returns a local address on a port free at the time of the
// call, picked by the system.
func freeAddress() (string, error) {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return "", err
	}
	defer func() { _ = l.Close() }()
	return l.Addr().String(), nil
}
