// Command observers shows how a flam program follows the changes of its
// configuration: the observers called when the value of a path changes,
// whether by Set, by a source added or removed at runtime, or by the
// reloader of the configuration bundle reading again a file that changed.
//
// Run it from the root of the repository:
//
//	go run ./examples/config/observers
//
// It needs no external service: it writes its file in a temporary
// directory, removed at the end, and reloads it every 100ms, waiting for
// the observer to see the change rather than sleeping.
package main

import (
	"errors"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"time"

	"github.com/cjdias/flam-in-go/pkg/flam"
	"github.com/cjdias/flam-in-go/pkg/flam/app"
	"github.com/cjdias/flam-in-go/pkg/flam/config"
	"github.com/cjdias/flam-in-go/pkg/flam/config/sources/file"
	"github.com/cjdias/flam-in-go/pkg/flam/container"
	"github.com/cjdias/flam-in-go/pkg/flam/factory"
)

// change is a change of an observed path, as given to an observer.
type change struct {
	old, new any
}

// staticSource is a configuration source of the program itself: any type
// implementing flam.IConfigSource can be added to the configuration with
// AddSource, such as one holding the values read from a database. This one
// holds fixed values. A source whose values change would also implement
// flam.IConfigReloadableSource, so that the reloader calls its Reload.
type staticSource struct {
	id       string
	priority int
	values   container.Bag
}

// compile time check that staticSource is a configuration source
var _ flam.IConfigSource = (*staticSource)(nil)

// Id returns the id of the source, unique among the sources of the
// configuration.
func (s *staticSource) Id() string { return s.id }

// Priority returns the priority of the source: the values of a source of
// higher priority override those of the sources of lower priority.
func (s *staticSource) Priority() int { return s.priority }

// Bag returns a copy of the values, so that the configuration never
// shares them with the source.
func (s *staticSource) Bag() flam.IBag { return s.values.Clone() }

// Close releases the source. The configuration never closes the sources
// added with AddSource: their owner does, as here at the end of main.
func (s *staticSource) Close() error { return nil }

func main() {
	dir, err := os.MkdirTemp("", "flam-config-observers-*")
	if err != nil {
		log.Fatal(err)
	}
	defer func() { _ = os.RemoveAll(dir) }()
	path := filepath.Join(dir, "app.yaml")
	if err := os.WriteFile(path, []byte("app:\n  mode: blue\n"), 0o600); err != nil {
		log.Fatal(err)
	}
	fmt.Println("1. wrote app.yaml with app.mode = blue")

	// The reloader of the configuration bundle reloads the reloadable
	// sources at the period stored at config.ReloadPeriodConfigPath, 0,
	// disabled, by default. A file source is reloadable unless its reload
	// field is false, and its reload only reads the file again when its
	// modification time or size changed, so a short period is cheap.
	//
	// The equivalent YAML would be:
	//
	//	flam:
	//	  config:
	//	    reloader:
	//	      period: 100ms
	//	    sources:
	//	      app: {driver: flam.config.sources.driver.file, path: <dir>/app.yaml}
	//	limits:
	//	  rate: 10
	a := app.New(container.Bag{
		config.ReloadPeriodConfigPath: "100ms",
		config.SourceConfigPath: container.Bag{
			"app": container.Bag{
				factory.ConfigFieldDriver: file.Driver,
				file.ConfigFieldPath:      path,
			},
		},
		"limits": container.Bag{"rate": 10},
	})
	defer func() {
		if err := a.Close(); err != nil {
			log.Println("close:", err)
		}
	}()

	// The boot adds the file source and starts the reloader.
	if err := a.Boot(); err != nil {
		log.Fatal(err)
	}
	fmt.Println("2. booted: the file source is added and reloaded every 100ms")

	if err := a.Invoke(func(cfg flam.IConfig) error { return observe(cfg, path) }); err != nil {
		log.Fatal(err)
	}
}

// observe adds the observers, then changes the configuration in every
// way that calls them.
func observe(cfg flam.IConfig, path string) error {
	// An observer watches a path and is identified by an id unique among
	// all the observers. Its callback gets the old and new values, nil
	// standing for a missing value, after each change of the value at
	// the path, whether the change targets that path, one under it or one
	// above it. Storing an equal value calls no observer.
	//
	// The callbacks are called once the configuration is released, by
	// the goroutine making the change, so a callback may read the
	// configuration, and may even be called by the goroutine of the
	// reloader: the changes are sent on channels here, so that main waits
	// for them.
	rates := make(chan change, 10)
	modes := make(chan change, 10)
	if err := cfg.AddObserver("rate-watcher", "limits.rate", func(old, newValue any) {
		rates <- change{old, newValue}
	}); err != nil {
		return err
	}
	if err := cfg.AddObserver("mode-watcher", "app.mode", func(old, newValue any) {
		modes <- change{old, newValue}
	}); err != nil {
		return err
	}
	fmt.Println("3. observers added on limits.rate and app.mode")

	// An id is unique whatever the path: adding it again fails.
	err := cfg.AddObserver("rate-watcher", "other.path", func(any, any) {})
	fmt.Println("   adding rate-watcher again fails with config.ErrDuplicateObserver:",
		errors.Is(err, config.ErrDuplicateObserver))

	// Set calls the observers whose value changed, before it returns when
	// no other change is being notified.
	if err := cfg.Set("limits.rate", 20); err != nil {
		return err
	}
	if err := wait("Set(limits.rate, 20)", rates); err != nil {
		return err
	}
	// Setting an equal value is no change.
	if err := cfg.Set("limits.rate", 20); err != nil {
		return err
	}
	fmt.Println("   Set(limits.rate, 20) again: no change, no call, pending calls =", len(rates))

	// A source added at runtime is merged with the other layers, and its
	// values call the observers too. Its priority, 100, wins over the
	// file source, of priority 0.
	src := &staticSource{id: "maintenance", priority: 100, values: container.Bag{
		"app": container.Bag{"mode": "maintenance"},
	}}
	defer func() { _ = src.Close() }()
	if err := cfg.AddSource(src); err != nil {
		return err
	}
	if err := wait("AddSource(maintenance)", modes); err != nil {
		return err
	}
	// Removing it merges the layers again: the value of the file shows
	// through again.
	if err := cfg.RemoveSource("maintenance"); err != nil {
		return err
	}
	if err := wait("RemoveSource(maintenance)", modes); err != nil {
		return err
	}

	// The file is replaced atomically, as a reloaded file should be: a
	// new file is written next to it, then renamed over it, so that the
	// reloader never reads a file half written.
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, []byte("app:\n  mode: green-and-gold\n"), 0o600); err != nil {
		return err
	}
	if err := os.Rename(tmp, path); err != nil {
		return err
	}
	fmt.Println("4. replaced app.yaml with app.mode = green-and-gold; waiting for the reloader")
	if err := wait("the reloader", modes); err != nil {
		return err
	}

	// A removed observer is no longer called.
	if err := cfg.RemoveObserver("rate-watcher"); err != nil {
		return err
	}
	if err := cfg.Set("limits.rate", 30); err != nil {
		return err
	}
	fmt.Println("5. rate-watcher removed; Set(limits.rate, 30) calls nothing, pending calls =", len(rates))
	err = cfg.RemoveObserver("rate-watcher")
	fmt.Println("   removing it again fails with config.ErrUnknownObserver:", errors.Is(err, config.ErrUnknownObserver))
	return nil
}

// wait waits for the next change sent by an observer, for a few seconds
// at most, and prints it.
func wait(cause string, changes <-chan change) error {
	select {
	case c := <-changes:
		fmt.Printf("   %s: observer called with old=%v new=%v\n", cause, c.old, c.new)
		return nil
	case <-time.After(5 * time.Second):
		return fmt.Errorf("%s: no change observed", cause)
	}
}
