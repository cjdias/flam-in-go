// Command apikey shows the apikey middleware authenticating the requests
// by an API key, sent in a header or a query parameter: the keys are
// given per principal, so that the handlers and the other middlewares
// know which client calls, and a principal may hold several keys, so that
// its key can be rotated without downtime.
//
// Run it from the root of the repository:
//
//	go run ./examples/rest/apikey
//
// It needs no external service: the server listens on a free local port,
// the example calls it with and without keys, printing the requests and
// responses, then closes the server.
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
	"github.com/cjdias/flam-in-go/pkg/flam/rest"
	"github.com/cjdias/flam-in-go/pkg/flam/rest/middlewares"
	"github.com/cjdias/flam-in-go/pkg/flam/rest/middlewares/apikey"
	"github.com/cjdias/flam-in-go/pkg/flam/rest/servers"
	"github.com/cjdias/flam-in-go/pkg/flam/rest/servers/standard"
	"github.com/cjdias/flam-in-go/pkg/flam/watchdog"
)

// whoami is the endpoint register of the "api" group, answering the
// principal of the request and the kind of middleware that set it.
type whoami struct{}

// Group returns the group of the servers serving the endpoints.
func (whoami) Group() string {
	return "api"
}

// Register registers the endpoint.
func (whoami) Register(router flam.IRestRouter) error {
	return router.Handle(flam.RestEndpoint{Id: 1, Pattern: "GET /whoami"},
		http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
			// the source of the principals of the apikey middleware is
			// apikey.PrincipalSource, telling them apart from the
			// subjects of the tokens of the same name
			principal, _ := rest.PrincipalOf(req.Context())
			source, _ := rest.PrincipalSourceOf(req.Context())
			_ = rest.WriteEnvelope(w, req, envelope.NewEnvelope(map[string]any{
				"principal": principal, "source": source,
			}))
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
//	        middlewares: [apikey]
//	    middlewares:
//	      apikey:
//	        driver: flam.rest.middlewares.driver.apikey
//	        query: api_key
//	        keys:
//	          billing: [key-billing-old, key-billing-new]
//	          reports: key-reports
//
// The keys are keyed by the name of their principal, rather than by the
// keys themselves, as the configuration paths are split on their dots.
// In a real application they come from a secret store, not the code.
func configuration() container.Bag {
	bag := container.Bag{}
	for path, value := range map[string]any{
		rest.ServerConfigPath + ".api": container.Bag{
			factory.ConfigFieldDriver:       standard.Driver,
			standard.ConfigFieldAddress:     "127.0.0.1:0",
			standard.ConfigFieldMiddlewares: []any{apikey.Id},
		},
		rest.MiddlewareConfigPath + "." + apikey.Id: container.Bag{
			factory.ConfigFieldDriver: apikey.Driver,
			// the key is read from the X-Api-Key header first, by
			// default, then from this query parameter, which proxies may
			// log: prefer the header
			apikey.ConfigFieldQuery: "api_key",
			apikey.ConfigFieldKeys: container.Bag{
				// two keys while billing rotates its key
				"billing": []any{"key-billing-old", "key-billing-new"},
				"reports": "key-reports",
			},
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
	for _, b := range []flam.IBundle{
		rest.NewBundle(), servers.NewBundle(), middlewares.NewBundle(), watchdog.NewBundle(),
	} {
		if err := a.RegisterBundle(b); err != nil {
			log.Fatal(err)
		}
	}
	if err := a.Provide(func() flam.IRestEndpointRegister { return whoami{} }, dig.Group(rest.EndpointGroup)); err != nil {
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
		fmt.Println("# the key of the header names its principal")
		call(base+"/whoami", "key-reports")
		fmt.Println("# both keys of billing are accepted while it rotates")
		call(base+"/whoami", "key-billing-old")
		call(base+"/whoami", "key-billing-new")
		fmt.Println("# the key may be sent in the query parameter too")
		call(base+"/whoami?api_key=key-reports", "")
		fmt.Println("# no key: 401, with the ApiKey challenge")
		call(base+"/whoami", "")
		fmt.Println("# an unknown key: 401")
		call(base+"/whoami", "key-guessed")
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

// call sends a GET request of the URL, with the X-Api-Key header unless
// the key is empty, printing the status, the WWW-Authenticate header and
// the body of its response.
func call(url, key string) {
	req, err := http.NewRequest(http.MethodGet, url, nil)
	if err != nil {
		log.Println(err)
		return
	}
	fmt.Print("> GET ", req.URL.RequestURI())
	if key != "" {
		req.Header.Set("X-Api-Key", key)
		fmt.Print(" (X-Api-Key: ", key, ")")
	}
	fmt.Println()
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		log.Println(err)
		return
	}
	defer func() { _ = resp.Body.Close() }()
	data, _ := io.ReadAll(resp.Body)
	fmt.Printf("< %d %s\n", resp.StatusCode, strings.TrimSpace(string(data)))
	if challenge := resp.Header.Get("WWW-Authenticate"); challenge != "" {
		fmt.Println("  WWW-Authenticate:", challenge)
	}
}
