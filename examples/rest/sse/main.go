// Command sse shows a streaming endpoint sending Server-Sent Events: the
// endpoint is marked Streaming, so that the middlewares buffering the
// responses, such as timeout, compress and etag, pass it through, and its
// handler writes the events with a rest.EventStream, which ends once the
// client goes away or the server starts shutting down, so that an open
// stream never holds the shutdown of the server.
//
// Run it from the root of the repository:
//
//	go run ./examples/rest/sse
//
// It needs no external service: the server listens on a free local port,
// the example subscribes to the stream, printing the lines it receives,
// then closes the server while the stream is still open, and prints how
// long the shutdown took.
package main

import (
	"bufio"
	"errors"
	"fmt"
	"log"
	"net/http"
	"strings"
	"time"

	"go.uber.org/dig"

	"github.com/cjdias/flam-in-go/pkg/flam"
	"github.com/cjdias/flam-in-go/pkg/flam/app"
	"github.com/cjdias/flam-in-go/pkg/flam/container"
	"github.com/cjdias/flam-in-go/pkg/flam/factory"
	"github.com/cjdias/flam-in-go/pkg/flam/rest"
	"github.com/cjdias/flam-in-go/pkg/flam/rest/middlewares"
	"github.com/cjdias/flam-in-go/pkg/flam/rest/middlewares/compress"
	"github.com/cjdias/flam-in-go/pkg/flam/rest/middlewares/etag"
	"github.com/cjdias/flam-in-go/pkg/flam/rest/middlewares/requestid"
	"github.com/cjdias/flam-in-go/pkg/flam/rest/middlewares/timeout"
	"github.com/cjdias/flam-in-go/pkg/flam/rest/servers"
	"github.com/cjdias/flam-in-go/pkg/flam/rest/servers/standard"
	"github.com/cjdias/flam-in-go/pkg/flam/watchdog"
)

// tick is the data of the events of the stream.
type tick struct {
	Count int    `json:"count"`
	At    string `json:"at"`
}

// clock is the endpoint register of the "api" group, streaming a tick
// every 100ms.
type clock struct{}

// Group returns the group of the servers serving the endpoints.
func (clock) Group() string {
	return "api"
}

// Register registers the streaming endpoint. Streaming tells the
// middlewares buffering the responses to pass its requests through, and
// documents its response as text/event-stream in an OpenAPI document.
func (clock) Register(router flam.IRestRouter) error {
	return router.Handle(flam.RestEndpoint{Id: 1, Pattern: "GET /ticks", Streaming: true},
		http.HandlerFunc(stream))
}

// stream streams the ticks until the stream is done.
func stream(w http.ResponseWriter, req *http.Request) {
	// NewEventStream writes the 200 status and the headers of an event
	// stream, keeping the proxies from caching or buffering it, and
	// flushes them.
	s, err := rest.NewEventStream(w, req)
	if err != nil {
		return
	}
	// a client losing the connection reconnects after 2 seconds
	_ = s.Retry(2 * time.Second)
	// a comment every 250ms keeps the idle connection from being closed
	// by a proxy; the function returned stops the heartbeat, waiting for
	// its goroutine, so that nothing is written once the handler returns
	defer s.Heartbeat(250 * time.Millisecond)()

	ticker := time.NewTicker(100 * time.Millisecond)
	defer ticker.Stop()
	for count := 1; ; count++ {
		select {
		case <-s.Done():
			// the client went away, or the server started shutting down
			fmt.Println("  (the handler returns: its stream is done)")
			return
		case now := <-ticker.C:
			// the event of the name "tick" and the id of the count, its
			// data the JSON of the tick; a reconnecting client sends the
			// id of the last event it got in its Last-Event-ID header
			if err := s.SendJSON("tick", fmt.Sprint(count), tick{Count: count, At: now.Format("15:04:05.000")}); err != nil {
				return
			}
		}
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
//	        middlewares: [requestid, etag, compress, timeout]
//	    middlewares:
//	      timeout: {driver: flam.rest.middlewares.driver.timeout, timeout: 200ms}
func configuration() container.Bag {
	bag := container.Bag{}
	for path, value := range map[string]any{
		rest.ServerConfigPath + ".api": container.Bag{
			factory.ConfigFieldDriver:   standard.Driver,
			standard.ConfigFieldAddress: "127.0.0.1:0",
			// the buffering middlewares pass the streaming endpoint
			// through: the stream outlives the 200ms of the timeout, and
			// is neither compressed nor tagged
			standard.ConfigFieldMiddlewares: []any{requestid.Id, etag.Id, compress.Id, timeout.Id},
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
	if err := a.Provide(func() flam.IRestEndpointRegister { return clock{} }, dig.Group(rest.EndpointGroup)); err != nil {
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
		base, err := waitListening(server)
		if err != nil {
			log.Println(err)
			_ = server.Close()
			return
		}
		req, _ := http.NewRequest(http.MethodGet, base+"/ticks", nil)
		req.Header.Set("Accept", "text/event-stream")
		req.Header.Set("Accept-Encoding", "gzip")
		fmt.Println("> GET /ticks")
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			log.Println(err)
			_ = server.Close()
			return
		}
		defer func() { _ = resp.Body.Close() }()
		fmt.Printf("< %d, Content-Type: %s, Cache-Control: %s, Content-Encoding: %q\n", resp.StatusCode,
			resp.Header.Get("Content-Type"), resp.Header.Get("Cache-Control"), resp.Header.Get("Content-Encoding"))

		// The events are separated by empty lines; each line is printed
		// as it arrives. After 5 ticks, the server is closed while the
		// stream is open.
		lines := bufio.NewScanner(resp.Body)
		ticks := 0
		for lines.Scan() {
			line := lines.Text()
			fmt.Printf("  | %s\n", line)
			if strings.HasPrefix(line, "event: tick") {
				ticks++
			}
			if ticks == 5 && line == "" {
				break
			}
		}
		fmt.Println("# closing the server while the stream is open")
		start := time.Now()
		_ = server.Close()
		fmt.Printf("# the server shut down in %s, rather than waiting for its shutdown timeout\n",
			time.Since(start).Round(10*time.Millisecond))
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
