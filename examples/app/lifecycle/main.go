// Command lifecycle walks through the lifecycle of a flam application:
// creating it, registering bundles, providing and invoking values through
// the dependency injection container, booting, running and closing it.
//
// Run it from the root of the repository:
//
//	go run ./examples/app/lifecycle
//
// It needs no external service, and prints each step of the lifecycle as
// it happens, so that the order in which flam calls the bundles is visible.
package main

import (
	"fmt"
	"log"

	"github.com/cjdias/flam-in-go/pkg/flam"
	"github.com/cjdias/flam-in-go/pkg/flam/app"
	"github.com/cjdias/flam-in-go/pkg/flam/container"
)

// greeting is a value of the application, provided to the container by the
// greeter bundle and taken from it by whoever needs it. Any Go type can be
// provided: the container matches the values by their type.
type greeting struct {
	text string
}

// greeter is a bundle: the unit of feature of flam. Every flam feature,
// such as the database or the REST servers, is a bundle like this one.
//
// A bundle only has to implement flam.IBundle (Id and Register). It may
// also implement the optional interfaces below, each called at one step of
// the lifecycle of the application:
//   - flam.IConfigurableBundle: Config, giving configuration defaults;
//   - flam.IBootableBundle: Boot, once every bundle is registered;
//   - flam.IRunnableBundle: Run, when the application runs;
//   - flam.IClosableBundle: Close, when the application closes.
//
// flam bundles are stateless: they hold no fields, every runtime object
// being provided to the container, so that the container owns it.
type greeter struct{}

// compile time checks that greeter implements every bundle interface
var (
	_ flam.IBundle             = greeter{}
	_ flam.IConfigurableBundle = greeter{}
	_ flam.IBootableBundle     = greeter{}
	_ flam.IRunnableBundle     = greeter{}
	_ flam.IClosableBundle     = greeter{}
)

// Id returns the id of the bundle, unique among the bundles of the
// application: registering two bundles of the same id fails. The flam
// bundles use dotted ids such as "flam.database".
func (greeter) Id() string {
	return "example.greeter"
}

// Config gives the defaults of the configuration of the bundle. The bag
// starts empty; the values set in it apply wherever the configuration of
// the application has no value, so that the application overrides them.
func (greeter) Config(bag flam.IBag) error {
	fmt.Println("1. Config: the greeter gives its defaults")
	if err := bag.Set("example.greeter.name", "world"); err != nil {
		return err
	}
	return bag.Set("example.greeter.punctuation", "!")
}

// Register registers the providers of the bundle on the application. A
// provider is a function whose parameters are taken from the container
// and whose results are added to it. It is only called when a value of
// its result type is first needed, and only once: the container keeps the
// value, a singleton, for the following requests.
func (greeter) Register(a flam.IApp) error {
	fmt.Println("2. Register: the greeter registers its provider")
	return a.Provide(func(cfg flam.IConfig) greeting {
		fmt.Println("   (the provider of greeting is called, once)")
		// The configuration holds the values given to app.New, the
		// defaults of the bundles, and the values of the configuration
		// sources, if any were configured.
		return greeting{text: "hello, " + cfg.String("example.greeter.name") +
			cfg.String("example.greeter.punctuation")}
	})
}

// Boot is called once every bundle is registered, in registration order.
// It is the place to check the configuration and to resolve the values
// the bundle needs, so that a broken application fails before it runs.
// No bundle can be registered once the application is booted.
func (greeter) Boot(a flam.IApp) error {
	fmt.Println("3. Boot: the greeter resolves its greeting")
	return a.Invoke(func(g greeting) {
		fmt.Println("   the greeting will be:", g.text)
	})
}

// Run is called when the application runs, in registration order. The
// flam features with long running work, such as the REST servers, do not
// block here: they add processes to the kennel of the watchdog bundle,
// which runs them all until the program is told to stop.
func (greeter) Run(a flam.IApp) error {
	fmt.Println("4. Run: the greeter greets")
	// Invoke takes the arguments of the function from the container: the
	// greeting is the one created at boot, as the container keeps it.
	return a.Invoke(func(g greeting) {
		fmt.Println("  ", g.text)
	})
}

// Close releases the resources of the bundle. The application calls it
// once, in reverse registration order, so that a bundle is closed before
// the bundles it depends on, which were registered before it.
func (greeter) Close(flam.IApp) error {
	fmt.Println("5. Close: the greeter releases its resources")
	return nil
}

func main() {
	// app.New creates an application whose configuration starts with the
	// given values, and registers the core bundles of flam: the clock,
	// the in-process pub/sub, the triggers, the disks, the configuration
	// and the logger. The values given here override the defaults of the
	// bundles: the greeter will greet "flam" rather than "world".
	a := app.New(container.Bag{
		"example": container.Bag{
			"greeter": container.Bag{"name": "flam"},
		},
	})
	// Close closes the bundles in reverse registration order. Calling it
	// again is a no-op, so deferring it is always safe.
	defer func() {
		if err := a.Close(); err != nil {
			log.Println("close:", err)
		}
	}()

	// Registering the bundle calls its Config method, then its Register
	// method, at once.
	if err := a.RegisterBundle(greeter{}); err != nil {
		log.Fatal(err)
	}
	fmt.Println("   HasBundle(example.greeter) =", a.HasBundle("example.greeter"))

	// Values can also be provided directly on the application, without a
	// bundle, such as the services of the program. A provider may return
	// an error as its last result, which fails whoever needs the value.
	type audience struct{ size int }
	if err := a.Provide(func() (audience, error) { return audience{size: 3}, nil }); err != nil {
		log.Fatal(err)
	}

	// Run boots the application first when it is not booted yet, then
	// runs the runnable bundles. Boot can also be called on its own, such
	// as to check that an application can start without running it.
	if err := a.Run(); err != nil {
		log.Fatal(err)
	}

	// Invoke works at any time between New and Close, such as to take a
	// value of the container from the main function.
	if err := a.Invoke(func(g greeting, au audience) {
		fmt.Printf("   main: %q for an audience of %d\n", g.text, au.size)
	}); err != nil {
		log.Fatal(err)
	}

	// Asking for a value nobody provides fails with an error telling the
	// missing type, rather than panicking.
	type missing struct{}
	if err := a.Invoke(func(missing) {}); err != nil {
		fmt.Println("   invoking a value nobody provides fails, as expected")
	}
}
