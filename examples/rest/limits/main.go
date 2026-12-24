// Command limits shows the two middlewares bounding what a request may
// cost the server: bodylimit, capping the size of the request bodies, and
// timeout, answering a 503 when a handler runs too long, the handler
// being told to stop by the context of its request.
//
// Run it from the root of the repository:
//
//	go run ./examples/rest/limits
//
// It needs no external service: the server listens on a free local port,
// the example sends it small and large bodies, and fast and slow
// requests, printing the responses, then closes the server.
package main

import (
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"strings"
	"time"

	"github.com/gorilla/schema"
	"go.uber.org/dig"

	"github.com/cjdias/flam-in-go/pkg/flam"
	"github.com/cjdias/flam-in-go/pkg/flam/app"
	"github.com/cjdias/flam-in-go/pkg/flam/container"
	"github.com/cjdias/flam-in-go/pkg/flam/envelope"
	"github.com/cjdias/flam-in-go/pkg/flam/factory"
	"github.com/cjdias/flam-in-go/pkg/flam/rest"
	"github.com/cjdias/flam-in-go/pkg/flam/rest/middlewares"
	"github.com/cjdias/flam-in-go/pkg/flam/rest/middlewares/bodylimit"
	"github.com/cjdias/flam-in-go/pkg/flam/rest/middlewares/timeout"
	"github.com/cjdias/flam-in-go/pkg/flam/rest/servers"
	"github.com/cjdias/flam-in-go/pkg/flam/rest/servers/standard"
	"github.com/cjdias/flam-in-go/pkg/flam/watchdog"
)

// work is the endpoint register of the "api" group.
type work struct {
	decoder *schema.Decoder
}

// Group returns the group of the servers serving the endpoints.
func (work) Group() string {
	return "api"
}

// Register registers the endpoints. The streaming one is marked
// Streaming, so that the timeout middleware passes its requests through,
// unbounded and unbuffered.
func (r work) Register(router flam.IRestRouter) error {
	if err := router.Handle(flam.RestEndpoint{Id: 1, Pattern: "POST /notes"}, http.HandlerFunc(r.note)); err != nil {
		return err
	}
	if err := router.Handle(flam.RestEndpoint{Id: 2, Pattern: "GET /work"}, http.HandlerFunc(r.work)); err != nil {
		return err
	}
	return router.Handle(flam.RestEndpoint{Id: 3, Pattern: "GET /stream", Streaming: true}, http.HandlerFunc(r.work))
}

// note decodes the JSON body: a body over the limit fails to be read with
// an *http.MaxBytesError, for which rest.RequestBodyStatus answers 413.
func (work) note(w http.ResponseWriter, req *http.Request) {
	var body struct {
		Text string `json:"text"`
	}
	if err := rest.DecodeJSON(req, &body); err != nil {
		_ = rest.WriteEnvelope(w, req, envelope.NewEnvelope().WithNewError(rest.RequestBodyStatus(err), err))
		return
	}
	_ = rest.WriteEnvelope(w, req, envelope.NewEnvelope(map[string]any{"length": len(body.Text)}))
}

// work works for the duration of the "for" query parameter, unless the
// context of the request is done before, as when the timeout passes: a
// handler should always stop then, as nobody awaits its response.
func (r work) work(w http.ResponseWriter, req *http.Request) {
	// The decoder of rest.NewDecoder reads a time.Duration from its text,
	// such as "50ms", or from a whole number of nanoseconds.
	var query struct {
		For time.Duration `schema:"for"`
	}
	if err := rest.DecodeQuery(r.decoder, req, &query); err != nil {
		_ = rest.WriteEnvelope(w, req, envelope.NewEnvelope().WithNewError(http.StatusBadRequest, err))
		return
	}
	select {
	case <-time.After(query.For):
		_ = rest.WriteEnvelope(w, req, envelope.NewEnvelope("done in "+query.For.String()))
	case <-req.Context().Done():
		fmt.Println("  (the handler stops: its context is done)")
	}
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
//	        middlewares: [bodylimit, timeout]
//	    middlewares:
//	      bodylimit: {driver: flam.rest.middlewares.driver.bodylimit, max_bytes: 64}
//	      timeout: {driver: flam.rest.middlewares.driver.timeout, timeout: 200ms}
func configuration() container.Bag {
	bag := container.Bag{}
	for path, value := range map[string]any{
		rest.ServerConfigPath + ".api": container.Bag{
			factory.ConfigFieldDriver:   standard.Driver,
			standard.ConfigFieldAddress: "127.0.0.1:0",
			// timeout last, so that it bounds the handler only
			standard.ConfigFieldMiddlewares: []any{bodylimit.Id, timeout.Id},
		},
		rest.MiddlewareConfigPath + "." + bodylimit.Id: container.Bag{
			factory.ConfigFieldDriver:     bodylimit.Driver,
			bodylimit.ConfigFieldMaxBytes: 64,
		},
		rest.MiddlewareConfigPath + "." + timeout.Id: container.Bag{
			factory.ConfigFieldDriver:  timeout.Driver,
			timeout.ConfigFieldTimeout: "200ms",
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
	if err := a.Provide(func(decoder *schema.Decoder) flam.IRestEndpointRegister {
		return work{decoder: decoder}
	}, dig.Group(rest.EndpointGroup)); err != nil {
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
		long := `{"text":"` + strings.Repeat("x", 100) + `"}`

		fmt.Println("## bodylimit, of 64 bytes")
		fmt.Println("# a small body is served")
		call(http.MethodPost, base+"/notes", strings.NewReader(`{"text":"hello"}`))
		fmt.Println("# a body announced longer than the limit is answered by the middleware at once")
		call(http.MethodPost, base+"/notes", strings.NewReader(long))
		fmt.Println("# a chunked body, of unknown length, fails once read past the limit")
		call(http.MethodPost, base+"/notes", io.MultiReader(strings.NewReader(long)))

		fmt.Println("## timeout, of 200ms")
		fmt.Println("# a handler ending in time is answered")
		call(http.MethodGet, base+"/work?for=50ms", nil)
		fmt.Println("# a handler running too long: 503, while it is told to stop")
		call(http.MethodGet, base+"/work?for=5s", nil)
		fmt.Println("# a streaming endpoint is not bounded by the timeout")
		call(http.MethodGet, base+"/stream?for=400ms", nil)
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

// call sends the request of the method, URL and body, printing it with
// the status, the duration and the body of its response. A body that is
// neither a *strings.Reader nor nil is sent chunked, as its length is
// unknown.
func call(method, url string, body io.Reader) {
	req, err := http.NewRequest(method, url, body)
	if err != nil {
		log.Println(err)
		return
	}
	switch {
	case req.ContentLength > 0:
		fmt.Printf("> %s %s (Content-Length: %d)\n", method, req.URL.RequestURI(), req.ContentLength)
	case body != nil:
		fmt.Printf("> %s %s (chunked)\n", method, req.URL.RequestURI())
	default:
		fmt.Printf("> %s %s\n", method, req.URL.RequestURI())
	}
	start := time.Now()
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		log.Println(err)
		return
	}
	defer func() { _ = resp.Body.Close() }()
	data, _ := io.ReadAll(resp.Body)
	fmt.Printf("< %d after %s %s\n", resp.StatusCode, time.Since(start).Round(50*time.Millisecond),
		strings.TrimSpace(string(data)))
}
