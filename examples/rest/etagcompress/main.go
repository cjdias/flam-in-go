// Command etagcompress shows the two middlewares buffering the responses:
// etag, tagging the responses with an entity tag and answering the
// conditional requests whose tag matches with a 304, and compress,
// compressing the responses with gzip or deflate, as the client accepts.
//
// Run it from the root of the repository:
//
//	go run ./examples/rest/etagcompress
//
// It needs no external service: the server listens on a free local port,
// the example sends it requests with and without Accept-Encoding and
// If-None-Match, printing the size and headers of each response, then
// closes the server.
package main

import (
	"compress/gzip"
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
	"github.com/cjdias/flam-in-go/pkg/flam/rest/middlewares/compress"
	"github.com/cjdias/flam-in-go/pkg/flam/rest/middlewares/etag"
	"github.com/cjdias/flam-in-go/pkg/flam/rest/servers"
	"github.com/cjdias/flam-in-go/pkg/flam/rest/servers/standard"
	"github.com/cjdias/flam-in-go/pkg/flam/watchdog"
)

// catalog is the endpoint register of the "api" servers: a large
// response, worth compressing, and a small one, which is not.
type catalog struct{}

// Group returns the group of the servers serving the endpoints.
func (catalog) Group() string {
	return "api"
}

// Register registers the endpoints.
func (catalog) Register(router flam.IRestRouter) error {
	products := make([]map[string]any, 50)
	for i := range products {
		products[i] = map[string]any{"id": i + 1, "name": fmt.Sprintf("product %d", i+1), "price": 9.99}
	}
	if err := router.Handle(flam.RestEndpoint{Id: 1, Pattern: "GET /products"},
		http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
			_ = rest.WriteEnvelope(w, req, envelope.NewEnvelope(products))
		})); err != nil {
		return err
	}
	return router.Handle(flam.RestEndpoint{Id: 2, Pattern: "GET /ping"},
		http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
			_ = rest.WriteEnvelope(w, req, envelope.NewEnvelope("pong"))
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
//	        middlewares: [etag, compress]
//	    middlewares:
//	      etag: {driver: flam.rest.middlewares.driver.etag, strong: true}
//	      compress: {driver: flam.rest.middlewares.driver.compress, min_size: 512}
func configuration() container.Bag {
	bag := container.Bag{}
	for path, value := range map[string]any{
		rest.ServerConfigPath + ".api": container.Bag{
			factory.ConfigFieldDriver:   standard.Driver,
			standard.ConfigFieldAddress: "127.0.0.1:0",
			// etag before compress: etag sees, and tags, the compressed
			// body, so that the compressed and uncompressed responses get
			// different tags, as strong tags require
			standard.ConfigFieldMiddlewares: []any{etag.Id, compress.Id},
		},
		// strong tags, fitting this order; the default weak tags fit
		// either order
		rest.MiddlewareConfigPath + "." + etag.Id: container.Bag{
			factory.ConfigFieldDriver: etag.Driver,
			etag.ConfigFieldStrong:    true,
		},
		// the bodies under 512 bytes are sent as they are, as
		// compressing them saves too little
		rest.MiddlewareConfigPath + "." + compress.Id: container.Bag{
			factory.ConfigFieldDriver:   compress.Driver,
			compress.ConfigFieldMinSize: 512,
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
	if err := a.Provide(func() flam.IRestEndpointRegister { return catalog{} }, dig.Group(rest.EndpointGroup)); err != nil {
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
		fmt.Println("# without Accept-Encoding: the body is sent as it is, tagged")
		plainTag := call(base+"/products", map[string]string{})
		fmt.Println("# accepting gzip: the body is compressed, and its tag differs")
		gzipTag := call(base+"/products", map[string]string{"Accept-Encoding": "gzip, deflate;q=0.5"})
		fmt.Println("# a conditional request holding the tag of the client's copy: 304, without body")
		call(base+"/products", map[string]string{"Accept-Encoding": "gzip", "If-None-Match": gzipTag})
		fmt.Println("# the tag of the uncompressed representation does not match the gzip one: the full body is sent")
		call(base+"/products", map[string]string{"Accept-Encoding": "gzip", "If-None-Match": plainTag})
		fmt.Println("# deflate is used when the client prefers it")
		call(base+"/products", map[string]string{"Accept-Encoding": "deflate, gzip;q=0.1"})
		fmt.Println("# a small body is not compressed, whatever the client accepts")
		call(base+"/ping", map[string]string{"Accept-Encoding": "gzip"})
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

// client is an HTTP client that does not ask for compressed responses, nor
// decompresses them, as the default client does, so that the example
// shows them as the server sends them.
var client = &http.Client{Transport: &http.Transport{DisableCompression: true}}

// call sends a GET request of the URL and headers, printing the status,
// the headers of the middlewares and the size of the body of its
// response, decompressing a gzip body to show its start. It returns the
// ETag of the response.
func call(url string, headers map[string]string) string {
	req, err := http.NewRequest(http.MethodGet, url, nil)
	if err != nil {
		log.Println(err)
		return ""
	}
	fmt.Println("> GET", req.URL.Path)
	for name, value := range headers {
		req.Header.Set(name, value)
		fmt.Printf("  %s: %s\n", name, value)
	}
	resp, err := client.Do(req)
	if err != nil {
		log.Println(err)
		return ""
	}
	defer func() { _ = resp.Body.Close() }()
	data, _ := io.ReadAll(resp.Body)
	fmt.Printf("< %d, %d bytes\n", resp.StatusCode, len(data))
	for _, name := range []string{"Content-Encoding", "ETag", "Vary"} {
		if value := resp.Header.Get(name); value != "" {
			fmt.Printf("  %s: %s\n", name, value)
		}
	}
	text := string(data)
	if resp.Header.Get("Content-Encoding") == compress.EncodingGzip {
		if reader, err := gzip.NewReader(strings.NewReader(text)); err == nil {
			decoded, _ := io.ReadAll(reader)
			text = string(decoded)
			fmt.Printf("  decompressed: %d bytes\n", len(decoded))
		}
	}
	if resp.Header.Get("Content-Encoding") == "" && len(text) > 0 {
		if len(text) > 60 {
			text = text[:60] + "..."
		}
		fmt.Println("  body:", text)
	}
	return resp.Header.Get("ETag")
}
