// Command shutdown shows the graceful shutdown of the watchdog feature of
// flam, as Kubernetes expects it: on a SIGTERM (or an interrupt), the
// kennel first drains for the configured drain_delay, its IsDraining
// method reporting true so that the readiness probe of the application
// fails and the load balancers stop sending requests, while the servers
// keep serving the requests still coming. The kennel then closes, ending
// the processes, and the run of the application returns.
//
// The example runs an HTTP server as a process of the kennel, on a free
// local port, with a readiness endpoint reading IsDraining and a work
// endpoint. It then sends the SIGTERM a Kubernetes node would send, to
// itself, and calls both endpoints while the kennel drains.
//
// Run it from the root of the repository:
//
//	go run ./examples/watchdog/shutdown
//
// It needs no external service, and ends within two seconds. Where the
// program cannot signal itself (Windows), it closes the kennel instead,
// which ends the run at once, without draining.
package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"os"
	"sync/atomic"
	"syscall"
	"time"

	"go.uber.org/dig"

	"github.com/cjdias/flam-in-go/pkg/flam"
	"github.com/cjdias/flam-in-go/pkg/flam/app"
	"github.com/cjdias/flam-in-go/pkg/flam/container"
	"github.com/cjdias/flam-in-go/pkg/flam/watchdog"
)

// start is the time the program started, so that the output shows the
// drain delay.
var start = time.Now()

// elapsed returns the time since the start of the program.
func elapsed() string {
	return fmt.Sprintf("%5dms", time.Since(start).Milliseconds())
}

// server is an HTTP server run as a process of the kennel. The flam REST
// and gRPC servers are processes of the kennel the same way.
type server struct {
	listener net.Listener
	http     *http.Server
	running  atomic.Bool
}

// compile time check that server implements IWatchdogProcess
var _ flam.IWatchdogProcess = (*server)(nil)

// newServer returns the server listening on the listener, its readiness
// endpoint reading whether the kennel drains. The kennel is given as a
// function, as it is created after the processes it holds.
func newServer(listener net.Listener, kennel func() flam.IKennel) *server {
	mux := http.NewServeMux()
	// The readiness probe: failing while the kennel drains, so that the
	// load balancer stops sending new requests to this instance.
	mux.HandleFunc("/ready", func(w http.ResponseWriter, _ *http.Request) {
		if kennel().IsDraining() {
			http.Error(w, "draining", http.StatusServiceUnavailable)
			return
		}
		_, _ = io.WriteString(w, "ready")
	})
	// A request of the application, served until the kennel closes.
	mux.HandleFunc("/work", func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, "work done")
	})
	return &server{
		listener: listener,
		http:     &http.Server{Handler: mux, ReadHeaderTimeout: time.Second},
	}
}

func (s *server) Id() string { return "http" }

func (s *server) IsRunning() bool { return s.running.Load() }

// Run serves until the server is closed. A closed server is the normal
// end of the process, not an error.
func (s *server) Run(context.Context) error {
	s.running.Store(true)
	defer s.running.Store(false)
	if err := s.http.Serve(s.listener); !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return nil
}

// Close shuts the server down gracefully, letting the requests under way
// end, for a second at most. The kennel calls it when it closes, after
// the drain.
func (s *server) Close() error {
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	fmt.Println(elapsed(), "server: shutting down")
	return s.http.Shutdown(ctx)
}

// config is the configuration of the example, given to app.New. It is
// the equivalent of this YAML:
//
//	flam:
//	  watchdog:
//	    drain_delay: 1s
//	    signals: true
func config() container.Bag {
	return container.Bag{
		// The time the kennel drains on a signal before closing, 0 (no
		// drain) unless set. In Kubernetes, give the readiness probe the
		// time to fail and the endpoints to be updated: a few seconds,
		// within the terminationGracePeriodSeconds of the pod.
		watchdog.DrainDelayConfigPath: "1s",
		// Whether the kennel listens to SIGINT and SIGTERM while it runs,
		// true unless set: set it to false when the program handles the
		// signals itself. A second signal during the drain cuts it short.
		watchdog.SignalsConfigPath: true,
	}
}

func main() {
	a := app.New(config())
	defer func() {
		if err := a.Close(); err != nil {
			log.Println("close:", err)
		}
	}()

	if err := a.RegisterBundle(watchdog.NewBundle()); err != nil {
		log.Fatal(err)
	}

	// The listener is opened on a free local port, so that the example
	// never conflicts with another program.
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		log.Fatal(err)
	}
	base := "http://" + listener.Addr().String()

	// The kennel is set once taken from the container, below, before the
	// server serves any request.
	var kennel atomic.Pointer[flam.IKennel]
	srv := newServer(listener, func() flam.IKennel { return *kennel.Load() })
	if err := a.Provide(func() flam.IWatchdogProcess { return srv }, dig.Group(watchdog.ProcessGroup)); err != nil {
		log.Fatal(err)
	}
	if err := a.Invoke(func(k flam.IKennel) { kennel.Store(&k) }); err != nil {
		log.Fatal(err)
	}

	go client(base, *kennel.Load())

	fmt.Println(elapsed(), "running the application")
	if err := a.Run(); err != nil {
		log.Fatal(err)
	}
	fmt.Println(elapsed(), "the run ended: the application closes")
}

// client plays the load balancer and Kubernetes: it waits for the kennel
// to run, sends the SIGTERM, and calls the server while the kennel drains.
func client(base string, kennel flam.IKennel) {
	// The kennel listens to the signals before IsRunning reports true:
	// once it does, a SIGTERM or an interrupt is caught by the kennel,
	// which drains, rather than ending the program. The server may not
	// serve yet, but its listener is open, so that the requests below
	// wait in its backlog until it does.
	if !waitFor(kennel.IsRunning) {
		log.Println("the kennel did not start")
		_ = kennel.Close()
		return
	}
	get(base + "/ready")

	fmt.Println(elapsed(), "client: sending SIGTERM to the program")
	if err := signalSelf(syscall.SIGTERM); err != nil {
		// Windows: no signal, close the kennel, ending the run at once.
		fmt.Println(elapsed(), "client: cannot signal (", err, "), closing the kennel")
		_ = kennel.Close()
		return
	}
	if !waitFor(kennel.IsDraining) {
		log.Println("the kennel did not drain")
		_ = kennel.Close()
		return
	}
	// While draining, the readiness probe fails but the server still
	// serves the requests sent to it.
	fmt.Println(elapsed(), "client: the kennel drains, IsDraining =", kennel.IsDraining())
	get(base + "/ready")
	get(base + "/work")
	time.Sleep(300 * time.Millisecond)
	get(base + "/work")
	// Once the drain delay elapsed, the kennel closes the server.
}

// signalSelf sends the signal to the program.
func signalSelf(sig os.Signal) error {
	p, err := os.FindProcess(os.Getpid())
	if err != nil {
		return err
	}
	return p.Signal(sig)
}

// waitFor polls the condition every 5ms, for 5 seconds at most, and
// reports whether it became true.
func waitFor(condition func() bool) bool {
	for range 1000 {
		if condition() {
			return true
		}
		time.Sleep(5 * time.Millisecond)
	}
	return false
}

// get calls the URL and prints the response.
func get(url string) {
	resp, err := http.Get(url)
	if err != nil {
		fmt.Println(elapsed(), "client: GET", url, "failed:", err)
		return
	}
	defer func() { _ = resp.Body.Close() }()
	body, _ := io.ReadAll(resp.Body)
	fmt.Printf("%s client: GET %s -> %d %s", elapsed(), url, resp.StatusCode, body)
	if resp.StatusCode == http.StatusOK {
		fmt.Println()
	}
}
