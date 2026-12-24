// Command headers shows the three middlewares working on the headers of
// the requests and responses, listed first among the middlewares of a
// server: requestid, giving every request an id, cors, implementing the
// Cross-Origin Resource Sharing protocol, and secure, setting the security
// headers of the responses.
//
// Run it from the root of the repository:
//
//	go run ./examples/rest/headers
//
// It needs no external service: the server listens on a free local port,
// the example sends it requests with chosen headers, printing the headers
// of each response, then closes the server.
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
	"github.com/cjdias/flam-in-go/pkg/flam/rest/middlewares/cors"
	"github.com/cjdias/flam-in-go/pkg/flam/rest/middlewares/requestid"
	"github.com/cjdias/flam-in-go/pkg/flam/rest/middlewares/secure"
	"github.com/cjdias/flam-in-go/pkg/flam/rest/servers"
	"github.com/cjdias/flam-in-go/pkg/flam/rest/servers/standard"
	"github.com/cjdias/flam-in-go/pkg/flam/watchdog"
)

// echo is the endpoint register of the "api" servers, answering the id of
// the request, as the handlers read it to correlate their own logs or the
// calls they make to other services.
type echo struct{}

// Group returns the group of the servers serving the endpoints.
func (echo) Group() string {
	return "api"
}

// Register registers the endpoints. The PUT endpoint is there for the
// preflight requests asking whether a page of another origin may call it.
func (echo) Register(router flam.IRestRouter) error {
	handler := http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		// rest.RequestIdOf reads the id the requestid middleware stored
		// in the context of the request
		id, _ := rest.RequestIdOf(req.Context())
		_ = rest.WriteEnvelope(w, req, envelope.NewEnvelope(map[string]any{"request_id": id}))
	})
	if err := router.Handle(flam.RestEndpoint{Id: 1, Pattern: "GET /echo"}, handler); err != nil {
		return err
	}
	return router.Handle(flam.RestEndpoint{Id: 2, Pattern: "PUT /echo"}, handler)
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
//	        middlewares: [requestid, cors, secure]
//	    middlewares:
//	      requestid: {driver: flam.rest.middlewares.driver.requestid, header: X-Correlation-Id}
//	      cors:
//	        driver: flam.rest.middlewares.driver.cors
//	        allowed_origins: [https://app.example.com]
//	        allowed_methods: [GET, PUT]
//	        exposed_headers: [X-Correlation-Id]
//	        allow_credentials: true
//	        max_age: 1h
//	      secure:
//	        driver: flam.rest.middlewares.driver.secure
//	        force_hsts: true
//	        content_security_policy: "default-src 'none'"
//
// A middleware id configured here replaces the one its driver bundle
// configures by default: the driver must be given again.
func configuration() container.Bag {
	bag := container.Bag{}
	for path, value := range map[string]any{
		rest.ServerConfigPath + ".api": container.Bag{
			factory.ConfigFieldDriver:   standard.Driver,
			standard.ConfigFieldAddress: "127.0.0.1:0",
			// the first middleware is the outermost: the request id is
			// set before cors and secure answer anything
			standard.ConfigFieldMiddlewares: []any{requestid.Id, cors.Id, secure.Id},
		},
		// the id is read from, and written to, X-Correlation-Id rather
		// than the default X-Request-Id
		rest.MiddlewareConfigPath + "." + requestid.Id: container.Bag{
			factory.ConfigFieldDriver:   requestid.Driver,
			requestid.ConfigFieldHeader: "X-Correlation-Id",
		},
		// a single origin may call the API, with credentials, and read
		// the id of the requests
		rest.MiddlewareConfigPath + "." + cors.Id: container.Bag{
			factory.ConfigFieldDriver:        cors.Driver,
			cors.ConfigFieldAllowedOrigins:   []any{"https://app.example.com"},
			cors.ConfigFieldAllowedMethods:   []any{"GET", "PUT"},
			cors.ConfigFieldExposedHeaders:   []any{"X-Correlation-Id"},
			cors.ConfigFieldAllowCredentials: true,
			cors.ConfigFieldMaxAge:           "1h",
		},
		// HSTS is only sent over TLS unless forced, as behind a proxy
		// ending TLS; a content security policy is added to the defaults
		rest.MiddlewareConfigPath + "." + secure.Id: container.Bag{
			factory.ConfigFieldDriver:               secure.Driver,
			secure.ConfigFieldForceHSTS:             true,
			secure.ConfigFieldContentSecurityPolicy: "default-src 'none'",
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
	if err := a.Provide(func() flam.IRestEndpointRegister { return echo{} }, dig.Group(rest.EndpointGroup)); err != nil {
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

		fmt.Println("## requestid")
		fmt.Println("# without id, the middleware generates one: 32 hexadecimal digits")
		call(http.MethodGet, base+"/echo", nil, "X-Correlation-Id")
		fmt.Println("# an id sent by the client, or a proxy, is kept")
		call(http.MethodGet, base+"/echo", map[string]string{"X-Correlation-Id": "trace-42"}, "X-Correlation-Id")
		fmt.Println("# an invalid id, which could inject anything in the logs, is replaced")
		call(http.MethodGet, base+"/echo", map[string]string{"X-Correlation-Id": "bad id; drop table"}, "X-Correlation-Id")

		fmt.Println("## cors")
		corsHeaders := []string{"Access-Control-Allow-Origin", "Access-Control-Allow-Credentials",
			"Access-Control-Expose-Headers", "Access-Control-Allow-Methods", "Access-Control-Allow-Headers",
			"Access-Control-Max-Age", "Vary"}
		fmt.Println("# a request of an allowed origin may be read by its page")
		call(http.MethodGet, base+"/echo", map[string]string{"Origin": "https://app.example.com"}, corsHeaders...)
		fmt.Println("# a request of another origin is served, but without the headers: the browser hides it")
		call(http.MethodGet, base+"/echo", map[string]string{"Origin": "https://evil.example.com"}, corsHeaders...)
		fmt.Println("# an allowed preflight request is answered by the middleware itself, with a 204")
		call(http.MethodOptions, base+"/echo", map[string]string{
			"Origin":                         "https://app.example.com",
			"Access-Control-Request-Method":  "PUT",
			"Access-Control-Request-Headers": "content-type",
		}, corsHeaders...)
		fmt.Println("# a preflight request of a method not allowed gets no allowing header")
		call(http.MethodOptions, base+"/echo", map[string]string{
			"Origin":                        "https://app.example.com",
			"Access-Control-Request-Method": "DELETE",
		}, corsHeaders...)

		fmt.Println("## secure")
		fmt.Println("# every response, the errors of the router included, holds the security headers")
		call(http.MethodGet, base+"/nowhere", nil, "X-Content-Type-Options", "X-Frame-Options",
			"Referrer-Policy", "Strict-Transport-Security", "Content-Security-Policy")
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

// call sends the request of the method, URL and headers, printing it with
// the status, the body and the listed headers of its response.
func call(method, url string, headers map[string]string, show ...string) {
	req, err := http.NewRequest(method, url, nil)
	if err != nil {
		log.Println(err)
		return
	}
	fmt.Println(">", method, req.URL.Path)
	for name, value := range headers {
		req.Header.Set(name, value)
		fmt.Printf("  %s: %s\n", name, value)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		log.Println(err)
		return
	}
	defer func() { _ = resp.Body.Close() }()
	data, _ := io.ReadAll(resp.Body)
	fmt.Printf("< %d %s\n", resp.StatusCode, strings.TrimSpace(string(data)))
	for _, name := range show {
		if values := resp.Header.Values(name); len(values) > 0 {
			fmt.Printf("  %s: %s\n", name, strings.Join(values, ", "))
		}
	}
}
