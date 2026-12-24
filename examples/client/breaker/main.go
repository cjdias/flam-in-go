// Command breaker shows the circuit breaker of the flam clients
// protecting a failing service: the circuit opens after consecutive
// failures, failing the requests fast without sending them, becomes half
// open once its open timeout elapses, letting a few trial requests
// through, and closes again once they all succeed, or opens again as soon
// as one fails.
//
// Run it from the root of the repository:
//
//	go run ./examples/client/breaker
//
// It needs no external service: the service called is an httptest server
// started by the example, switched between healthy and failing.
package main

import (
	"context"
	"errors"
	"fmt"
	"log"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"time"

	"github.com/cjdias/flam-in-go/pkg/flam"
	"github.com/cjdias/flam-in-go/pkg/flam/app"
	"github.com/cjdias/flam-in-go/pkg/flam/client"
	"github.com/cjdias/flam-in-go/pkg/flam/client/breakers"
	breakerstandard "github.com/cjdias/flam-in-go/pkg/flam/client/breakers/standard"
	"github.com/cjdias/flam-in-go/pkg/flam/client/clients"
	clientstandard "github.com/cjdias/flam-in-go/pkg/flam/client/clients/standard"
	"github.com/cjdias/flam-in-go/pkg/flam/container"
	"github.com/cjdias/flam-in-go/pkg/flam/factory"
)

func main() {
	if err := run(); err != nil {
		log.Fatal(err)
	}
}

// run holds the body of the example, so that its deferred calls, such as
// stopping the server, run before the program exits.
func run() error {
	// failing switches the service between healthy (200) and failing
	// (500); hits counts the requests that reached it.
	var failing atomic.Bool
	var hits atomic.Int32
	service := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		hits.Add(1)
		if failing.Load() {
			w.WriteHeader(http.StatusInternalServerError)
			return
		}
		w.WriteHeader(http.StatusOK)
	}))
	defer service.Close()

	a := app.New(configuration(service.URL))
	defer func() {
		if err := a.Close(); err != nil {
			log.Println("close:", err)
		}
	}()
	// The breakers bundle registers the circuit breaker drivers, the
	// standard one among them, which measures the open timeout with the
	// clock of the container.
	for _, b := range []flam.IBundle{client.NewBundle(), clients.NewBundle(), breakers.NewBundle()} {
		if err := a.RegisterBundle(b); err != nil {
			return err
		}
	}
	if err := a.Boot(); err != nil {
		return err
	}

	return a.Invoke(func(clientFactory flam.IClientFactory, breakerFactory flam.IClientCircuitBreakerFactory) error {
		c, err := clientFactory.Get("payments")
		if err != nil {
			return err
		}
		// The breaker is a resource of its own factory, so that several
		// clients of the same service share it, and its state can be
		// read, such as for a health check or a dashboard.
		breaker, err := breakerFactory.Get("payments")
		if err != nil {
			return err
		}

		// send sends a request and prints what the caller sees, the
		// state of the circuit after it, and whether it reached the
		// service.
		send := func() {
			before := hits.Load()
			resp, err := c.Request(context.Background(), http.MethodGet, "/charge", nil)
			outcome := ""
			switch {
			case errors.Is(err, clientstandard.ErrOpen):
				outcome = "failed fast: circuit open"
			case err != nil:
				outcome = "error: " + err.Error()
			default:
				_ = resp.Body.Close()
				outcome = resp.Status
			}
			fmt.Printf("   %-26s reached the service=%-5v circuit=%s\n",
				outcome, hits.Load() > before, breaker.State())
		}

		fmt.Println("1. the service is healthy: the circuit stays closed")
		send()

		// Each 5xx answer, or a request failing to reach the service,
		// counts as a failure; a success while closed resets the count.
		fmt.Println("2. the service fails: the third failure in a row opens the circuit")
		failing.Store(true)
		for range 3 {
			send()
		}

		// While open, the requests fail at once with ErrOpen, without
		// being sent, so that the failing service is left to recover
		// and the callers do not wait for timeouts.
		fmt.Println("3. while open, the requests are refused without being sent")
		send()

		// The circuit becomes half open once the open timeout elapsed,
		// when it is next consulted. Poll, bounded.
		fmt.Println("4. after the open timeout of 300ms, the circuit is half open")
		if err := waitState(breaker, flam.ClientCircuitHalfOpen); err != nil {
			return err
		}
		fmt.Println("   circuit:", breaker.State())

		// A failed trial opens the circuit again at once.
		fmt.Println("5. a failing trial request opens it again")
		send()

		// Once recovered, the trials succeed: after half_open_requests
		// successes, the circuit closes.
		fmt.Println("6. the service recovers: two successful trials close the circuit")
		failing.Store(false)
		if err := waitState(breaker, flam.ClientCircuitHalfOpen); err != nil {
			return err
		}
		send()
		send()
		return nil
	})
}

// configuration returns the configuration of the example. In YAML:
//
//	flam:
//	  client:
//	    breakers:
//	      payments: {driver: flam.client.breakers.driver.standard, failure_threshold: 3, open_timeout: 300ms, half_open_requests: 2}
//	    clients:
//	      payments: {driver: flam.client.clients.driver.standard, base_url: <server>, breaker: payments}
func configuration(baseURL string) flam.IBag {
	values := container.Bag{}
	for path, value := range map[string]any{
		client.BreakerConfigPath + ".payments": container.Bag{
			factory.ConfigFieldDriver: breakerstandard.Driver,
			// the consecutive failures opening the circuit, 5 unless set
			breakerstandard.ConfigFieldFailureThreshold: 3,
			// the time it stays open, 30s unless set
			breakerstandard.ConfigFieldOpenTimeout: "300ms",
			// the trials of a half open circuit, all of which must
			// succeed to close it, 10 unless set
			breakerstandard.ConfigFieldHalfOpenRequests: 2,
		},
		// The client names its breaker by id. Setting
		// client.DefaultBreakerConfigPath gives every client a breaker.
		client.ClientConfigPath + ".payments": container.Bag{
			factory.ConfigFieldDriver:         clientstandard.Driver,
			clientstandard.ConfigFieldBaseURL: baseURL,
			clientstandard.ConfigFieldBreaker: "payments",
		},
	} {
		if err := values.Set(path, value); err != nil {
			log.Fatal(err)
		}
	}
	return values
}

// waitState polls the state of the breaker until it is the one given,
// for 2 seconds at most.
func waitState(breaker flam.IClientCircuitBreaker, state flam.ClientCircuitState) error {
	deadline := time.Now().Add(2 * time.Second)
	for breaker.State() != state {
		if time.Now().After(deadline) {
			return fmt.Errorf("circuit still %s, want %s", breaker.State(), state)
		}
		time.Sleep(20 * time.Millisecond)
	}
	return nil
}
