// Command retries shows how the standard client of flam sends a failed
// request again: the requests of an idempotent method failing with a 5xx
// status, or failing to reach the server, are retried up to the retries
// of the client, after a delay doubled at each retry up to its maximum,
// while the other methods, such as POST, are sent once.
//
// Run it from the root of the repository:
//
//	go run ./examples/client/retries
//
// It needs no external service: the services called are httptest servers
// started by the example.
package main

import (
	"context"
	"fmt"
	"log"
	"net/http"
	"net/http/httptest"
	"sync"
	"time"

	"github.com/cjdias/flam-in-go/pkg/flam"
	"github.com/cjdias/flam-in-go/pkg/flam/app"
	"github.com/cjdias/flam-in-go/pkg/flam/client"
	"github.com/cjdias/flam-in-go/pkg/flam/client/clients"
	"github.com/cjdias/flam-in-go/pkg/flam/client/clients/standard"
	"github.com/cjdias/flam-in-go/pkg/flam/container"
	"github.com/cjdias/flam-in-go/pkg/flam/factory"
)

// flakyServer answers 503 to the first two requests of each method and
// path, then 200, printing each attempt with the time since the first
// one, so that the delays between the retries show.
type flakyServer struct {
	mu       sync.Mutex
	attempts map[string]int
	first    map[string]time.Time
}

// ServeHTTP answers a request, as an http.Handler.
func (s *flakyServer) ServeHTTP(w http.ResponseWriter, req *http.Request) {
	s.mu.Lock()
	key := req.Method + " " + req.URL.Path
	s.attempts[key]++
	n := s.attempts[key]
	if n == 1 {
		s.first[key] = time.Now()
	}
	since := time.Since(s.first[key]).Round(10 * time.Millisecond)
	s.mu.Unlock()

	status := http.StatusOK
	if n <= 2 || req.URL.Path == "/down" {
		status = http.StatusServiceUnavailable
	}
	fmt.Printf("   server: attempt %d of %s at +%s -> %d\n", n, key, since, status)
	w.WriteHeader(status)
}

func main() {
	if err := run(); err != nil {
		log.Fatal(err)
	}
}

// run holds the body of the example, so that its deferred calls, such as
// stopping the servers, run before the program exits.
func run() error {
	flaky := httptest.NewServer(&flakyServer{attempts: map[string]int{}, first: map[string]time.Time{}})
	defer flaky.Close()

	// A server that is gone: its address refuses the connections.
	gone := httptest.NewServer(http.NotFoundHandler())
	goneURL := gone.URL
	gone.Close()

	a := app.New(configuration(flaky.URL, goneURL))
	defer func() {
		if err := a.Close(); err != nil {
			log.Println("close:", err)
		}
	}()
	for _, b := range []flam.IBundle{client.NewBundle(), clients.NewBundle()} {
		if err := a.RegisterBundle(b); err != nil {
			return err
		}
	}
	if err := a.Boot(); err != nil {
		return err
	}

	return a.Invoke(func(clientFactory flam.IClientFactory) error {
		c, err := clientFactory.Get("flaky")
		if err != nil {
			return err
		}
		ctx := context.Background()

		// 1. GET is idempotent: the two 503 answers are retried, after
		// 50ms then 100ms, and the caller only sees the final 200.
		fmt.Println("1. GET /orders fails twice, then succeeds")
		if err := status(c.Request(ctx, http.MethodGet, "/orders", nil)); err != nil {
			return err
		}

		// 2. POST is not idempotent: sending it again could create the
		// order twice, so it is sent once, and its 503 returned. A 5xx
		// answer is a response, not an error.
		fmt.Println("2. POST /orders is sent once")
		if err := status(c.Request(ctx, http.MethodPost, "/orders", nil)); err != nil {
			return err
		}

		// 3. A server failing every attempt: the client gives up after
		// its 3 retries, 4 attempts in all, the delays doubling from 50ms
		// and capped at 150ms, and returns the last response.
		fmt.Println("3. GET /down fails every attempt")
		if err := status(c.Request(ctx, http.MethodGet, "/down", nil)); err != nil {
			return err
		}

		// 4. A server that cannot be reached is retried alike, the error
		// of the last attempt being returned.
		fmt.Println("4. a server refusing the connections")
		g, err := clientFactory.Get("gone")
		if err != nil {
			return err
		}
		start := time.Now()
		_, err = g.Request(ctx, http.MethodGet, "/orders", nil)
		fmt.Printf("   failed after %s (2 retries): %v\n", time.Since(start).Round(10*time.Millisecond), err != nil)
		return nil
	})
}

// configuration returns the configuration of the example. In YAML:
//
//	flam:
//	  client:
//	    clients:
//	      flaky: {driver: flam.client.clients.driver.standard, base_url: <flaky>, retries: 3, retry_delay: 50ms, retry_max_delay: 150ms}
//	      gone:  {driver: flam.client.clients.driver.standard, base_url: <gone>, retries: 2, retry_delay: 50ms}
func configuration(flakyURL, goneURL string) flam.IBag {
	values := container.Bag{}
	for path, value := range map[string]any{
		client.ClientConfigPath + ".flaky": container.Bag{
			factory.ConfigFieldDriver:   standard.Driver,
			standard.ConfigFieldBaseURL: flakyURL,
			// The times a failed request is sent again, 0 unless set.
			standard.ConfigFieldRetries: 3,
			// The delay before the first retry, doubled at each
			// following one, up to the maximum: 50ms, 100ms, 150ms.
			standard.ConfigFieldRetryDelay:    "50ms",
			standard.ConfigFieldRetryMaxDelay: "150ms",
		},
		client.ClientConfigPath + ".gone": container.Bag{
			factory.ConfigFieldDriver:      standard.Driver,
			standard.ConfigFieldBaseURL:    goneURL,
			standard.ConfigFieldRetries:    2,
			standard.ConfigFieldRetryDelay: "50ms",
		},
	} {
		if err := values.Set(path, value); err != nil {
			log.Fatal(err)
		}
	}
	return values
}

// status prints the status of the response seen by the caller, closing
// its body.
func status(resp *http.Response, err error) error {
	if err != nil {
		return err
	}
	_ = resp.Body.Close()
	fmt.Println("   caller: got", resp.Status)
	return nil
}
