// Command draining shows the graceful shutdown flam does for Kubernetes:
// on an interrupt or a SIGTERM, the kennel first drains for the
// configured drain delay, its servers still serving, while the kennel
// health check makes the readiness probe fail, so that the load balancer
// stops sending requests before the servers stop.
//
// Run it from the root of the repository:
//
//	go run ./examples/health/draining
//
// It needs no external service: the server listens on a free local port,
// and the example sends the interrupt signal to itself. Sending a signal
// to the own process is not supported on Windows, where the example
// fails at that step.
package main

import (
	"encoding/json"
	"fmt"
	"log"
	"net"
	"net/http"
	"os"
	"time"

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
		rest.NewBundle(), servers.NewBundle(), watchdog.NewBundle(),
		health.NewBundle(), checks.NewBundle(), endpoints.NewBundle(),
	} {
		if err := a.RegisterBundle(b); err != nil {
			return err
		}
	}

	done := make(chan error, 1)
	go func() { done <- shutdown(base) }()

	// Run blocks while the kennel runs the server: the signal sent by
	// shutdown makes the kennel drain, then close, ending the run. No
	// other call is needed to stop it, as in production.
	start := time.Now()
	fmt.Println("1. running the \"health\" server on", address)
	if err := a.Run(); err != nil {
		return err
	}
	fmt.Printf("5. the run returned %s after the start\n", time.Since(start).Round(100*time.Millisecond))
	return <-done
}

// shutdown waits for the server, sends the interrupt signal, and probes
// the server during the drain.
func shutdown(base string) error {
	if err := waitFor(base + "/health/ready"); err != nil {
		return err
	}
	fmt.Println("2. before the signal:")
	probe(base)

	// An interrupt, as Ctrl+C in a terminal, or a SIGTERM, as Kubernetes
	// sends to stop a pod, makes the kennel drain.
	fmt.Println("3. sending the interrupt signal to the program")
	self, err := os.FindProcess(os.Getpid())
	if err != nil {
		return err
	}
	if err := self.Signal(os.Interrupt); err != nil {
		return err
	}

	// During the drain the server still answers: readiness is down, as
	// the "ready" kennel check fails while the kennel drains, while
	// liveness stays up, as the "alive" check sets draining to false.
	// Poll, bounded, until the drain shows.
	deadline := time.Now().Add(2 * time.Second)
	for !draining(base) && time.Now().Before(deadline) {
		time.Sleep(20 * time.Millisecond)
	}
	fmt.Println("4. while the kennel drains, the server still serves:")
	probe(base)
	return nil
}

// configuration returns the configuration of the example. In YAML:
//
//	flam:
//	  watchdog:
//	    drain_delay: 1s
//	  rest:
//	    servers:
//	      health: {driver: flam.rest.servers.driver.standard, address: 127.0.0.1:<port>}
//	  health:
//	    checks:
//	      ready: {driver: flam.health.checks.driver.kennel}
//	      alive: {driver: flam.health.checks.driver.kennel, kind: liveness, draining: false}
func configuration(address string) flam.IBag {
	values := container.Bag{}
	for path, value := range map[string]any{
		// The time the kennel drains before closing its processes. In
		// production it is set to a little more than the period of the
		// readiness probe, so that the load balancer notices the probe
		// failing before the servers stop: 1s keeps the example short.
		watchdog.DrainDelayConfigPath: "1s",
		rest.ServerConfigPath + ".health": container.Bag{
			factory.ConfigFieldDriver:   standard.Driver,
			standard.ConfigFieldAddress: address,
		},
		// The readiness check of the kennel: it fails when a process is
		// not running, and while the kennel drains.
		health.CheckConfigPath + ".ready": container.Bag{
			factory.ConfigFieldDriver: checkkennel.Driver,
		},
		// The liveness check of the kennel: a draining program is not
		// broken, and must not be restarted, so draining is false. It
		// still fails when a process stops running.
		health.CheckConfigPath + ".alive": container.Bag{
			factory.ConfigFieldDriver:       checkkennel.Driver,
			health.ConfigFieldKind:          health.KindLiveness,
			checkkennel.ConfigFieldDraining: false,
		},
	} {
		if err := values.Set(path, value); err != nil {
			log.Fatal(err)
		}
	}
	return values
}

// probe prints the status of both probes.
func probe(base string) {
	for _, path := range []string{"/health/live", "/health/ready"} {
		resp, err := httpClient.Get(base + path)
		if err != nil {
			fmt.Printf("   GET %s failed: %v\n", path, err)
			continue
		}
		_ = resp.Body.Close()
		fmt.Printf("   GET %s -> %s\n", path, resp.Status)
	}
}

// draining reports whether the readiness probe answers 503, telling the
// readiness check of the kennel noticed the drain.
func draining(base string) bool {
	resp, err := httpClient.Get(base + "/health/ready")
	if err != nil {
		return false
	}
	defer func() { _ = resp.Body.Close() }()
	var problem struct {
		Status int `json:"status"`
	}
	_ = json.NewDecoder(resp.Body).Decode(&problem)
	return problem.Status == http.StatusServiceUnavailable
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
