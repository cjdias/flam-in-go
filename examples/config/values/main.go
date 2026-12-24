// Command values shows the basics of the flam configuration: the values
// given inline to app.New, the defaults a bundle gives, the typed getters
// and their defaults, Set, and the decoding of the configuration into Go
// structs with Populate and PopulatePath.
//
// Run it from the root of the repository:
//
//	go run ./examples/config/values
//
// It needs no external service and reads no file: every value is given
// in the code, so that the rules of the configuration are visible on
// their own. The other config examples add the sources: files, the
// environment, directories and REST endpoints.
package main

import (
	"errors"
	"fmt"
	"log"
	"time"

	"github.com/cjdias/flam-in-go/pkg/flam"
	"github.com/cjdias/flam-in-go/pkg/flam/app"
	"github.com/cjdias/flam-in-go/pkg/flam/config"
	"github.com/cjdias/flam-in-go/pkg/flam/container"
)

// server is a bundle giving the defaults of its configuration, under the
// "server" path, as every flam bundle does for its own settings, such as
// the log bundle for its flush period.
type server struct{}

// compile time check that server gives configuration defaults
var _ flam.IConfigurableBundle = server{}

// Id returns the id of the bundle, unique in the application.
func (server) Id() string { return "example.server" }

// Config gives the defaults of the bundle. They form the lowest layer of
// the configuration: any value given to app.New, read from a source, or
// stored with Set overrides them. The bag starts empty, and Set creates
// the intermediate levels of a dotted path.
//
// The equivalent YAML would be:
//
//	server:
//	  host: localhost
//	  port: 8080
//	  timeout: 30s
func (server) Config(bag flam.IBag) error {
	fmt.Println("1. the server bundle gives its defaults")
	for path, value := range map[string]any{
		"server.host":    "localhost",
		"server.port":    8080,
		"server.timeout": "30s",
	} {
		if err := bag.Set(path, value); err != nil {
			return err
		}
	}
	return nil
}

// Register registers nothing: the bundle only gives defaults here.
func (server) Register(flam.IApp) error { return nil }

// serverConfig is the Go form of the "server" part of the configuration,
// filled by PopulatePath. The configuration is decoded through
// encoding/json, so the fields are matched by their json tag or, without
// one, by their name, whatever its case. A time.Duration field would be
// decoded by encoding/json from a number of nanoseconds, not from a string
// such as "30s": durations are read with the Duration getter instead.
type serverConfig struct {
	Host string   `json:"host"`
	Port int      `json:"port"`
	Tags []string `json:"tags"`
}

func main() {
	// The values given to app.New are the first layer of defaults: they
	// win over the defaults of the bundles, which are added after them.
	// Here the port of the server bundle is overridden, and values the
	// bundle knows nothing about are added. The bag may also hold dotted
	// keys, such as "feature.flags", expanded into nested values.
	//
	// The equivalent YAML would be:
	//
	//	server:
	//	  port: 9090
	//	  tags: [api, public]
	//	limits:
	//	  rate: 2.5
	//	  burst: 10
	//	  headers: {X-Region: eu, X-Tier: gold}
	//	feature:
	//	  flags: {beta: true}
	a := app.New(container.Bag{
		"server": container.Bag{
			"port": 9090,
			"tags": []any{"api", "public"},
		},
		"limits": container.Bag{
			"rate":    2.5,
			"burst":   10,
			"headers": container.Bag{"X-Region": "eu", "X-Tier": "gold"},
		},
		"feature.flags": container.Bag{"beta": true},
	})
	defer func() {
		if err := a.Close(); err != nil {
			log.Println("close:", err)
		}
	}()

	// Registering the bundle calls its Config method at once.
	if err := a.RegisterBundle(server{}); err != nil {
		log.Fatal(err)
	}

	// The configuration is the flam.IConfig of the container. It can be
	// taken at any time; the sources configured, if any, are only added
	// when the application boots, which this example does not need.
	err := a.Invoke(func(cfg flam.IConfig) error {
		return walkThrough(cfg)
	})
	if err != nil {
		log.Fatal(err)
	}
}

// walkThrough reads and changes the configuration, printing each step.
func walkThrough(cfg flam.IConfig) error {
	// Entries lists the top level keys, sorted. The core bundles of flam
	// give their own defaults under "flam".
	fmt.Println("2. top level entries:", cfg.Entries())

	// The typed getters return the value of their type stored at the
	// path, or the default given, or the zero value. The value given to
	// app.New (9090) wins over the default of the bundle (8080).
	fmt.Println("3. typed getters")
	fmt.Println("   server.host   =", cfg.String("server.host"))
	fmt.Println("   server.port   =", cfg.Int("server.port"))
	fmt.Println("   limits.rate   =", cfg.Float64("limits.rate"))
	fmt.Println("   feature.flags.beta =", cfg.Bool("feature.flags.beta"))

	// A getter does not convert between types: an int is not a float64,
	// so the default is returned instead.
	fmt.Println("   limits.burst as Float64, default -1 =", cfg.Float64("limits.burst", -1))
	// A missing path returns the default, or the zero value without one.
	fmt.Println("   server.missing with default        =", cfg.String("server.missing", "none"))
	fmt.Println("   server.missing without default     =", fmt.Sprintf("%q", cfg.String("server.missing")))

	// Has tells a missing value from a zero one, which the getters cannot.
	fmt.Println("4. Has(server.port) =", cfg.Has("server.port"), " Has(server.missing) =", cfg.Has("server.missing"))

	// Duration is the one getter that parses: a string such as "30s", as
	// read from a file, is parsed with time.ParseDuration.
	fmt.Println("5. server.timeout as Duration =", cfg.Duration("server.timeout"),
		" missing with default =", cfg.Duration("server.idle", 5*time.Second))

	// The collection getters convert the bags and lists of the
	// configuration into the common Go types.
	fmt.Println("6. limits.headers as StringMapString =", cfg.StringMapString("limits.headers"))
	fmt.Println("   server.tags as StringSlice        =", cfg.StringSlice("server.tags"))

	// The getters of maps and slices return copies, as the configuration
	// is shared between the bundles: changing the result changes nothing.
	tags := cfg.StringSlice("server.tags")
	tags[0] = "changed"
	fmt.Println("7. after changing the returned slice, server.tags =", cfg.StringSlice("server.tags"))

	// Set stores a value in the highest layer, which wins over the
	// defaults and every source, and is kept when the sources change.
	if err := cfg.Set("server.host", "0.0.0.0"); err != nil {
		return err
	}
	fmt.Println("8. after Set, server.host =", cfg.String("server.host"))

	// PopulatePath decodes the bag at a path into a struct, as the
	// bundles do to read their settings in one go.
	var srv serverConfig
	if err := cfg.PopulatePath("server", &srv); err != nil {
		return err
	}
	fmt.Printf("9. PopulatePath(server) = %+v\n", srv)

	// Populate decodes the whole configuration, here into a struct
	// holding the parts the program cares about.
	var whole struct {
		Limits struct {
			Rate  float64 `json:"rate"`
			Burst int     `json:"burst"`
		} `json:"limits"`
	}
	if err := cfg.Populate(&whole); err != nil {
		return err
	}
	fmt.Printf("10. Populate = %+v\n", whole)

	// The errors of the configuration wrap the sentinel errors of the
	// config package, matched with errors.Is.
	err := cfg.PopulatePath("database", &srv)
	fmt.Println("11. PopulatePath(database) fails with config.ErrMissingPath:", errors.Is(err, config.ErrMissingPath))
	err = cfg.Populate(srv)
	fmt.Println("    Populate(non pointer) fails with config.ErrInvalidTarget:", errors.Is(err, config.ErrInvalidTarget))
	return nil
}
