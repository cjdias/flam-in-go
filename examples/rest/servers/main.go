// Command servers runs several REST servers in one application: each
// server is configured by its id, listens on its own address, and serves
// the endpoint registers of its group, so that a public API and an admin
// API live apart, while two servers may also share a group to serve the
// same endpoints. It also shows the default middlewares of the servers,
// replaced by the list of a server.
//
// Run it from the root of the repository:
//
//	go run ./examples/rest/servers
//
// It needs no external service: the servers listen on free local ports,
// the example calls each of them, printing the requests and responses,
// then closes them all, which ends the run of the application.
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
	"github.com/cjdias/flam-in-go/pkg/flam/rest/middlewares/requestid"
	"github.com/cjdias/flam-in-go/pkg/flam/rest/middlewares/secure"
	"github.com/cjdias/flam-in-go/pkg/flam/rest/servers"
	"github.com/cjdias/flam-in-go/pkg/flam/rest/servers/standard"
	"github.com/cjdias/flam-in-go/pkg/flam/watchdog"
)

// register is an endpoint register answering, on every endpoint, which
// endpoint it is, so that the output tells which server served what. It
// serves the servers of its group.
type register struct {
	group     string
	endpoints []flam.RestEndpoint
}

// Group returns the group of the servers serving the endpoints.
func (r register) Group() string {
	return r.group
}

// Register registers every endpoint, each answering its own description,
// read from the context of the request by rest.EndpointOf: the router of
// each server sets on its endpoints the service id of the configuration.
func (r register) Register(router flam.IRestRouter) error {
	for _, endpoint := range r.endpoints {
		if err := router.Handle(endpoint, http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
			e, _ := rest.EndpointOf(req.Context())
			_ = rest.WriteEnvelope(w, req, envelope.NewEnvelope(map[string]any{
				"group": r.group, "service": e.ServiceId, "endpoint": e.Id, "pattern": e.Pattern,
			}))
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
//	    service_id: 5
//	    defaults:
//	      servers:
//	        middlewares: [requestid]
//	    servers:
//	      public: {driver: flam.rest.servers.driver.standard, address: 127.0.0.1:0, group: api}
//	      mirror: {driver: flam.rest.servers.driver.standard, address: 127.0.0.1:0, group: api}
//	      admin:
//	        driver: flam.rest.servers.driver.standard
//	        address: 127.0.0.1:0
//	        middlewares: [requestid, secure]
func configuration() container.Bag {
	bag := container.Bag{}
	for path, value := range map[string]any{
		rest.ServiceIdConfigPath: 5,
		// the middlewares of the servers listing none of their own
		rest.DefaultMiddlewaresConfigPath: []any{requestid.Id},
		// "public" and "mirror" both serve the registers of the group
		// "api", each on its own port
		rest.ServerConfigPath + ".public": container.Bag{
			factory.ConfigFieldDriver:   standard.Driver,
			standard.ConfigFieldAddress: "127.0.0.1:0",
			standard.ConfigFieldGroup:   "api",
		},
		rest.ServerConfigPath + ".mirror": container.Bag{
			factory.ConfigFieldDriver:   standard.Driver,
			standard.ConfigFieldAddress: "127.0.0.1:0",
			standard.ConfigFieldGroup:   "api",
		},
		// "admin" serves the group of its id, "admin", and lists its own
		// middlewares, replacing the default list
		rest.ServerConfigPath + ".admin": container.Bag{
			factory.ConfigFieldDriver:       standard.Driver,
			standard.ConfigFieldAddress:     "127.0.0.1:0",
			standard.ConfigFieldMiddlewares: []any{requestid.Id, secure.Id},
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

	// middlewares.NewBundle registers every middleware driver, each
	// configuring a middleware of its name, such as "requestid".
	for _, b := range []flam.IBundle{
		rest.NewBundle(), servers.NewBundle(), middlewares.NewBundle(), watchdog.NewBundle(),
	} {
		if err := a.RegisterBundle(b); err != nil {
			log.Fatal(err)
		}
	}

	// Several registers can be provided in the group: each server takes
	// those of its own group.
	for _, r := range []register{
		{group: "api", endpoints: []flam.RestEndpoint{
			{Id: 1, Pattern: "GET /orders"},
			{Id: 2, Pattern: "GET /orders/{id}"},
		}},
		{group: "admin", endpoints: []flam.RestEndpoint{
			{Id: 10, Pattern: "GET /admin/stats"},
		}},
	} {
		if err := a.Provide(func() flam.IRestEndpointRegister { return r }, dig.Group(rest.EndpointGroup)); err != nil {
			log.Fatal(err)
		}
	}

	if err := a.Boot(); err != nil {
		log.Fatal(err)
	}
	// Available lists the ids of the configured servers, sorted.
	running := map[string]flam.IRestServer{}
	if err := a.Invoke(func(f flam.IRestServerFactory) error {
		for _, id := range f.Available() {
			server, err := f.Get(id)
			if err != nil {
				return err
			}
			running[id] = server
		}
		return nil
	}); err != nil {
		log.Fatal(err)
	}

	go func() {
		// closing every server ends every process of the kennel, and so
		// the run of the application
		defer func() {
			for _, server := range running {
				_ = server.Close()
			}
		}()
		bases := map[string]string{}
		for id, server := range running {
			base, err := waitListening(server)
			if err != nil {
				log.Println(err)
				return
			}
			bases[id] = base
		}
		for _, id := range []string{"public", "mirror", "admin"} {
			fmt.Printf("server %q listens on %s\n", id, bases[id])
		}
		fmt.Println("# the public and mirror servers serve the same endpoints, of the group api")
		call(bases["public"] + "/orders/42")
		call(bases["mirror"] + "/orders/42")
		fmt.Println("# the admin server serves the group admin only, with the secure middleware too")
		call(bases["admin"] + "/admin/stats")
		call(bases["admin"] + "/orders")
		fmt.Println("# and the public server knows nothing of the admin endpoints")
		call(bases["public"] + "/admin/stats")
		fmt.Println("closing the servers")
	}()

	if err := a.Run(); err != nil {
		log.Fatal(err)
	}
	fmt.Println("the application run ended")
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

// call sends a GET request of the URL, printing the status, the body and
// the headers set by the middlewares of its response.
func call(url string) {
	fmt.Println("> GET", url)
	resp, err := http.Get(url)
	if err != nil {
		log.Println(err)
		return
	}
	defer func() { _ = resp.Body.Close() }()
	data, _ := io.ReadAll(resp.Body)
	fmt.Printf("< %d %s\n", resp.StatusCode, strings.TrimSpace(string(data)))
	fmt.Printf("  X-Request-Id: %q, X-Frame-Options: %q\n",
		resp.Header.Get("X-Request-Id"), resp.Header.Get("X-Frame-Options"))
}
