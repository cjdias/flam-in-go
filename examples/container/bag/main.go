// Command bag walks through container.Bag, the tree of loosely typed
// values flam uses for its configuration: addressing values by dot
// separated paths, reading them with the typed getters and their
// defaults, changing them with Set, Delete and Merge, copying them with
// Clone, iterating over them with All, and the errors of a malformed path
// or of a path conflict.
//
// Run it from the root of the repository:
//
//	go run ./examples/container/bag
//
// It needs no external service, and prints each step as it happens.
package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"time"

	"github.com/cjdias/flam-in-go/pkg/flam"
	"github.com/cjdias/flam-in-go/pkg/flam/container"
)

func main() {
	building()
	reading()
	changing()
	merging()
	copying()
	decoded()
}

// building shows how a bag is built: a Bag is a map[string]any, so it can
// be written as a literal, nesting bags for the levels of the tree, as
// the examples of flam give their configuration to app.New. The same tree
// in YAML would be:
//
//	server:
//	  host: localhost
//	  port: 8080
//	  timeout: 5s
//	tags: [api, public]
func building() {
	fmt.Println("1. Building a bag")

	b := container.Bag{
		"server": container.Bag{
			"host":    "localhost",
			"port":    8080,
			"timeout": 5 * time.Second,
		},
		"tags": []string{"api", "public"},
	}

	// Set creates the missing intermediate bags of the path, so that a
	// tree can also be built path by path, starting from an empty bag.
	built := container.Bag{}
	for path, value := range map[string]any{
		"server.host": "localhost",
		"server.port": 8080,
	} {
		if err := built.Set(path, value); err != nil {
			log.Fatal(err)
		}
	}
	fmt.Println("   literal :", b)
	fmt.Println("   with Set:", built)
}

// reading shows the getters. A path names a value through the nested bags:
// "server.port" is the value of key "port" of the bag of key "server".
func reading() {
	fmt.Println("2. Reading values")

	b := container.Bag{
		"server": container.Bag{
			"host":    "localhost",
			"port":    8080,
			"timeout": 5 * time.Second,
			"debug":   nil,
		},
		"tags": []string{"api", "public"},
	}

	// Has tells whether a value is stored at the path, even a nil one, so
	// that a missing value can be told apart from a zero or nil one.
	fmt.Println("   Has(server.debug) =", b.Has("server.debug"), "(stored, though nil)")
	fmt.Println("   Has(server.tls)   =", b.Has("server.tls"))

	// The typed getters return the value when it has exactly the type
	// asked for, and otherwise the default given, or the zero value of
	// the type without default. They never convert: the int 8080 is not
	// an int64, and the string "8080" would not be an int.
	fmt.Println("   String(server.host)        =", b.String("server.host"))
	fmt.Println("   Int(server.port)           =", b.Int("server.port"))
	fmt.Println("   Int64(server.port, 1)      =", b.Int64("server.port", 1), "(an int is not an int64: the default)")
	fmt.Println("   Int(server.workers, 4)     =", b.Int("server.workers", 4), "(missing: the default)")
	fmt.Println("   Bool(server.tls)           =", b.Bool("server.tls"), "(missing, no default: the zero value)")
	fmt.Println("   Duration(server.timeout)   =", b.Duration("server.timeout"))
	fmt.Println("   StringSlice(tags)          =", b.StringSlice("tags"))
	fmt.Println("   Slice(tags)                =", b.Slice("tags"), "(a []string read as a []any)")
	fmt.Println("   Get(server.host, x)        =", b.Get("server.host", "x"), "(any type)")

	// Bag returns the nested bag as a flam.IBag, sharing its values with
	// the parent: the usual way to hand a component its own section of a
	// configuration.
	server := b.Bag("server")
	fmt.Println("   Bag(server).Int(port)      =", server.Int("port"))

	// A malformed path, such as one with an empty segment, or a path going
	// through a value that is not a bag, is simply not found by the
	// getters.
	fmt.Println("   Has(server..host)          =", b.Has("server..host"))
	fmt.Println("   Has(server.port.x)         =", b.Has("server.port.x"))
}

// changing shows Set and Delete, and their errors: flam errors are
// *flam.Error values wrapping a sentinel error of the package, to be
// matched with errors.Is, and holding context fields describing the
// failure.
func changing() {
	fmt.Println("3. Changing values")

	b := container.Bag{"server": container.Bag{"port": 8080}}

	// Set replaces the value stored at the path, whatever its type.
	if err := b.Set("server.port", 9090); err != nil {
		log.Fatal(err)
	}
	fmt.Println("   after Set(server.port, 9090):", b)

	// Setting below a value that is not a bag is a path conflict: the
	// segment field of the error names the culprit value. The bag is left
	// unchanged.
	err := b.Set("server.port.number", 1)
	var flamErr *flam.Error
	if errors.Is(err, container.ErrPathConflict) && errors.As(err, &flamErr) {
		fmt.Printf("   Set(server.port.number) fails: %v, segment %q\n",
			err, flamErr.Context()[container.ErrorFieldSegment])
	}

	// A malformed path is refused with ErrInvalidPath.
	if err := b.Set("server..port", 1); errors.Is(err, container.ErrInvalidPath) {
		fmt.Println("   Set(server..port) fails:", err)
	}

	// Delete removes the value, a whole bag included. Deleting a missing
	// value is not an error. The emptied bag is kept.
	if err := b.Delete("server.port"); err != nil {
		log.Fatal(err)
	}
	if err := b.Delete("server.missing"); err != nil {
		log.Fatal(err)
	}
	fmt.Println("   after Delete(server.port):", b)

	// A nil bag can be read, but not written to.
	var empty container.Bag
	if err := empty.Set("a", 1); errors.Is(err, container.ErrNil) {
		fmt.Println("   Set on a nil bag fails:", err)
	}
}

// merging shows Merge, which deep merges a bag into another: how flam
// layers the defaults of the bundles, the configuration sources and the
// values set at run time.
func merging() {
	fmt.Println("4. Merging bags")

	defaults := container.Bag{
		"server": container.Bag{"host": "0.0.0.0", "port": 80},
		"tags":   []string{"default"},
	}
	overrides := container.Bag{
		// a key holding dots is read as a path, and expanded into nested
		// bags, as configuration files often write keys
		"server.port": 8080,
		// slices are replaced, never appended to
		"tags": []string{"override"},
	}

	// Merge modifies the bag and returns it; as with append, use the
	// result, as a nil bag returns a new one.
	merged, err := defaults.Merge("", overrides)
	if err != nil {
		log.Fatal(err)
	}
	fmt.Println("   merged:", merged.Get(""))

	// Merge at a path merges below it, creating the bag when missing.
	merged, err = merged.Merge("database", container.Bag{"driver": "sqlite"})
	if err != nil {
		log.Fatal(err)
	}
	fmt.Println("   database.driver =", merged.String("database.driver"))

	// A key that is not a valid path is refused, the key field naming it.
	_, err = merged.Merge("", container.Bag{"a..b": 1})
	var flamErr *flam.Error
	if errors.Is(err, container.ErrInvalidPath) && errors.As(err, &flamErr) {
		fmt.Printf("   merging the key %q fails: %v\n", flamErr.Context()[container.ErrorFieldKey], err)
	}
}

// copying shows that the getters share the stored maps and slices with
// the bag, while Clone makes an independent deep copy.
func copying() {
	fmt.Println("5. Copying and iterating")

	b := container.Bag{"server": container.Bag{"port": 8080}, "name": "api"}

	// The bag returned by Bag shares its values: changing it changes b.
	if err := b.Bag("server").Set("port", 1); err != nil {
		log.Fatal(err)
	}
	fmt.Println("   after changing Bag(server):", b.Int("server.port"))

	// A clone shares nothing with its original.
	clone := b.Clone()
	if err := clone.Set("server.port", 2); err != nil {
		log.Fatal(err)
	}
	fmt.Println("   after changing the clone  :", b.Int("server.port"), "vs clone", clone.Int("server.port"))

	// All iterates over the top level entries in key order, unlike a
	// range over the map, whose order changes from run to run.
	for key, value := range b.All() {
		fmt.Printf("   All: %s = %v\n", key, value)
	}
}

// decoded shows that data decoded by encoding/json can be stored and read
// without conversion, as its objects are map[string]any. Its numbers are
// float64, which the Int getter does not convert: read them with Float64.
func decoded() {
	fmt.Println("6. Decoded data")

	var data map[string]any
	if err := json.Unmarshal([]byte(`{"server":{"port":8080,"tags":["a","b"]}}`), &data); err != nil {
		log.Fatal(err)
	}
	b := container.Bag(data)
	fmt.Println("   Int(server.port)         =", b.Int("server.port"), "(a JSON number is a float64)")
	fmt.Println("   Float64(server.port)     =", b.Float64("server.port"))
	fmt.Println("   StringSlice(server.tags) =", b.StringSlice("server.tags"), "(a []any of strings)")
}
