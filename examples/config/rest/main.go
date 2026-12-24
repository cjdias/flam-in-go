// Command rest shows the REST source of the flam configuration: the
// configuration requested from an HTTP endpoint, such as a configuration
// service, decoded, and taken from a path of the response, with a header
// authenticating the request and a timestamp telling the reloads whether
// the configuration changed.
//
// Run it from the root of the repository:
//
//	go run ./examples/config/rest
//
// It needs no external service: the endpoint is an httptest server of the
// example itself, on a free local port, closed at the end.
package main

import (
	"errors"
	"fmt"
	"log"
	"net/http"
	"net/http/httptest"
	"sync"

	"github.com/cjdias/flam-in-go/pkg/flam"
	"github.com/cjdias/flam-in-go/pkg/flam/app"
	"github.com/cjdias/flam-in-go/pkg/flam/config"
	"github.com/cjdias/flam-in-go/pkg/flam/config/sources/rest"
	"github.com/cjdias/flam-in-go/pkg/flam/container"
	"github.com/cjdias/flam-in-go/pkg/flam/factory"
)

// token is the bearer token the endpoint expects.
const token = "example-token"

// endpoint is a fake configuration service, serving a JSON document
// holding the configuration under data.config, and its version under
// meta.version. Its document can be changed while it serves.
type endpoint struct {
	mu       sync.Mutex
	version  int
	rate     int
	requests int
}

// set changes the document served.
func (e *endpoint) set(version, rate int) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.version, e.rate = version, rate
}

// ServeHTTP answers the requests carrying the token with the document, as
// JSON, and the others with 401 Unauthorized. The Content-Type of the
// response names the parser of the source: application/json is read with
// the json parser, application/yaml with the yaml one.
func (e *endpoint) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.requests++
	if r.Header.Get("Authorization") != "Bearer "+token {
		w.WriteHeader(http.StatusUnauthorized)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_, _ = fmt.Fprintf(w, `{"meta": {"version": %d}, "data": {"config": {"limits": {"rate": %d}, "service": "orders"}}}`,
		e.version, e.rate)
}

func main() {
	ep := &endpoint{}
	ep.set(1, 10)
	server := httptest.NewServer(ep)
	defer server.Close()
	fmt.Println("1. configuration service listening at", server.URL)

	// The rest source requests the uri with the headers given, takes the
	// bag at path in the decoded response, and, with a timestamp path,
	// remembers the value found there: a reload whose response holds the
	// same value keeps the configuration loaded, without looking at it.
	// Timeout bounds each request, 30s by default.
	//
	// The equivalent YAML would be:
	//
	//	flam:
	//	  config:
	//	    sources:
	//	      remote:
	//	        driver: flam.config.sources.driver.rest
	//	        uri: http://127.0.0.1:<port>/config
	//	        headers: {Authorization: Bearer example-token}
	//	        path: data.config
	//	        timestamp_path: meta.version
	//	        timeout: 5s
	//	        priority: 10
	a := app.New(container.Bag{
		config.SourceConfigPath: container.Bag{
			"remote": container.Bag{
				factory.ConfigFieldDriver:     rest.Driver,
				rest.ConfigFieldURI:           server.URL + "/config",
				rest.ConfigFieldHeaders:       container.Bag{"Authorization": "Bearer " + token},
				rest.ConfigFieldPath:          "data.config",
				rest.ConfigFieldTimestampPath: "meta.version",
				rest.ConfigFieldTimeout:       "5s",
				rest.ConfigFieldPriority:      10,
			},
		},
	})
	defer func() {
		if err := a.Close(); err != nil {
			log.Println("close:", err)
		}
	}()

	// The boot creates the source, which requests the endpoint once. A
	// failing request, such as a 401 for a wrong token, fails the boot.
	if err := a.Boot(); err != nil {
		log.Fatal(err)
	}
	fmt.Println("2. booted: the source requested the endpoint")

	err := a.Invoke(func(cfg flam.IConfig) error {
		show := func(step string) {
			ep.mu.Lock()
			requests := ep.requests
			ep.mu.Unlock()
			fmt.Printf("%s limits.rate = %d, service = %s (requests so far: %d)\n",
				step, cfg.Int("limits.rate"), cfg.String("service"), requests)
		}
		show("3.")

		// The configuration bundle reloads the sources periodically when
		// config.ReloadPeriodConfigPath is set; ReloadSources reloads
		// them at once, here to show each step.
		//
		// The service changes the rate but not the version: the reload
		// requests the endpoint, finds the version it already loaded, and
		// keeps the configuration as it was.
		ep.set(1, 20)
		if err := cfg.ReloadSources(); err != nil {
			return err
		}
		show("4. rate changed to 20, version unchanged: reloaded, kept,")

		// Once the version changes, the reload takes the new
		// configuration. Versions are compared for equality, not order,
		// so a rollback to an older version is loaded too.
		ep.set(2, 20)
		if err := cfg.ReloadSources(); err != nil {
			return err
		}
		show("5. version changed to 2: reloaded, taken,")
		return nil
	})
	if err != nil {
		log.Fatal(err)
	}

	// A response whose status is not 2xx fails the request, and so the
	// boot when the source is created: an application without its
	// configuration does not start. The error wraps rest.ErrStatus, and
	// the context of the *flam.Error of the source holds the status and
	// the uri, its query values and password redacted, so that the
	// errors, often logged, hold no credential.
	bad := app.New(container.Bag{
		config.SourceConfigPath: container.Bag{
			"remote": container.Bag{
				factory.ConfigFieldDriver: rest.Driver,
				rest.ConfigFieldURI:       server.URL + "/config?api_key=secret",
			},
		},
	})
	defer func() { _ = bad.Close() }()
	err = bad.Boot()
	fmt.Println("6. booting with no Authorization header fails with rest.ErrStatus:", errors.Is(err, rest.ErrStatus))
	// The errors of the chain are *flam.Error values, each adding its
	// own context: the one of the request, deep in the chain, holds the
	// status. flam.ErrorContext merges the context fields of every
	// *flam.Error of the chain, the outer ones winning, so that the
	// fields of the request are read without walking the chain.
	fields := flam.ErrorContext(err)
	fmt.Println("   status =", fields[rest.ErrorFieldStatus], " uri =", fields[rest.ErrorFieldURI])
}
