// Command hello serves a first REST API with flam: a server configured by
// id, the endpoints of its group registered by an endpoint register, the
// responses written as envelopes, and the errors written as RFC 9457
// application/problem+json documents identified by the ids of the service
// and of the endpoint.
//
// Run it from the root of the repository:
//
//	go run ./examples/rest/hello
//
// It needs no external service: the server listens on a free local port,
// the example calls it with net/http, printing each request and the
// response it got, then closes the server, which ends the run of the
// application.
package main

import (
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/gorilla/schema"
	"go.uber.org/dig"

	"github.com/cjdias/flam-in-go/pkg/flam"
	"github.com/cjdias/flam-in-go/pkg/flam/app"
	"github.com/cjdias/flam-in-go/pkg/flam/container"
	"github.com/cjdias/flam-in-go/pkg/flam/envelope"
	"github.com/cjdias/flam-in-go/pkg/flam/factory"
	"github.com/cjdias/flam-in-go/pkg/flam/rest"
	"github.com/cjdias/flam-in-go/pkg/flam/rest/servers"
	"github.com/cjdias/flam-in-go/pkg/flam/rest/servers/standard"
	"github.com/cjdias/flam-in-go/pkg/flam/watchdog"
)

// serviceId identifies this service in the ids of the errors it answers
// with, such as "s:7.e:2" for the endpoint 2, so that a client reporting
// an error tells which service and endpoint failed.
const serviceId = 7

// errUnknownGreeting is the error of the endpoint asking for a greeting
// that does not exist, answered with a 404.
var errUnknownGreeting = errors.New("unknown greeting")

// greeting is the data of the responses of the greetings endpoints. The
// envelope writes it as JSON under "data".
type greeting struct {
	Id   int    `json:"id"`
	Text string `json:"text"`
}

// greetings is an endpoint register: a value the application provides in
// the rest.EndpointGroup container group, so that every server of its
// group registers its endpoints on its router when the server is created.
// It holds the schema decoder the rest bundle provides, decoding the path
// values and the query of the requests into structs, and the greetings,
// guarded by a mutex as the server serves the requests concurrently.
type greetings struct {
	decoder *schema.Decoder
	mu      sync.Mutex
	store   map[int]string
}

// compile time check that greetings is an endpoint register
var _ flam.IRestEndpointRegister = (*greetings)(nil)

// Group returns the group of the servers serving the endpoints: a server
// serves the registers of its group, its id unless its configuration sets
// another with standard.ConfigFieldGroup.
func (r *greetings) Group() string {
	return "api"
}

// Register registers the endpoints on the router of a server. Each
// endpoint has an id, unique in the service, and a pattern as
// http.ServeMux reads it: a method, a path, and wildcards such as {id}.
// Status is the status of the successful responses, 200 when left 0.
func (r *greetings) Register(router flam.IRestRouter) error {
	for _, e := range []struct {
		endpoint flam.RestEndpoint
		handler  http.HandlerFunc
	}{
		{flam.RestEndpoint{Id: 1, Pattern: "GET /greetings"}, r.list},
		{flam.RestEndpoint{Id: 2, Pattern: "GET /greetings/{id}"}, r.get},
		{flam.RestEndpoint{Id: 3, Pattern: "POST /greetings", Status: http.StatusCreated}, r.create},
	} {
		if err := router.Handle(e.endpoint, e.handler); err != nil {
			return err
		}
	}
	return nil
}

// list answers the greetings starting with the "prefix" query parameter.
// rest.DecodeQuery decodes the query into a struct whose fields are named
// by their schema tags.
func (r *greetings) list(w http.ResponseWriter, req *http.Request) {
	var query struct {
		Prefix string `schema:"prefix"`
	}
	if err := rest.DecodeQuery(r.decoder, req, &query); err != nil {
		_ = rest.WriteEnvelope(w, req, envelope.NewEnvelope().WithNewError(http.StatusBadRequest, err))
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	list := []greeting{}
	for id := 1; id <= len(r.store); id++ {
		if strings.HasPrefix(r.store[id], query.Prefix) {
			list = append(list, greeting{Id: id, Text: r.store[id]})
		}
	}
	// rest.WriteEnvelope writes {"data": ...} with the status of the
	// endpoint, 200 here.
	_ = rest.WriteEnvelope(w, req, envelope.NewEnvelope(list))
}

// get answers the greeting of the id of the path. rest.DecodePath decodes
// the wildcards of the pattern, here {id}, into the struct: a value that
// is not a number fails with rest.ErrDecode, answered with a 400.
func (r *greetings) get(w http.ResponseWriter, req *http.Request) {
	var params struct {
		Id int `schema:"id"`
	}
	if err := rest.DecodePath(r.decoder, req, &params); err != nil {
		_ = rest.WriteEnvelope(w, req, envelope.NewEnvelope().WithNewError(http.StatusBadRequest, err))
		return
	}
	r.mu.Lock()
	text, ok := r.store[params.Id]
	r.mu.Unlock()
	if !ok {
		// An envelope holding errors is written as the problem of its
		// first error: the status, the message as "detail", the id of
		// the service and the endpoint as "id", the error id when set
		// (here 1, written "c:1"), and the context entries as members.
		_ = rest.WriteEnvelope(w, req, envelope.NewEnvelope().WithError(
			envelope.NewError(http.StatusNotFound, errUnknownGreeting,
				map[string]any{"greeting": params.Id}).WithErrorId(1)))
		return
	}
	_ = rest.WriteEnvelope(w, req, envelope.NewEnvelope(greeting{Id: params.Id, Text: text}))
}

// create adds the greeting of the JSON body. rest.DecodeJSON decodes the
// body, failing on a body that is not a single JSON value of the type.
// The response takes the status of the endpoint, 201.
func (r *greetings) create(w http.ResponseWriter, req *http.Request) {
	var body struct {
		Text string `json:"text"`
	}
	if err := rest.DecodeJSON(req, &body); err != nil {
		// rest.RequestBodyStatus answers 413 for a body over its limit,
		// such as the one of the bodylimit middleware, and 400 otherwise
		_ = rest.WriteEnvelope(w, req, envelope.NewEnvelope().WithNewError(rest.RequestBodyStatus(err), err))
		return
	}
	r.mu.Lock()
	id := len(r.store) + 1
	r.store[id] = body.Text
	r.mu.Unlock()
	w.Header().Set("Location", fmt.Sprintf("/greetings/%d", id))
	_ = rest.WriteEnvelope(w, req, envelope.NewEnvelope(greeting{Id: id, Text: body.Text}))
}

// configuration returns the configuration of the application, set path by
// path with the exported constants of the packages. It is the equivalent
// of the YAML:
//
//	flam:
//	  rest:
//	    service_id: 7
//	    servers:
//	      api:
//	        driver: flam.rest.servers.driver.standard
//	        address: 127.0.0.1:0
func configuration() container.Bag {
	bag := container.Bag{}
	for path, value := range map[string]any{
		// the id of the service, set on the endpoints of every server
		rest.ServiceIdConfigPath: serviceId,
		// one server, of id "api", created by the standard driver; the
		// port 0 lets the system pick a free one, read back with Address
		rest.ServerConfigPath + ".api": container.Bag{
			factory.ConfigFieldDriver:   standard.Driver,
			standard.ConfigFieldAddress: "127.0.0.1:0",
		},
	} {
		if err := bag.Set(path, value); err != nil {
			log.Fatal(err)
		}
	}
	return bag
}

func main() {
	// app.New registers the core bundles only (config, log, clock, ...):
	// the REST feature and the watchdog running its servers are opt-in.
	a := app.New(configuration())
	defer func() {
		if err := a.Close(); err != nil {
			log.Println("close:", err)
		}
	}()

	// The rest bundle provides the server, middleware and logger adaptor
	// factories; servers.NewBundle registers the standard server driver;
	// the watchdog bundle provides the kennel running the servers as
	// long running processes when the application runs.
	for _, b := range []flam.IBundle{rest.NewBundle(), servers.NewBundle(), watchdog.NewBundle()} {
		if err := a.RegisterBundle(b); err != nil {
			log.Fatal(err)
		}
	}

	// The endpoint register is provided in the rest.EndpointGroup group,
	// its decoder taken from the container.
	if err := a.Provide(func(decoder *schema.Decoder) flam.IRestEndpointRegister {
		return &greetings{decoder: decoder, store: map[int]string{1: "hello", 2: "hi", 3: "hey"}}
	}, dig.Group(rest.EndpointGroup)); err != nil {
		log.Fatal(err)
	}

	// Booting checks the application can start. The server is then taken
	// from its factory, which creates it once and holds it: the kennel
	// runs this very server. As the application is not safe for
	// concurrent use, everything the client needs is taken before Run.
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

	// The client runs alongside the application: once the server listens
	// it makes its requests, then closes the server. Closing the only
	// process of the kennel ends the run of the application.
	go func() {
		defer func() { _ = server.Close() }()
		base, err := waitListening(server)
		if err != nil {
			log.Println(err)
			return
		}
		fmt.Println("server listening on", base)
		call(http.MethodGet, base+"/greetings", "")
		call(http.MethodGet, base+"/greetings?prefix=he", "")
		call(http.MethodGet, base+"/greetings/2", "")
		fmt.Println("# an unknown greeting answers the problem of the error of the handler")
		call(http.MethodGet, base+"/greetings/9", "")
		fmt.Println("# a path value that is not a number fails to decode")
		call(http.MethodGet, base+"/greetings/abc", "")
		call(http.MethodPost, base+"/greetings", `{"text":"howdy"}`)
		fmt.Println("# a body that is not JSON fails to decode")
		call(http.MethodPost, base+"/greetings", `not json`)
		fmt.Println("# the router answers the unknown paths and methods with problems too")
		call(http.MethodGet, base+"/nowhere", "")
		call(http.MethodDelete, base+"/greetings", "")
		fmt.Println("closing the server")
	}()

	// Run runs the kennel, which runs the server until it is closed.
	if err := a.Run(); err != nil {
		log.Fatal(err)
	}
	fmt.Println("the application run ended")
}

// waitListening waits, for 5 seconds at most, until the server listens,
// returning its base URL. The server picks its port when it starts
// listening, Address returning the configured address until then.
func waitListening(server flam.IRestServer) (string, error) {
	for range 500 {
		if address := server.Address(); !strings.HasSuffix(address, ":0") {
			return "http://" + address, nil
		}
		time.Sleep(10 * time.Millisecond)
	}
	return "", errors.New("the server did not start listening")
}

// call sends the request of the method, URL and body, printing it with
// the status, the content type and the body of its response.
func call(method, url, body string) {
	req, err := http.NewRequest(method, url, strings.NewReader(body))
	if err != nil {
		log.Println(err)
		return
	}
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	fmt.Println(">", method, req.URL.RequestURI(), body)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		log.Println(err)
		return
	}
	defer func() { _ = resp.Body.Close() }()
	data, _ := io.ReadAll(resp.Body)
	fmt.Printf("< %d %s %s\n", resp.StatusCode, resp.Header.Get("Content-Type"), strings.TrimSpace(string(data)))
	if location := resp.Header.Get("Location"); location != "" {
		fmt.Println("  Location:", location)
	}
	if allow := resp.Header.Get("Allow"); allow != "" {
		fmt.Println("  Allow:", allow)
	}
}
