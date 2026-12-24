// Command idempotency shows the idempotency middleware making the POST
// and PATCH requests idempotent by their Idempotency-Key header: the
// first response to a key is stored in a cache, and a retry of the same
// request is answered with it, without running the handler again, so
// that a client that got no answer can retry without paying twice.
//
// Run it from the root of the repository:
//
//	go run ./examples/rest/idempotency
//
// It needs no external service: the responses are stored by a memory
// cache adaptor (configure a redis one to share them across the instances
// of an application), the server listens on a free local port, and the
// example sends it payments and their retries, printing the responses and
// how many times the handler ran, then closes the server.
package main

import (
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"strings"
	"sync/atomic"
	"time"

	"go.uber.org/dig"

	"github.com/cjdias/flam-in-go/pkg/flam"
	"github.com/cjdias/flam-in-go/pkg/flam/app"
	"github.com/cjdias/flam-in-go/pkg/flam/cache"
	"github.com/cjdias/flam-in-go/pkg/flam/cache/adaptors/memory"
	"github.com/cjdias/flam-in-go/pkg/flam/cache/key_generators/field"
	"github.com/cjdias/flam-in-go/pkg/flam/cache/serializers/json"
	"github.com/cjdias/flam-in-go/pkg/flam/container"
	"github.com/cjdias/flam-in-go/pkg/flam/envelope"
	"github.com/cjdias/flam-in-go/pkg/flam/factory"
	"github.com/cjdias/flam-in-go/pkg/flam/rest"
	"github.com/cjdias/flam-in-go/pkg/flam/rest/middlewares"
	"github.com/cjdias/flam-in-go/pkg/flam/rest/middlewares/bodylimit"
	"github.com/cjdias/flam-in-go/pkg/flam/rest/middlewares/idempotency"
	"github.com/cjdias/flam-in-go/pkg/flam/rest/servers"
	"github.com/cjdias/flam-in-go/pkg/flam/rest/servers/standard"
	"github.com/cjdias/flam-in-go/pkg/flam/watchdog"
)

// payments is the endpoint register of the "api" group, counting the
// payments it made, so that the output tells whether a retry ran the
// handler again.
type payments struct {
	made atomic.Int64
}

// Group returns the group of the servers serving the endpoints.
func (*payments) Group() string {
	return "api"
}

// Register registers the endpoint, answering 201 with the id of the new
// payment and its Location, a header the middleware stores by default.
func (r *payments) Register(router flam.IRestRouter) error {
	return router.Handle(flam.RestEndpoint{Id: 1, Pattern: "POST /payments", Status: http.StatusCreated},
		http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
			var body struct {
				Amount int `json:"amount"`
			}
			if err := rest.DecodeJSON(req, &body); err != nil {
				_ = rest.WriteEnvelope(w, req, envelope.NewEnvelope().WithNewError(rest.RequestBodyStatus(err), err))
				return
			}
			id := r.made.Add(1)
			w.Header().Set("Location", fmt.Sprintf("/payments/%d", id))
			_ = rest.WriteEnvelope(w, req, envelope.NewEnvelope(map[string]any{"id": id, "amount": body.Amount}))
		}))
}

// configuration returns the configuration of the application, the
// equivalent of the YAML:
//
//	flam:
//	  cache:
//	    adaptors:
//	      idempotency: {driver: flam.cache.adaptors.driver.memory}
//	  rest:
//	    servers:
//	      api:
//	        driver: flam.rest.servers.driver.standard
//	        address: 127.0.0.1:0
//	        middlewares: [bodylimit, idempotency]
//	    middlewares:
//	      idempotency:
//	        driver: flam.rest.middlewares.driver.idempotency
//	        cache: idempotency
//	        ttl: 1h
func configuration() container.Bag {
	bag := container.Bag{}
	for path, value := range map[string]any{
		// the cache adaptor storing the responses, its serializer and key
		// generator taking the defaults their bundles set: json and field
		cache.AdaptorConfigPath + ".idempotency": container.Bag{
			factory.ConfigFieldDriver: memory.Driver,
		},
		rest.ServerConfigPath + ".api": container.Bag{
			factory.ConfigFieldDriver:   standard.Driver,
			standard.ConfigFieldAddress: "127.0.0.1:0",
			// bodylimit before idempotency, which reads the bodies whole
			// to hash them
			standard.ConfigFieldMiddlewares: []any{bodylimit.Id, idempotency.Id},
		},
		// the responses are kept for an hour; the key is optional, as by
		// default, a request without one being served as it is
		rest.MiddlewareConfigPath + "." + idempotency.Id: container.Bag{
			factory.ConfigFieldDriver:    idempotency.Driver,
			idempotency.ConfigFieldCache: "idempotency",
			idempotency.ConfigFieldTTL:   "1h",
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
	// The cache feature provides the adaptor factory the middleware takes
	// its adaptor from, with the drivers of the adaptor, its serializer
	// and its key generator.
	for _, b := range []flam.IBundle{
		cache.NewBundle(), json.NewBundle(), field.NewBundle(), memory.NewBundle(),
		rest.NewBundle(), servers.NewBundle(), middlewares.NewBundle(), watchdog.NewBundle(),
	} {
		if err := a.RegisterBundle(b); err != nil {
			log.Fatal(err)
		}
	}
	register := &payments{}
	if err := a.Provide(func() flam.IRestEndpointRegister { return register }, dig.Group(rest.EndpointGroup)); err != nil {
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
		url := base + "/payments"
		fmt.Println("# a payment, with its idempotency key")
		call(url, "pay-001", `{"amount":100}`)
		fmt.Println("# its retry is answered with the stored response: the handler does not run")
		call(url, "pay-001", `{"amount":100}`)
		fmt.Printf("  payments made so far: %d\n", register.made.Load())
		fmt.Println("# the same key with another body is refused: 422")
		call(url, "pay-001", `{"amount":999}`)
		fmt.Println("# another key is another payment")
		call(url, "pay-002", `{"amount":50}`)
		fmt.Println("# without key, every request runs the handler")
		call(url, "", `{"amount":10}`)
		call(url, "", `{"amount":10}`)
		fmt.Printf("  payments made: %d\n", register.made.Load())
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

// call sends a POST request of the URL and JSON body, with the
// Idempotency-Key header unless the key is empty, printing the status,
// the Location and Idempotent-Replayed headers and the body of its
// response.
func call(url, key, body string) {
	req, err := http.NewRequest(http.MethodPost, url, strings.NewReader(body))
	if err != nil {
		log.Println(err)
		return
	}
	req.Header.Set("Content-Type", "application/json")
	fmt.Print("> POST /payments ", body)
	if key != "" {
		req.Header.Set("Idempotency-Key", key)
		fmt.Print(" (Idempotency-Key: ", key, ")")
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
	for _, name := range []string{"Location", idempotency.ReplayedHeader} {
		if value := resp.Header.Get(name); value != "" {
			fmt.Printf("  %s: %s\n", name, value)
		}
	}
}
