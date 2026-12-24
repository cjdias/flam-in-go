// Command ibag shows flam.IBag, the interface of container.Bag: writing a
// component that takes its settings as an IBag, so that it does not depend
// on where they come from, then feeding it a literal bag, a section of the
// configuration of an application, and a fake implementing the interface
// in a test. It also shows how the configuration differs from a bag: it
// returns copies, and parses durations written as strings.
//
// Run it from the root of the repository:
//
//	go run ./examples/container/ibag
//
// It needs no external service, and prints each step as it happens.
package main

import (
	"fmt"
	"log"
	"time"

	"github.com/cjdias/flam-in-go/pkg/flam"
	"github.com/cjdias/flam-in-go/pkg/flam/app"
	"github.com/cjdias/flam-in-go/pkg/flam/container"
)

// server is a component configured by a section of settings.
type server struct {
	host    string
	port    int
	timeout time.Duration
	tags    []string
}

// String formats the settings of the server, for the output.
func (s server) String() string {
	return fmt.Sprintf("host=%s port=%d timeout=%s tags=%v", s.host, s.port, s.timeout, s.tags)
}

// newServer reads the settings of a server from an IBag, giving each a
// default: the component works with any implementation, a container.Bag,
// the section of a configuration returned by IConfig.Bag, or a fake.
func newServer(settings flam.IBag) server {
	return server{
		host:    settings.String("host", "0.0.0.0"),
		port:    settings.Int("port", 80),
		timeout: settings.Duration("timeout", 30*time.Second),
		tags:    settings.StringSlice("tags", []string{}),
	}
}

// fixedBag is a fake IBag, as a test would write one: it embeds the
// interface, so that it implements every method, and overrides only those
// the code under test calls. Calling another one would panic on the nil
// embedded interface, telling the test it calls more than expected.
type fixedBag struct {
	flam.IBag
}

// String returns the same host whatever the path, and the default for the
// other paths.
func (fixedBag) String(path string, def ...string) string {
	if path == "host" {
		return "fake.local"
	}
	return def[0]
}

func (fixedBag) Int(_ string, def ...int) int { return def[0] }

func (fixedBag) Duration(_ string, def ...time.Duration) time.Duration { return def[0] }

func (fixedBag) StringSlice(_ string, def ...[]string) []string { return def[0] }

func main() {
	// 1. A literal bag, as a container.Bag is a flam.IBag. Missing values
	// take the defaults of the component.
	literal := container.Bag{"host": "localhost", "port": 8080}
	fmt.Printf("1. from a literal bag:  %v\n", newServer(literal))

	// 2. A section of the configuration of an application: IConfig.Bag
	// returns the bag stored at the path, as an IBag. The configuration
	// below, given inline, would be in YAML:
	//
	//	api:
	//	  server:
	//	    host: api.local
	//	    port: 9090
	//	    timeout: 5s
	//	    tags: [public]
	a := app.New(container.Bag{
		"api": container.Bag{
			"server": container.Bag{
				"host":    "api.local",
				"port":    9090,
				"timeout": "5s",
				"tags":    []string{"public"},
			},
		},
	})
	defer func() {
		if err := a.Close(); err != nil {
			log.Println("close:", err)
		}
	}()

	if err := a.Invoke(func(cfg flam.IConfig) {
		section := cfg.Bag("api.server")
		// The timeout is the string "5s", as a configuration file would
		// hold it: the IBag Duration getter does not parse strings, so the
		// component gets its default, while the IConfig Duration getter
		// parses it.
		fmt.Printf("2. from the configuration: %v\n", newServer(section))
		fmt.Println("   section Duration(timeout) =", section.Duration("timeout"), "(a string, not parsed by a bag)")
		fmt.Println("   config Duration(api.server.timeout) =", cfg.Duration("api.server.timeout"), "(parsed by the configuration)")

		// The configuration is shared by the whole application, so it
		// returns copies: changing the section changes nothing.
		if err := section.Set("port", 1); err != nil {
			log.Fatal(err)
		}
		fmt.Println("   after changing the section, api.server.port =", cfg.Int("api.server.port"))
	}); err != nil {
		log.Fatal(err)
	}

	// 3. A fake, standing for the settings in a test.
	fmt.Printf("3. from a fake bag:     %v\n", newServer(fixedBag{}))

	// 4. An IBag can be merged into another: Merge takes any IBag, so
	// that a component can layer the settings it is given over its own
	// defaults.
	defaults := container.Bag{"host": "0.0.0.0", "port": 80, "tags": []string{"internal"}}
	merged, err := defaults.Clone().Merge("", literal)
	if err != nil {
		log.Fatal(err)
	}
	fmt.Printf("4. defaults merged with the literal bag: %v\n", newServer(merged))
}
