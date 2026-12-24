// Command shutdown shows the graceful shutdown of a REST server run by
// the watchdog: on an interrupt or a SIGTERM signal, the kennel first
// drains for its drain delay, reporting IsDraining so that a readiness
// probe fails and the load balancers stop sending requests, while the
// server keeps serving; it then closes the server, which stops accepting
// connections and lets the requests under way end within its shutdown
// timeout, and the run of the application returns.
//
// Run it from the root of the repository:
//
//	go run ./examples/rest/shutdown
//
// It needs no external service: the server listens on a free local port,
// the example starts a slow request, sends the interrupt signal to its
// own process, as Kubernetes sends SIGTERM to a pod, sends another request
// during the drain, and prints when each step happens, then the log
// entries of the watchdog and of the server.
package main

import (
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"strings"
	"sync"
	"time"

	"go.uber.org/dig"

	"github.com/cjdias/flam-in-go/pkg/flam"
	"github.com/cjdias/flam-in-go/pkg/flam/app"
	"github.com/cjdias/flam-in-go/pkg/flam/container"
	"github.com/cjdias/flam-in-go/pkg/flam/envelope"
	"github.com/cjdias/flam-in-go/pkg/flam/factory"
	flamlog "github.com/cjdias/flam-in-go/pkg/flam/log"
	"github.com/cjdias/flam-in-go/pkg/flam/log/streams/console"
	"github.com/cjdias/flam-in-go/pkg/flam/rest"
	"github.com/cjdias/flam-in-go/pkg/flam/rest/loggers"
	"github.com/cjdias/flam-in-go/pkg/flam/rest/servers"
	"github.com/cjdias/flam-in-go/pkg/flam/rest/servers/standard"
	"github.com/cjdias/flam-in-go/pkg/flam/watchdog"
	watchdogloggers "github.com/cjdias/flam-in-go/pkg/flam/watchdog/loggers"
)

// start is the time the program started, the origin of the times it
// prints.
var start = time.Now()

// step prints the message with the time elapsed since the start.
func step(format string, args ...any) {
	fmt.Printf("[%6s] %s\n", time.Since(start).Round(10*time.Millisecond), fmt.Sprintf(format, args...))
}

// jobs is the endpoint register of the "api" group: a slow endpoint,
// whose request is under way when the shutdown starts, and a fast one.
type jobs struct{}

// Group returns the group of the servers serving the endpoints.
func (jobs) Group() string {
	return "api"
}

// Register registers the endpoints.
func (jobs) Register(router flam.IRestRouter) error {
	if err := router.Handle(flam.RestEndpoint{Id: 1, Pattern: "POST /slow"},
		http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
			// a request under way keeps its context during the shutdown,
			// unlike the event streams, which end with the shutdown
			// context of the server, read by rest.ShutdownOf
			time.Sleep(time.Second)
			_ = rest.WriteEnvelope(w, req, envelope.NewEnvelope("slow job done"))
		})); err != nil {
		return err
	}
	return router.Handle(flam.RestEndpoint{Id: 2, Pattern: "GET /fast"},
		http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
			_ = rest.WriteEnvelope(w, req, envelope.NewEnvelope("fast"))
		}))
}

// configuration returns the configuration of the application, the
// equivalent of the YAML:
//
//	flam:
//	  log:
//	    streams:
//	      console: {driver: flam.log.streams.driver.console, channels: ["*"]}
//	    flusher: {period: 0s}
//	  watchdog:
//	    drain_delay: 500ms
//	  rest:
//	    servers:
//	      api:
//	        driver: flam.rest.servers.driver.standard
//	        address: 127.0.0.1:0
//	        shutdown_timeout: 5s
func configuration() container.Bag {
	bag := container.Bag{}
	for path, value := range map[string]any{
		// the entries of every channel, written by the default serializer
		flamlog.StreamConfigPath + ".console": container.Bag{
			factory.ConfigFieldDriver:   console.Driver,
			console.ConfigFieldChannels: []any{flamlog.AllChannels},
		},
		// no periodic flush: the entries are printed at the end
		flamlog.FlusherPeriodConfigPath: "0s",
		// on a signal, the kennel drains for 500ms before closing the
		// processes; in Kubernetes, a few seconds, so that the endpoints
		// of the pod are removed from the load balancers meanwhile
		watchdog.DrainDelayConfigPath: "500ms",
		// the requests under way get 5 seconds to end once the server
		// shuts down, after which their connections are closed
		rest.ServerConfigPath + ".api": container.Bag{
			factory.ConfigFieldDriver:           standard.Driver,
			standard.ConfigFieldAddress:         "127.0.0.1:0",
			standard.ConfigFieldShutdownTimeout: "5s",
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
	// The logger adaptor bundles of the REST servers and of the watchdog
	// report the lifecycle of the server twice: once as a REST server,
	// listening and shutting down, and once as a process of the kennel,
	// started and done. Configure the process with an empty logger, at
	// watchdog.ProcessConfigPath, to report it once.
	for _, b := range []flam.IBundle{
		rest.NewBundle(), servers.NewBundle(), loggers.NewBundle(),
		watchdog.NewBundle(), watchdogloggers.NewBundle(),
	} {
		if err := a.RegisterBundle(b); err != nil {
			log.Fatal(err)
		}
	}
	if err := a.Provide(func() flam.IRestEndpointRegister { return jobs{} }, dig.Group(rest.EndpointGroup)); err != nil {
		log.Fatal(err)
	}

	if err := a.Boot(); err != nil {
		log.Fatal(err)
	}
	var server flam.IRestServer
	var kennel flam.IKennel
	var logger flam.ILogger
	if err := a.Invoke(func(f flam.IRestServerFactory, k flam.IKennel, l flam.ILogger) (err error) {
		kennel, logger = k, l
		server, err = f.Get("api")
		return err
	}); err != nil {
		log.Fatal(err)
	}

	var wg sync.WaitGroup
	defer wg.Wait()
	wg.Go(func() {
		base, err := waitListening(server)
		if err != nil {
			log.Println(err)
			_ = server.Close()
			return
		}
		step("the server listens; draining: %v", kennel.IsDraining())

		var slow sync.WaitGroup
		slow.Go(func() {
			step("> POST /slow, a request of a second")
			call(http.MethodPost, base+"/slow")
		})
		time.Sleep(100 * time.Millisecond) // lets the slow request reach the handler

		// the signal Kubernetes sends to a pod it stops; the kennel
		// listens to it while it runs, the default of
		// watchdog.SignalsConfigPath
		step("sending the interrupt signal to the process")
		process, err := os.FindProcess(os.Getpid())
		if err == nil {
			err = process.Signal(os.Interrupt)
		}
		if err != nil {
			// on a system without interrupt signals, closing the server
			// is the other way to end the run
			step("cannot send the signal (%v): closing the server", err)
			_ = server.Close()
		}
		for range 100 {
			if kennel.IsDraining() {
				break
			}
			time.Sleep(time.Millisecond)
		}
		step("draining: %v; the server still serves the requests sent meanwhile", kennel.IsDraining())
		step("> GET /fast")
		call(http.MethodGet, base+"/fast")

		// once drained, the kennel closes the server, which stops
		// accepting connections at once, while the slow request goes on
		served := 0
		for range 100 {
			resp, err := http.Get(base + "/fast")
			if err != nil {
				step("%d more requests were served during the drain; then the server refused them: %v", served, err)
				break
			}
			_ = resp.Body.Close()
			served++
			time.Sleep(20 * time.Millisecond)
		}
		slow.Wait()
	})

	if err := a.Run(); err != nil {
		log.Fatal(err)
	}
	step("the application run ended, once the slow request was answered")
	wg.Wait()
	fmt.Println("# the log entries of the server and of the watchdog:")
	if err := logger.Flush(); err != nil {
		log.Println(err)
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

// call sends the request of the method and URL, printing the status and
// the body of its response, or its error.
func call(method, url string) {
	req, err := http.NewRequest(method, url, nil)
	if err != nil {
		log.Println(err)
		return
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		step("< %s %s failed: %v", method, req.URL.Path, err)
		return
	}
	defer func() { _ = resp.Body.Close() }()
	data, _ := io.ReadAll(resp.Body)
	step("< %s %s: %d %s", method, req.URL.Path, resp.StatusCode, strings.TrimSpace(string(data)))
}
