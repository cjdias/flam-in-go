// Command requests walks through the outgoing HTTP clients of flam: a
// client configured with a base URL, default headers and a timeout,
// taken from the client factory by its id, sending requests with Request
// and Do.
//
// Run it from the root of the repository:
//
//	go run ./examples/client/requests
//
// It needs no external service: the "users" service the clients call is
// an httptest server started by the example.
package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/http/httptest"
	"strings"
	"time"

	"github.com/cjdias/flam-in-go/pkg/flam"
	"github.com/cjdias/flam-in-go/pkg/flam/app"
	"github.com/cjdias/flam-in-go/pkg/flam/client"
	"github.com/cjdias/flam-in-go/pkg/flam/client/clients"
	"github.com/cjdias/flam-in-go/pkg/flam/client/clients/standard"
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
	// The service called: it echoes the method, the path, the
	// X-Api-Version header and the body of each request, while /slow
	// answers after a second, unless the request is cancelled first.
	users := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		if req.URL.Path == "/v1/slow" {
			select {
			case <-time.After(time.Second):
			case <-req.Context().Done():
				return
			}
		}
		body, _ := io.ReadAll(req.Body)
		_, _ = fmt.Fprintf(w, "%s %s version=%s body=%q",
			req.Method, req.URL.Path, req.Header.Get("X-Api-Version"), body)
	}))
	defer users.Close()

	a := app.New(configuration(users.URL + "/v1/"))
	defer func() {
		// Closing the application closes the client factory, and so its
		// clients, releasing their idle connections.
		if err := a.Close(); err != nil {
			log.Println("close:", err)
		}
	}()
	// The client bundle provides the client and circuit breaker
	// factories; the clients bundle registers the client drivers, the
	// standard one among them, which also configures a client of id
	// "standard", without base URL.
	for _, b := range []flam.IBundle{client.NewBundle(), clients.NewBundle()} {
		if err := a.RegisterBundle(b); err != nil {
			return err
		}
	}
	if err := a.Boot(); err != nil {
		return err
	}

	return a.Invoke(func(clientFactory flam.IClientFactory) error {
		fmt.Println("1. the clients of the factory:", clientFactory.Available())

		// A client is created on its first Get, then kept: the factory
		// returns the same client to every caller, and it is safe for
		// concurrent use.
		c, err := clientFactory.Get("users")
		if err != nil {
			return err
		}
		ctx := context.Background()

		// 2. Relative URLs are resolved against the base URL, as
		// url.ResolveReference does: "users/7" follows the path of the
		// base URL, while "/health" replaces it.
		fmt.Println("2. relative URLs, resolved against the base URL")
		for _, u := range []string{"users/7", "/health"} {
			if err := show(c.Request(ctx, http.MethodGet, u, nil)); err != nil {
				return err
			}
		}

		// 3. The default headers are added to the requests not setting
		// them: a request setting X-Api-Version keeps its own. Do takes
		// a ready http.Request, which it does not change.
		fmt.Println("3. a request setting a default header keeps its own value")
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, "users", strings.NewReader(`{"name":"ann"}`))
		if err != nil {
			return err
		}
		req.Header.Set("X-Api-Version", "3")
		if err := show(c.Do(req)); err != nil {
			return err
		}

		// 4. Each attempt of a request has the timeout of the client, its
		// body included. The error wraps standard.ErrRequest, and tells
		// the client, the method and the URL.
		fmt.Println("4. a request outlasting the timeout of 200ms fails")
		start := time.Now()
		_, err = c.Request(ctx, http.MethodGet, "slow", nil)
		fmt.Printf("   after %s: ErrRequest=%v\n   %v\n",
			time.Since(start).Round(100*time.Millisecond), errors.Is(err, standard.ErrRequest), err)

		// 5. The context of the request bounds it too, whatever the
		// timeout of the client.
		fmt.Println("5. a request whose context is cancelled fails at once")
		cancelled, cancel := context.WithCancel(ctx)
		cancel()
		_, err = c.Request(cancelled, http.MethodGet, "users/7", nil)
		fmt.Println("   context.Canceled:", errors.Is(err, context.Canceled))

		// 6. The default "standard" client has no base URL: its requests
		// must be absolute, a relative one failing with
		// standard.ErrInvalidRequest before anything is sent.
		fmt.Println("6. the \"standard\" client, without base URL")
		plain, err := clientFactory.Get(standard.Id)
		if err != nil {
			return err
		}
		if err := show(plain.Request(ctx, http.MethodGet, users.URL+"/v1/users/8", nil)); err != nil {
			return err
		}
		_, err = plain.Request(ctx, http.MethodGet, "users/8", nil)
		fmt.Println("   a relative URL: ErrInvalidRequest =", errors.Is(err, standard.ErrInvalidRequest))
		return nil
	})
}

// configuration returns the configuration of the example. In YAML:
//
//	flam:
//	  client:
//	    clients:
//	      users:
//	        driver: flam.client.clients.driver.standard
//	        base_url: <server>/v1/
//	        timeout: 200ms
//	        headers: {X-Api-Version: "2"}
func configuration(baseURL string) flam.IBag {
	values := container.Bag{}
	for path, value := range map[string]any{
		client.ClientConfigPath + ".users": container.Bag{
			factory.ConfigFieldDriver: standard.Driver,
			// With a trailing slash, so that "users/7" is resolved below
			// /v1/ rather than replacing its last segment.
			standard.ConfigFieldBaseURL: baseURL,
			// Per attempt, the reading of the body included; 30s unless
			// set, 0 for none.
			standard.ConfigFieldTimeout: "200ms",
			standard.ConfigFieldHeaders: container.Bag{"X-Api-Version": "2"},
		},
	} {
		if err := values.Set(path, value); err != nil {
			log.Fatal(err)
		}
	}
	return values
}

// show prints the status and body of the response, closing its body, as
// the caller of a client must.
func show(resp *http.Response, err error) error {
	if err != nil {
		return err
	}
	defer func() { _ = resp.Body.Close() }()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return err
	}
	fmt.Printf("   %d %s\n", resp.StatusCode, body)
	return nil
}
