// Command ratelimit shows the ratelimit middleware limiting the rate of
// the requests of each client with a token bucket: a bucket of burst
// tokens, refilled at the rate of tokens per second, each request taking
// one, a request finding its bucket empty being answered with a 429 and a
// Retry-After header. A client is told by the principal an authentication
// middleware set, or else by its IP. The buckets are held by a rate limit
// store, here the memory store of the process.
//
// Run it from the root of the repository:
//
//	go run ./examples/rest/ratelimit
//
// It needs no external service: the buckets are held in memory (configure
// a redis or database store to share them across the instances of an
// application), the server listens on a free local port, and the example
// sends it bursts of requests as several clients, printing the responses,
// then closes the server.
package main

import (
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"strings"
	"time"

	"go.uber.org/dig"

	"github.com/cjdias/flam-in-go/pkg/flam"
	"github.com/cjdias/flam-in-go/pkg/flam/app"
	"github.com/cjdias/flam-in-go/pkg/flam/container"
	"github.com/cjdias/flam-in-go/pkg/flam/envelope"
	"github.com/cjdias/flam-in-go/pkg/flam/factory"
	flamratelimit "github.com/cjdias/flam-in-go/pkg/flam/ratelimit"
	"github.com/cjdias/flam-in-go/pkg/flam/ratelimit/stores/memory"
	"github.com/cjdias/flam-in-go/pkg/flam/rest"
	"github.com/cjdias/flam-in-go/pkg/flam/rest/middlewares"
	"github.com/cjdias/flam-in-go/pkg/flam/rest/middlewares/apikey"
	"github.com/cjdias/flam-in-go/pkg/flam/rest/middlewares/ratelimit"
	"github.com/cjdias/flam-in-go/pkg/flam/rest/servers"
	"github.com/cjdias/flam-in-go/pkg/flam/rest/servers/standard"
	"github.com/cjdias/flam-in-go/pkg/flam/watchdog"
)

// quotes is the endpoint register of the "api" group.
type quotes struct{}

// Group returns the group of the servers serving the endpoints.
func (quotes) Group() string {
	return "api"
}

// Register registers the endpoint.
func (quotes) Register(router flam.IRestRouter) error {
	return router.Handle(flam.RestEndpoint{Id: 1, Pattern: "GET /quote"},
		http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
			_ = rest.WriteEnvelope(w, req, envelope.NewEnvelope("stay hungry"))
		}))
}

// configuration returns the configuration of the application, the
// equivalent of the YAML:
//
//	flam:
//	  rest:
//	    servers:
//	      api:
//	        driver: flam.rest.servers.driver.standard
//	        address: 127.0.0.1:0
//	        middlewares: [apikey, ratelimit]
//	    middlewares:
//	      apikey: {driver: flam.rest.middlewares.driver.apikey, optional: true, keys: {alice: key-alice, bob: key-bob}}
//	      ratelimit: {driver: flam.rest.middlewares.driver.ratelimit, rate: 1, burst: 3, store: memory}
func configuration() container.Bag {
	bag := container.Bag{}
	for path, value := range map[string]any{
		rest.ServerConfigPath + ".api": container.Bag{
			factory.ConfigFieldDriver:   standard.Driver,
			standard.ConfigFieldAddress: "127.0.0.1:0",
			// apikey first, so that ratelimit limits each principal
			// rather than each address
			standard.ConfigFieldMiddlewares: []any{apikey.Id, ratelimit.Id},
		},
		rest.MiddlewareConfigPath + "." + apikey.Id: container.Bag{
			factory.ConfigFieldDriver:  apikey.Driver,
			apikey.ConfigFieldOptional: true,
			apikey.ConfigFieldKeys:     container.Bag{"alice": "key-alice", "bob": "key-bob"},
		},
		// buckets of 3 tokens, refilled at 1 token per second, held by
		// the store of id "memory", which the memory store bundle
		// configures; trusted_proxy_header would read the IP of the
		// clients from a header set by a proxy, such as X-Forwarded-For
		rest.MiddlewareConfigPath + "." + ratelimit.Id: container.Bag{
			factory.ConfigFieldDriver:  ratelimit.Driver,
			ratelimit.ConfigFieldRate:  1.0,
			ratelimit.ConfigFieldBurst: 3,
			ratelimit.ConfigFieldStore: memory.Id,
		},
	} {
		if err := bag.Set(path, value); err != nil {
			log.Fatal(err)
		}
	}
	return bag
}

func main() {
	a := app.New(configuration())
	defer func() {
		if err := a.Close(); err != nil {
			log.Println("close:", err)
		}
	}()
	// The rate limit feature provides the store factory the middleware
	// takes its store from, and the memory driver configures the store of
	// id "memory".
	for _, b := range []flam.IBundle{
		flamratelimit.NewBundle(), memory.NewBundle(),
		rest.NewBundle(), servers.NewBundle(), middlewares.NewBundle(), watchdog.NewBundle(),
	} {
		if err := a.RegisterBundle(b); err != nil {
			log.Fatal(err)
		}
	}
	if err := a.Provide(func() flam.IRestEndpointRegister { return quotes{} }, dig.Group(rest.EndpointGroup)); err != nil {
		log.Fatal(err)
	}

	if err := a.Boot(); err != nil {
		log.Fatal(err)
	}
	var server flam.IRestServer
	if err := a.Invoke(func(f flam.IRestServerFactory) (err error) {
		server, err = f.Get("api")
		return err
	}); err != nil {
		log.Fatal(err)
	}

	go func() {
		defer func() { _ = server.Close() }()
		base, err := waitListening(server)
		if err != nil {
			log.Println(err)
			return
		}
		fmt.Println("# alice sends 5 requests in a row: her 3 tokens serve 3, the others are limited")
		for range 5 {
			call("alice", base+"/quote", "key-alice")
		}
		fmt.Println("# bob has his own bucket, untouched by alice")
		call("bob", base+"/quote", "key-bob")
		fmt.Println("# an anonymous client is told by its IP, with a bucket of its own")
		call("anonymous", base+"/quote", "")
		fmt.Println("# a second later, as Retry-After told, alice has got a token back")
		time.Sleep(time.Second)
		call("alice", base+"/quote", "key-alice")
	}()

	if err := a.Run(); err != nil {
		log.Fatal(err)
	}
}

// waitListening waits, for 5 seconds at most, until the server listens,
// returning its base URL.
func waitListening(server flam.IRestServer) (string, error) {
	for range 500 {
		if address := server.Address(); !strings.HasSuffix(address, ":0") {
			return "http://" + address, nil
		}
		time.Sleep(10 * time.Millisecond)
	}
	return "", errors.New("the server did not start listening")
}

// call sends a GET request of the URL as the client of the name, with its
// API key unless empty, printing the status, the Retry-After header and
// the body of its response.
func call(client, url, key string) {
	req, err := http.NewRequest(http.MethodGet, url, nil)
	if err != nil {
		log.Println(err)
		return
	}
	if key != "" {
		req.Header.Set("X-Api-Key", key)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		log.Println(err)
		return
	}
	defer func() { _ = resp.Body.Close() }()
	data, _ := io.ReadAll(resp.Body)
	fmt.Printf("> GET /quote as %s\n< %d %s\n", client, resp.StatusCode, strings.TrimSpace(string(data)))
	if retry := resp.Header.Get("Retry-After"); retry != "" {
		fmt.Println("  Retry-After:", retry)
	}
}
