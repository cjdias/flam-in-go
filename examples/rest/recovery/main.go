// Command recovery shows the envelope middleware answering the panics of
// the handlers with envelopes: a handler may panic with the envelope, or
// the envelope error, of its response as a control flow, while any other
// panic is answered with a 500 that hides its details, unless the
// middleware is told to expose them, as on a development server.
//
// Run it from the root of the repository:
//
//	go run ./examples/rest/recovery
//
// It needs no external service: two servers listen on free local ports,
// one with the default envelope middleware and one exposing the errors,
// the example calls both, printing the requests and responses, then
// closes them.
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
	envelopemw "github.com/cjdias/flam-in-go/pkg/flam/rest/middlewares/envelope"
	"github.com/cjdias/flam-in-go/pkg/flam/rest/servers"
	"github.com/cjdias/flam-in-go/pkg/flam/rest/servers/standard"
	"github.com/cjdias/flam-in-go/pkg/flam/watchdog"
)

// errOutOfStock is the error a handler panics with as a control flow,
// wrapped in an envelope error giving its status.
var errOutOfStock = errors.New("out of stock")

// panics is the endpoint register of the "api" group, served by both
// servers, each endpoint panicking with another kind of value.
type panics struct{}

// Group returns the group of the servers serving the endpoints.
func (panics) Group() string {
	return "api"
}

// Register registers one endpoint per kind of panic.
func (panics) Register(router flam.IRestRouter) error {
	for _, e := range []struct {
		endpoint flam.RestEndpoint
		value    any
	}{
		// an envelope is answered as it is
		{flam.RestEndpoint{Id: 1, Pattern: "GET /envelope"},
			envelope.NewEnvelope().WithNewError(http.StatusConflict, errOutOfStock)},
		// an envelope error is answered with an envelope holding it
		{flam.RestEndpoint{Id: 2, Pattern: "GET /error"},
			envelope.NewError(http.StatusUnprocessableEntity, errOutOfStock).WithErrorId(9)},
		// any other error is a 500, its message exposed only when told
		{flam.RestEndpoint{Id: 3, Pattern: "GET /bug"},
			errors.New("database password is hunter2")},
		// any other value is a 500 holding the internal error
		{flam.RestEndpoint{Id: 4, Pattern: "GET /value"}, 42},
	} {
		value := e.value
		if err := router.Handle(e.endpoint, http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
			// a header describing the body the handler meant to write
			// is removed, as it would not describe the envelope
			w.Header().Set("ETag", `"stale"`)
			panic(value)
		})); err != nil {
			return err
		}
	}
	return nil
}

// configuration returns the configuration of the application, the
// equivalent of the YAML:
//
//	flam:
//	  rest:
//	    servers:
//	      api: {driver: flam.rest.servers.driver.standard, address: 127.0.0.1:0, middlewares: [envelope]}
//	      debug:
//	        driver: flam.rest.servers.driver.standard
//	        address: 127.0.0.1:0
//	        group: api
//	        middlewares: [envelope_debug]
//	    middlewares:
//	      envelope_debug: {driver: flam.rest.middlewares.driver.envelope, expose_errors: true}
func configuration() container.Bag {
	bag := container.Bag{}
	for path, value := range map[string]any{
		rest.ServerConfigPath + ".api": container.Bag{
			factory.ConfigFieldDriver:       standard.Driver,
			standard.ConfigFieldAddress:     "127.0.0.1:0",
			standard.ConfigFieldMiddlewares: []any{envelopemw.Id},
		},
		rest.ServerConfigPath + ".debug": container.Bag{
			factory.ConfigFieldDriver:       standard.Driver,
			standard.ConfigFieldAddress:     "127.0.0.1:0",
			standard.ConfigFieldGroup:       "api",
			standard.ConfigFieldMiddlewares: []any{"envelope_debug"},
		},
		// a second middleware of the envelope driver, under its own id,
		// exposing the messages of the unexpected errors: never in
		// production, as they may hold anything
		rest.MiddlewareConfigPath + ".envelope_debug": container.Bag{
			factory.ConfigFieldDriver:          envelopemw.Driver,
			envelopemw.ConfigFieldExposeErrors: true,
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
	if err := a.Provide(func() flam.IRestEndpointRegister { return panics{} }, dig.Group(rest.EndpointGroup)); err != nil {
		log.Fatal(err)
	}

	if err := a.Boot(); err != nil {
		log.Fatal(err)
	}
	var api, debug flam.IRestServer
	if err := a.Invoke(func(f flam.IRestServerFactory) (err error) {
		if api, err = f.Get("api"); err != nil {
			return err
		}
		debug, err = f.Get("debug")
		return err
	}); err != nil {
		log.Fatal(err)
	}

	go func() {
		defer func() {
			_ = api.Close()
			_ = debug.Close()
		}()
		apiBase, err := waitListening(api)
		if err != nil {
			log.Println(err)
			return
		}
		debugBase, err := waitListening(debug)
		if err != nil {
			log.Println(err)
			return
		}
		fmt.Println("# a panic with an envelope answers it")
		call(apiBase + "/envelope")
		fmt.Println("# a panic with an envelope error answers an envelope holding it")
		call(apiBase + "/error")
		fmt.Println("# a panic with another error answers a 500, its message hidden")
		call(apiBase + "/bug")
		fmt.Println("# ... unless the middleware exposes the errors")
		call(debugBase + "/bug")
		fmt.Println("# a panic with any other value answers a 500, even when exposing the errors")
		call(debugBase + "/value")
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

// call sends a GET request of the URL, printing the status, the ETag
// header and the body of its response.
func call(url string) {
	fmt.Println("> GET", url[strings.LastIndex(url, "/"):])
	resp, err := http.Get(url)
	if err != nil {
		log.Println(err)
		return
	}
	defer func() { _ = resp.Body.Close() }()
	data, _ := io.ReadAll(resp.Body)
	fmt.Printf("< %d (ETag %q) %s\n", resp.StatusCode, resp.Header.Get("ETag"), strings.TrimSpace(string(data)))
}
