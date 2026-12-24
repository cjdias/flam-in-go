// Command custom-bundle-with-driver shows how to write a feature of your
// own the way flam writes its features: a contract, a feature bundle
// providing a factory of resources built from the configuration, and
// driver bundles providing the creators of the resources in a container
// group, each configuration choosing its creator with its "driver" field.
//
// The feature of the example is a notifier, sending messages to people:
// a "stdout" driver printing them, and a "memory" driver keeping them, as
// a test would. Adding an SMS or e-mail driver is adding a bundle, with no
// change to the feature nor to the code using the notifiers.
//
// Run it from the root of the repository:
//
//	go run ./examples/app/custom-bundle-with-driver
//
// It needs no external service.
//
// In a real program, each part lives in a package of its own, as the flam
// features do, so that a program links only the drivers it registers:
//
//	notifier/                   the feature: consts, bundle, factory
//	notifier/notifiers/         the bundle registering every driver
//	notifier/notifiers/stdout/  the stdout driver: consts, bundle, creator
//	notifier/notifiers/memory/  the memory driver
//
// the contract (INotifier and its creator and factory types) living in
// the root package of the program, as flam keeps its contracts in
// pkg/flam. The drivers import the feature for its paths and group, the
// feature never imports its drivers. Here, they are sections of a single
// file, so that it can be copied alone.
package main

import (
	"context"
	"errors"
	"fmt"
	"log"
	"sync"

	"go.uber.org/dig"

	"github.com/cjdias/flam-in-go/pkg/flam"
	"github.com/cjdias/flam-in-go/pkg/flam/app"
	"github.com/cjdias/flam-in-go/pkg/flam/bundle"
	"github.com/cjdias/flam-in-go/pkg/flam/container"
	"github.com/cjdias/flam-in-go/pkg/flam/factory"
)

// ---------------------------------------------------------------------
// The contract.
// ---------------------------------------------------------------------

// INotifier sends messages to people. It is a flam.IResource: it has an
// Id, the id it is created for in its factory, so that a flam.IFactory
// can hold it.
type INotifier interface {
	flam.IResource

	Notify(ctx context.Context, to, message string) error
}

// INotifierCreator creates the notifiers of a driver, for the factory.
// flam.IResourceCreator has two methods: Accept, telling whether the
// creator can create the resource of a configuration, typically by
// checking its driver field, and Create.
type INotifierCreator = flam.IResourceCreator[INotifier]

// INotifierFactory creates and holds the notifiers, one per id. The
// generic flam.IFactory does the work: creating a resource on first use
// with the first creator accepting its configuration, holding it, and
// closing it when removed.
type INotifierFactory = flam.IFactory[INotifier]

// ---------------------------------------------------------------------
// The feature: package notifier.
// ---------------------------------------------------------------------

// notifierBundleId is the id of the feature bundle. flam uses dotted ids,
// which also prefix the configuration paths of the bundle.
const notifierBundleId = "example.notifier"

const (
	// NotifierConfigPath holds one notifier configuration per id, as read
	// by the factory, like database.ConnectionConfigPath or
	// translator.ConfigPath for the flam features.
	NotifierConfigPath = notifierBundleId + ".notifiers"

	// NotifierDefaultsConfigPath holds the defaults of the fields of the
	// drivers, one entry per driver, set by their bundles.
	NotifierDefaultsConfigPath = notifierBundleId + ".defaults.notifiers"

	// NotifierCreatorGroup is the container group the driver bundles
	// provide their creators in, collected by the factory.
	NotifierCreatorGroup = notifierBundleId + ".notifiers.creator"
)

// notifierFactoryArgs are the dependencies of the factory, taken from the
// container: dig.In makes dig fill the fields of the struct. The group
// tag collects every value provided in the group; a struct tag cannot
// use a constant, so it repeats NotifierCreatorGroup.
type notifierFactoryArgs struct {
	dig.In

	Config   flam.IConfig
	Creators []INotifierCreator `group:"example.notifier.notifiers.creator"`
}

// newNotifierFactory is the provider of the factory: factory.New builds
// it from the configuration at NotifierConfigPath, a bag of one
// configuration bag per notifier id, and the creators of the group.
func newNotifierFactory(args notifierFactoryArgs) (INotifierFactory, error) {
	fmt.Println("   (the notifier factory is created, with", len(args.Creators), "creators)")
	return factory.New(args.Config.Bag(NotifierConfigPath), args.Creators...)
}

// NewNotifierBundle returns the bundle of the feature. Like every flam
// bundle, it is stateless: it holds no field, every runtime object being
// provided to the container, which owns it.
func NewNotifierBundle() flam.IBundle {
	return notifierBundle{}
}

// notifierBundle is the feature bundle.
type notifierBundle struct{}

// compile time checks of the interfaces the bundle implements
var (
	_ flam.IBootableBundle = notifierBundle{}
	_ flam.IClosableBundle = notifierBundle{}
)

func (notifierBundle) Id() string { return notifierBundleId }

// Register provides the factory. bundle.NewRegisterer queues providers,
// invokers, decorators and bundles, and registers them in order, as the
// flam bundles do.
func (notifierBundle) Register(a flam.IApp) error {
	return bundle.NewRegisterer(a).
		QueueProvider(newNotifierFactory).
		Register()
}

// Boot creates every configured notifier, so that a configuration naming
// an unknown driver fails the boot, rather than the first message. Most
// flam factories create their resources lazily instead: choose per
// feature.
func (notifierBundle) Boot(a flam.IApp) error {
	return a.Invoke(func(f INotifierFactory) error {
		fmt.Println("   boot: creating the notifiers", f.Available())
		return f.GenerateAll()
	})
}

// Close closes the factory, which closes the notifiers it holds that
// implement io.Closer.
func (notifierBundle) Close(a flam.IApp) error {
	return a.Invoke(func(f INotifierFactory) error { return f.Close() })
}

// ---------------------------------------------------------------------
// The stdout driver: package notifier/notifiers/stdout.
// ---------------------------------------------------------------------

const (
	// StdoutDriver is the driver name of the stdout notifiers, held by the
	// factory.ConfigFieldDriver ("driver") field of their configuration.
	StdoutDriver = "example.notifier.notifiers.driver.stdout"

	// StdoutId is the id of the notifier the driver bundle configures by
	// default, as english.Id is the "en" translator of the english
	// translator driver.
	StdoutId = "stdout"

	// StdoutConfigFieldPrefix is a field of a stdout notifier
	// configuration: the prefix of the printed lines.
	StdoutConfigFieldPrefix = "prefix"

	// StdoutDefaultPrefixConfigPath is the path of the default of
	// StdoutConfigFieldPrefix, used by the notifiers without the field.
	StdoutDefaultPrefixConfigPath = NotifierDefaultsConfigPath + ".stdout.prefix"
)

// stdoutNotifier prints the messages.
type stdoutNotifier struct {
	id     string
	prefix string
}

func (n stdoutNotifier) Id() string { return n.id }

func (n stdoutNotifier) Notify(_ context.Context, to, message string) error {
	fmt.Printf("   %s to %s: %s\n", n.prefix, to, message)
	return nil
}

// stdoutCreator creates the stdout notifiers. It takes the configuration,
// to read the defaults of the fields missing from a notifier
// configuration.
type stdoutCreator struct {
	config flam.IConfig
}

// newStdoutCreator is the provider of the creator, added to the creator
// group by the driver bundle.
func newStdoutCreator(config flam.IConfig) INotifierCreator {
	return stdoutCreator{config: config}
}

// Accept accepts the configurations naming the driver.
func (c stdoutCreator) Accept(bag flam.IBag) bool {
	return bag.String(factory.ConfigFieldDriver) == StdoutDriver
}

// Create creates the notifier from a copy of its configuration, in which
// the factory set factory.ConfigFieldId to the id of the notifier: the
// notifier must return it from its Id method, or the factory refuses it.
func (c stdoutCreator) Create(bag flam.IBag) (INotifier, error) {
	return stdoutNotifier{
		id:     bag.String(factory.ConfigFieldId),
		prefix: bag.String(StdoutConfigFieldPrefix, c.config.String(StdoutDefaultPrefixConfigPath)),
	}, nil
}

// NewStdoutBundle returns the bundle of the stdout driver.
func NewStdoutBundle() flam.IBundle {
	return stdoutBundle{}
}

// stdoutBundle is the stdout driver bundle.
type stdoutBundle struct{}

var _ flam.IConfigurableBundle = stdoutBundle{}

func (stdoutBundle) Id() string { return "example.notifier.notifiers.stdout" }

// Config configures, as defaults, a notifier of id StdoutId with the
// driver, and the default of the prefix field. The configuration of the
// application overrides them, as the defaults apply only where it has no
// value.
func (stdoutBundle) Config(bag flam.IBag) error {
	if err := bag.Set(NotifierConfigPath+"."+StdoutId, container.Bag{
		factory.ConfigFieldDriver: StdoutDriver,
	}); err != nil {
		return err
	}
	return bag.Set(StdoutDefaultPrefixConfigPath, "[stdout]")
}

// Register provides the creator in the creator group of the feature.
func (stdoutBundle) Register(a flam.IApp) error {
	return bundle.NewRegisterer(a).
		QueueProvider(newStdoutCreator, dig.Group(NotifierCreatorGroup)).
		Register()
}

// ---------------------------------------------------------------------
// The memory driver: package notifier/notifiers/memory.
// ---------------------------------------------------------------------

// MemoryDriver is the driver name of the memory notifiers.
const MemoryDriver = "example.notifier.notifiers.driver.memory"

// memoryNotifier keeps the messages, such as for the tests of the code
// sending them. It implements io.Closer: the factory closes it when it is
// removed, or when the factory closes.
type memoryNotifier struct {
	id       string
	mu       sync.Mutex
	messages []string
}

func (n *memoryNotifier) Id() string { return n.id }

func (n *memoryNotifier) Notify(_ context.Context, to, message string) error {
	n.mu.Lock()
	defer n.mu.Unlock()
	n.messages = append(n.messages, to+": "+message)
	return nil
}

// Messages returns the messages kept.
func (n *memoryNotifier) Messages() []string {
	n.mu.Lock()
	defer n.mu.Unlock()
	return append([]string(nil), n.messages...)
}

func (n *memoryNotifier) Close() error {
	fmt.Printf("   (memory notifier %q closed, dropping %d messages)\n", n.id, len(n.Messages()))
	return nil
}

// memoryCreator creates the memory notifiers.
type memoryCreator struct{}

func (memoryCreator) Accept(bag flam.IBag) bool {
	return bag.String(factory.ConfigFieldDriver) == MemoryDriver
}

func (memoryCreator) Create(bag flam.IBag) (INotifier, error) {
	return &memoryNotifier{id: bag.String(factory.ConfigFieldId)}, nil
}

// NewMemoryBundle returns the bundle of the memory driver. It configures
// no default notifier: the application configures its own.
func NewMemoryBundle() flam.IBundle {
	return memoryBundle{}
}

// memoryBundle is the memory driver bundle.
type memoryBundle struct{}

func (memoryBundle) Id() string { return "example.notifier.notifiers.memory" }

func (memoryBundle) Register(a flam.IApp) error {
	return bundle.NewRegisterer(a).
		QueueProvider(func() INotifierCreator { return memoryCreator{} }, dig.Group(NotifierCreatorGroup)).
		Register()
}

// ---------------------------------------------------------------------
// The drivers bundle: package notifier/notifiers.
// ---------------------------------------------------------------------

// NewNotifiersBundle returns the bundle registering every driver bundle,
// as translators.NewBundle registers every language of the translator.
// A bundle registering other bundles is the usual way to compose them.
func NewNotifiersBundle() flam.IBundle {
	return notifiersBundle{}
}

// notifiersBundle is the drivers bundle.
type notifiersBundle struct{}

func (notifiersBundle) Id() string { return "example.notifier.notifiers" }

func (notifiersBundle) Register(a flam.IApp) error {
	return bundle.NewRegisterer(a).
		QueueBundle(NewStdoutBundle()).
		QueueBundle(NewMemoryBundle()).
		Register()
}

// ---------------------------------------------------------------------
// The application.
// ---------------------------------------------------------------------

// config is the configuration of the application, given to app.New. It
// is the equivalent of this YAML:
//
//	example:
//	  notifier:
//	    notifiers:
//	      ops: {driver: example.notifier.notifiers.driver.stdout, prefix: "[ops]"}
//	      audit: {driver: example.notifier.notifiers.driver.memory}
//
// with the "stdout" notifier coming from the defaults of its driver.
func config() container.Bag {
	return container.Bag{
		NotifierConfigPath: container.Bag{
			"ops": container.Bag{
				factory.ConfigFieldDriver: StdoutDriver,
				StdoutConfigFieldPrefix:   "[ops]",
			},
			"audit": container.Bag{
				factory.ConfigFieldDriver: MemoryDriver,
			},
		},
	}
}

func main() {
	if err := demo(); err != nil {
		log.Fatal(err)
	}
	broken()
}

// demo registers the feature and its drivers on an application, then
// sends messages with the notifiers.
func demo() error {
	fmt.Println("1. registering the feature and its drivers")
	a := app.New(config())
	defer func() {
		fmt.Println("4. closing the application")
		if err := a.Close(); err != nil {
			log.Println("close:", err)
		}
	}()
	if err := a.RegisterBundle(NewNotifierBundle()); err != nil {
		return err
	}
	if err := a.RegisterBundle(NewNotifiersBundle()); err != nil {
		return err
	}

	fmt.Println("2. booting")
	if err := a.Boot(); err != nil {
		return err
	}

	fmt.Println("3. using the notifiers")
	return a.Invoke(use)
}

// broken shows the boot of an application whose configuration names a
// driver no creator accepts.
func broken() {
	// A configuration naming a driver no creator accepts fails the boot
	// of its application, thanks to the Boot of the feature bundle.
	fmt.Println("5. an application configuring an unknown driver")
	a := app.New(container.Bag{
		NotifierConfigPath: container.Bag{"sms": container.Bag{factory.ConfigFieldDriver: "sms"}},
	})
	defer func() { _ = a.Close() }()
	_ = a.RegisterBundle(NewNotifierBundle())
	_ = a.RegisterBundle(NewNotifiersBundle())
	if err := a.Boot(); errors.Is(err, factory.ErrNoCreator) {
		fmt.Println("   boot fails:", err)
	}
}

// use sends messages with the notifiers of the factory.
func use(f INotifierFactory) error {
	ctx := context.Background()
	fmt.Println("   available:", f.Available(), "stored:", f.Stored())

	for _, id := range []string{"stdout", "ops", "audit"} {
		n, err := f.Get(id)
		if err != nil {
			return err
		}
		if err := n.Notify(ctx, "ann", "the deploy is done"); err != nil {
			return err
		}
	}

	// The factory returns the very notifier it holds: the memory one
	// kept the message.
	n, _ := f.Get("audit")
	if memory, ok := n.(*memoryNotifier); ok {
		fmt.Println("   audit kept:", memory.Messages())
	}

	// A notifier created elsewhere can be stored under an id of its own.
	if err := f.Store("night", stdoutNotifier{id: "night", prefix: "[night]"}); err != nil {
		return err
	}
	night, _ := f.Get("night")
	return night.Notify(ctx, "bob", "you are on call")
}
