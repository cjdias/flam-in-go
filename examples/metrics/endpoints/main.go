// Command endpoints measures the requests of a REST API with the metrics
// middleware of flam, and serves the metrics to Prometheus on a server of
// their own: the "api" server lists the "metrics" middleware, and the
// "metrics" server serves GET /metrics, which the example scrapes, as
// Prometheus would.
//
// Run it from the root of the repository:
//
//	go run ./examples/metrics/endpoints
//
// It needs no external service: both servers listen on free local ports,
// the example calls them itself, then closes the kennel, which stops them
// and ends the run of the application.
package main

import (
	"bufio"
	"fmt"
	"log"
	"net"
	"net/http"
	"strings"
	"time"

	"go.uber.org/dig"

	"github.com/cjdias/flam-in-go/pkg/flam"
	"github.com/cjdias/flam-in-go/pkg/flam/app"
	"github.com/cjdias/flam-in-go/pkg/flam/container"
	"github.com/cjdias/flam-in-go/pkg/flam/envelope"
	"github.com/cjdias/flam-in-go/pkg/flam/factory"
	"github.com/cjdias/flam-in-go/pkg/flam/metrics"
	"github.com/cjdias/flam-in-go/pkg/flam/metrics/endpoints"
	"github.com/cjdias/flam-in-go/pkg/flam/metrics/middleware"
	"github.com/cjdias/flam-in-go/pkg/flam/rest"
	"github.com/cjdias/flam-in-go/pkg/flam/rest/servers"
	"github.com/cjdias/flam-in-go/pkg/flam/rest/servers/standard"
	"github.com/cjdias/flam-in-go/pkg/flam/watchdog"
)

// items registers the endpoints of the "api" servers: an
// flam.IRestEndpointRegister provided in the rest.EndpointGroup group.
type items struct{}

// Group returns the group of the servers serving the endpoints.
func (items) Group() string { return "api" }

// Register registers the endpoints on the router of a server. The id and
// the pattern of an endpoint label its metrics, never the path of the
// request, so that /items/1 and /items/2 are one series.
func (items) Register(router flam.IRestRouter) error {
	return router.Handle(
		flam.RestEndpoint{Id: 1, Pattern: "GET /items/{id}"},
		http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
			_ = rest.WriteEnvelope(w, req, envelope.NewEnvelope(map[string]string{"id": req.PathValue("id")}))
		}))
}

// httpClient is the client calling the servers of the example. It keeps
// no idle connection: a connection the transport opened but left unused
// would delay the shutdown of the server by up to 5 seconds, as
// http.Server.Shutdown waits that long for a new connection to send its
// request.
var httpClient = &http.Client{Transport: &http.Transport{DisableKeepAlives: true}}

func main() {
	if err := run(); err != nil {
		log.Fatal(err)
	}
}

// run holds the body of the example, so that its deferred calls run
// before the program exits.
func run() error {
	apiAddress, err := freeAddress()
	if err != nil {
		return err
	}
	metricsAddress, err := freeAddress()
	if err != nil {
		return err
	}

	a := app.New(configuration(apiAddress, metricsAddress))
	defer func() {
		if err := a.Close(); err != nil {
			log.Println("close:", err)
		}
	}()
	for _, b := range []flam.IBundle{
		rest.NewBundle(), servers.NewBundle(), watchdog.NewBundle(),
		// The registry, then the middleware driver measuring the
		// requests on it, and the endpoint serving it to the scrapes.
		metrics.NewBundle(), middleware.NewBundle(), endpoints.NewBundle(),
	} {
		if err := a.RegisterBundle(b); err != nil {
			return err
		}
	}
	if err := a.Provide(func() flam.IRestEndpointRegister { return items{} },
		dig.Group(rest.EndpointGroup)); err != nil {
		return err
	}

	if err := a.Boot(); err != nil {
		return err
	}
	var kennel flam.IKennel
	if err := a.Invoke(func(k flam.IKennel) { kennel = k }); err != nil {
		return err
	}

	done := make(chan error, 1)
	go func() {
		defer func() { _ = kennel.Close() }()
		done <- traffic("http://"+apiAddress, "http://"+metricsAddress)
	}()

	fmt.Printf("1. running the \"api\" server on %s and the \"metrics\" server on %s\n", apiAddress, metricsAddress)
	if err := a.Run(); err != nil {
		return err
	}
	fmt.Println("4. the kennel closed, so the run returned")
	return <-done
}

// traffic sends requests to the API, then scrapes the metrics.
func traffic(api, metricsServer string) error {
	if err := waitFor(metricsServer + "/metrics"); err != nil {
		return err
	}

	// Three requests of the endpoint, of different paths, and one of a
	// path matching no endpoint, measured under endpoint 0 and an empty
	// pattern.
	fmt.Println("2. calling the API")
	for _, path := range []string{"/items/1", "/items/2", "/items/3", "/nowhere"} {
		resp, err := httpClient.Get(api + path)
		if err != nil {
			return err
		}
		_ = resp.Body.Close()
		fmt.Printf("   GET %s -> %d\n", path, resp.StatusCode)
	}

	// The scrape answers the text format of Prometheus. Only the series
	// of the middleware are printed: the counter, the in-flight gauge,
	// and the count and sum of the histogram, leaving out its buckets.
	// The go_* and process_* metrics of the registry are there too.
	fmt.Println("3. scraping /metrics")
	resp, err := httpClient.Get(metricsServer + "/metrics")
	if err != nil {
		return err
	}
	defer func() { _ = resp.Body.Close() }()
	prefix := "flam_" + middleware.Subsystem + "_"
	scanner := bufio.NewScanner(resp.Body)
	for scanner.Scan() {
		line := scanner.Text()
		if strings.HasPrefix(line, prefix) && !strings.Contains(line, "_bucket{") {
			fmt.Println("  ", line)
		}
	}
	return scanner.Err()
}

// configuration returns the configuration of the example. In YAML:
//
//	flam:
//	  rest:
//	    service_id: 7
//	    servers:
//	      api: {driver: flam.rest.servers.driver.standard, address: <api>, middlewares: [metrics]}
//	      metrics: {driver: flam.rest.servers.driver.standard, address: <metrics>}
//	    middlewares:
//	      metrics: {driver: flam.rest.middlewares.driver.metrics, buckets: [0.01, 0.1, 1]}
//	  metrics:
//	    collectors:
//	      process: false
//	    endpoints:
//	      group: metrics
//	      path: /metrics
func configuration(apiAddress, metricsAddress string) flam.IBag {
	values := container.Bag{}
	for path, value := range map[string]any{
		// The id of the service labels the metrics too, telling apart
		// the services scraped by the same Prometheus.
		rest.ServiceIdConfigPath: 7,
		// The API server lists the middleware by its id: the middleware
		// bundle configures one of id "metrics", of namespace "flam".
		rest.ServerConfigPath + ".api": container.Bag{
			factory.ConfigFieldDriver:       standard.Driver,
			standard.ConfigFieldAddress:     apiAddress,
			standard.ConfigFieldMiddlewares: []any{middleware.Id},
		},
		// The fields of the middleware: its buckets, in seconds, here
		// fewer than the default ones, and whether the code label holds
		// the class of the status, such as "4xx", fewer series again.
		rest.MiddlewareConfigPath + "." + middleware.Id + "." + middleware.ConfigFieldBuckets:   []any{0.01, 0.1, 1},
		rest.MiddlewareConfigPath + "." + middleware.Id + "." + middleware.ConfigFieldCodeClass: false,
		// The server of id "metrics" serves the endpoints of the
		// "metrics" group, so the /metrics endpoint, on a port that
		// need not be exposed to the clients.
		rest.ServerConfigPath + ".metrics": container.Bag{
			factory.ConfigFieldDriver:   standard.Driver,
			standard.ConfigFieldAddress: metricsAddress,
		},
		metrics.ProcessCollectorConfigPath: false,
		endpoints.GroupConfigPath:          "metrics",
		endpoints.PathConfigPath:           "/metrics",
	} {
		if err := values.Set(path, value); err != nil {
			log.Fatal(err)
		}
	}
	return values
}

// waitFor polls the URL until it answers, for 5 seconds at most.
func waitFor(url string) error {
	deadline := time.Now().Add(5 * time.Second)
	for {
		resp, err := httpClient.Get(url)
		if err == nil {
			_ = resp.Body.Close()
			return nil
		}
		if time.Now().After(deadline) {
			return fmt.Errorf("server not answering: %w", err)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

// freeAddress returns a local address on a port free at the time of the
// call, picked by the system.
func freeAddress() (string, error) {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return "", err
	}
	defer func() { _ = l.Close() }()
	return l.Addr().String(), nil
}
