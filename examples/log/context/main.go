// Command context shows the context logger of flam and the way its
// entries are kept and flushed: a context extractor adding the request id
// of a context.Context to every entry logged with it, the limit of the
// entries kept between two flushes, a stream of the program itself stored
// in the stream factory, and the periodic flusher, turned on while the
// program runs.
//
// Run it from the root of the repository:
//
//	go run ./examples/log/context
//
// It needs no external service.
package main

import (
	"context"
	"fmt"
	stdlog "log"
	"slices"
	"sync"
	"time"

	"go.uber.org/dig"

	"github.com/cjdias/flam-in-go/pkg/flam"
	"github.com/cjdias/flam-in-go/pkg/flam/app"
	"github.com/cjdias/flam-in-go/pkg/flam/container"
	"github.com/cjdias/flam-in-go/pkg/flam/factory"
	"github.com/cjdias/flam-in-go/pkg/flam/log"
	"github.com/cjdias/flam-in-go/pkg/flam/log/streams/console"
)

// requestIdKey is the key of the request id in a context.Context, as a
// middleware of an HTTP server would store it.
type requestIdKey struct{}

// requestIdExtractor is a flam.ILogContextExtractor: the logger calls it
// for every entry given with a context, and merges the fields it returns
// into the context of the entry. The log bundle provides one already,
// extracting the ids of the OpenTelemetry trace and span of the context;
// this one adds the request id, so that every entry logged while serving
// a request can be found by it, without each call passing it.
type requestIdExtractor struct{}

// compile time check that requestIdExtractor implements the contract
var _ flam.ILogContextExtractor = requestIdExtractor{}

// Extract returns the request id held by the context, or nil when it
// holds none. It may be called concurrently, with a nil context too.
func (requestIdExtractor) Extract(ctx context.Context) flam.IBag {
	if ctx == nil {
		return nil
	}
	id, ok := ctx.Value(requestIdKey{}).(string)
	if !ok {
		return nil
	}
	return container.Bag{"request_id": id}
}

// recorder is a flam.ILogStream of the program: a stream need not come
// from a driver, any value implementing the contract can be stored in the
// stream factory, and the logger writes to every stream stored there. It
// records the messages it is given, and tells on written each time a
// flush wrote to it, so that the example waits for the periodic flusher
// without sleeping.
type recorder struct {
	mu       sync.Mutex
	messages []string
	written  chan struct{}
}

// compile time check that *recorder implements ILogStream
var _ flam.ILogStream = (*recorder)(nil)

func (r *recorder) Id() string                   { return "recorder" }
func (r *recorder) Close() error                 { return nil }
func (r *recorder) GetLevel() flam.LogLevel      { return flam.LogDebug }
func (r *recorder) SetLevel(flam.LogLevel) error { return nil }
func (r *recorder) HasChannel(string) bool       { return true }
func (r *recorder) ListChannels() []string       { return []string{log.AllChannels} }
func (r *recorder) AddChannel(string) error      { return nil }
func (r *recorder) RemoveChannel(string) error   { return nil }
func (r *recorder) RemoveAllChannels() error     { return nil }

// Signal records the entry: this stream listens to every channel.
func (r *recorder) Signal(ts time.Time, level flam.LogLevel, _, message string, ctx ...flam.IBag) error {
	return r.Broadcast(ts, level, message, ctx...)
}

// Broadcast records the message and tells the example about it, without
// blocking when nobody waits.
func (r *recorder) Broadcast(_ time.Time, _ flam.LogLevel, message string, _ ...flam.IBag) error {
	r.mu.Lock()
	r.messages = append(r.messages, message)
	r.mu.Unlock()
	select {
	case r.written <- struct{}{}:
	default:
	}
	return nil
}

// recorded returns the messages recorded so far.
func (r *recorder) recorded() []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return slices.Clone(r.messages)
}

func main() {
	// The equivalent YAML is:
	//
	//	flam:
	//	  log:
	//	    flusher:
	//	      period: 0
	//	    max_entries: 3
	//	    streams:
	//	      console:
	//	        driver: flam.log.streams.driver.console
	//	        level: debug
	//	        channels: ["*"]
	values := container.Bag{}
	settings := map[string]any{
		// no periodic flush to start with: step 4 turns it on
		log.FlusherPeriodConfigPath: 0,

		// The logger keeps at most three entries between two flushes,
		// dropping the oldest beyond, so that a logger nobody flushes, or
		// a burst of entries, cannot use all the memory. It is read when
		// the logger is created; the default is 10000.
		log.MaxEntriesConfigPath: 3,

		log.StreamConfigPath + ".console": container.Bag{
			factory.ConfigFieldDriver:   console.Driver,
			console.ConfigFieldLevel:    "debug",
			console.ConfigFieldChannels: []any{log.AllChannels},
		},
	}
	for path, value := range settings {
		if err := values.Set(path, value); err != nil {
			stdlog.Fatal(err)
		}
	}

	a := app.New(values)
	defer func() {
		if err := a.Close(); err != nil {
			stdlog.Println("close:", err)
		}
	}()

	// The extractor is provided in the log.ContextExtractorGroup group,
	// whose values the logger collects when it is created: it must be
	// provided before the logger is first taken from the container.
	if err := a.Provide(
		func() flam.ILogContextExtractor { return requestIdExtractor{} },
		dig.Group(log.ContextExtractorGroup),
	); err != nil {
		stdlog.Fatal(err)
	}
	if err := a.Boot(); err != nil {
		stdlog.Fatal(err)
	}

	// The logger is provided as both the flam.ILogger and the
	// flam.IContextLogger of the container: code needing the context
	// methods asks for the latter.
	err := a.Invoke(func(logger flam.IContextLogger, cfg flam.IConfig, streams flam.ILogStreamFactory) error {
		fmt.Println("1. Entries logged with a context carry its request id")
		ctx := context.WithValue(context.Background(), requestIdKey{}, "req-7f3a")
		logger.SignalInfoContext(ctx, "http", "request received", container.Bag{"path": "/orders"})
		// The contexts given along win over the extracted fields.
		logger.SignalWarningContext(ctx, "http", "request id overridden",
			container.Bag{"request_id": "given-along"})
		// A context without request id, or a nil one, adds nothing; the
		// methods without context are those of flam.ILogger.
		logger.BroadcastInfoContext(context.Background(), "no request id here")
		flush(logger)

		fmt.Println("\n2. Beyond max_entries, the oldest entries are dropped, and a warning tells how many")
		for i := 1; i <= 5; i++ {
			logger.BroadcastInfo(fmt.Sprintf("entry %d of 5", i))
		}
		// The flush writes the three newest entries, then a warning whose
		// context holds the count at log.ContextFieldDropped.
		flush(logger)

		fmt.Println("\n3. A stream of the program, stored in the stream factory")
		rec := &recorder{written: make(chan struct{}, 1)}
		if err := streams.Store(rec.Id(), rec); err != nil {
			return err
		}
		fmt.Println("   streams:", streams.Stored())

		fmt.Println("\n4. Turning the periodic flusher on while the program runs")
		// The log bundle observes log.FlusherPeriodConfigPath and restarts
		// its flusher trigger when it changes, such as on a reload of a
		// configuration source, or a Set as here.
		if err := cfg.Set(log.FlusherPeriodConfigPath, "50ms"); err != nil {
			return err
		}
		logger.BroadcastNoticeContext(ctx, "flushed by the flusher, not by the example")
		// No Flush call: the entry is written once the period elapses,
		// which the recorder tells, the console stream writing it first,
		// as the streams are written in id order.
		select {
		case <-rec.written:
			fmt.Println("   the recorder was written to:", rec.recorded())
		case <-time.After(5 * time.Second):
			return fmt.Errorf("the flusher did not flush")
		}
		return nil
	})
	if err != nil {
		stdlog.Fatal(err)
	}
}

// flush writes the entries kept by the logger to the streams.
func flush(logger flam.ILogger) {
	if err := logger.Flush(); err != nil {
		stdlog.Println("flush:", err)
	}
}
