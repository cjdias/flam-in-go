// Command console shows the logger of flam writing to console streams:
// how a stream is configured, how its level filters the entries, how
// channels separate the entries signaled by the parts of a program from
// those broadcast to every stream, how to write to the standard error,
// and how to change a stream while the program runs.
//
// Run it from the root of the repository:
//
//	go run ./examples/log/console
//
// It needs no external service. The periodic flush of the logger is
// disabled and the example flushes it itself after each step, so that the
// entries written by the streams appear right under the step printing
// them.
package main

import (
	"fmt"
	stdlog "log"

	"github.com/cjdias/flam-in-go/pkg/flam"
	"github.com/cjdias/flam-in-go/pkg/flam/app"
	"github.com/cjdias/flam-in-go/pkg/flam/container"
	"github.com/cjdias/flam-in-go/pkg/flam/factory"
	"github.com/cjdias/flam-in-go/pkg/flam/log"
	"github.com/cjdias/flam-in-go/pkg/flam/log/streams/console"
)

func main() {
	// The streams are described by the configuration at
	// log.StreamConfigPath ("flam.log.streams"), one entry per stream id,
	// whose "driver" field (factory.ConfigFieldDriver) names the driver
	// creating it. The log bundle creates them all when the application
	// boots. The equivalent YAML is:
	//
	//	flam:
	//	  log:
	//	    flusher:
	//	      period: 0
	//	    streams:
	//	      app:
	//	        driver: flam.log.streams.driver.console
	//	        level: info
	//	        channels: [orders]
	//	      errors:
	//	        driver: flam.log.streams.driver.console
	//	        level: error
	//	        channels: ["*"]
	//	        output: stderr
	values := container.Bag{}
	settings := map[string]any{
		// A period of zero disables the periodic flush: the logger keeps
		// its entries in memory until Flush is called, or until the
		// application closes, which flushes it a last time. Real programs
		// keep the default of one second, so that the entries are written
		// without the code having to think about it.
		log.FlusherPeriodConfigPath: 0,

		// The "app" stream writes to the standard output, the default of
		// console.ConfigFieldOutput, with the stringify serializer, the
		// default of console.ConfigFieldSerializer. It keeps the entries
		// of level info or more severe (console.ConfigFieldLevel, a level
		// name or number), the broadcast ones and those signaled on the
		// "orders" channel only.
		log.StreamConfigPath + ".app": container.Bag{
			factory.ConfigFieldDriver:   console.Driver,
			console.ConfigFieldLevel:    "info",
			console.ConfigFieldChannels: []any{"orders"},
		},

		// The "errors" stream listens to every channel, log.AllChannels
		// ("*"), but keeps the errors and fatal entries only, and writes
		// them to the standard error, as an operator would want the
		// failures of every part of the program in one place.
		log.StreamConfigPath + ".errors": container.Bag{
			factory.ConfigFieldDriver:   console.Driver,
			console.ConfigFieldLevel:    "error",
			console.ConfigFieldChannels: []any{log.AllChannels},
			console.ConfigFieldOutput:   console.OutputStderr,
		},
	}
	for path, value := range settings {
		if err := values.Set(path, value); err != nil {
			stdlog.Fatal(err)
		}
	}

	// app.New registers the core bundles, among which the logger, its
	// serializers (json and stringify) and its stream drivers (console,
	// file, rotating file, syslog and otlp), so that no bundle needs to be
	// registered to log.
	a := app.New(values)
	defer func() {
		if err := a.Close(); err != nil {
			stdlog.Println("close:", err)
		}
	}()

	// Booting creates the streams of the configuration: a stream that
	// cannot be created, such as one of an unknown driver, fails the boot,
	// so that a broken logging configuration is seen at once.
	if err := a.Boot(); err != nil {
		stdlog.Fatal(err)
	}

	// The logger is the flam.ILogger of the container. The stream factory,
	// flam.ILogStreamFactory, holds the streams it writes to.
	err := a.Invoke(func(logger flam.ILogger, streams flam.ILogStreamFactory) error {
		fmt.Println("streams created at boot:", streams.Stored())

		// The "errors" stream writes to the standard error: run the
		// example with 2>/dev/null to see its lines disappear.
		fmt.Println("\n1. Broadcast: every stream keeping the level writes the entry")
		logger.BroadcastInfo("service started", container.Bag{"version": "1.2.0"})
		logger.BroadcastError("disk almost full", container.Bag{"free": "2%"})
		flush(logger)

		fmt.Println("\n2. Signal: only the streams listening to the channel write the entry")
		// "app" listens to "orders", "errors" to every channel, at the
		// error level, so this info entry is written by "app" only.
		logger.SignalInfo("orders", "order created", container.Bag{"order": 42})
		// No stream listens to "billing" at the info level: dropped.
		logger.SignalInfo("billing", "invoice sent", container.Bag{"invoice": 7})
		// "errors" listens to every channel: it writes this one, and the
		// stringify serializer adds the channel to the context.
		logger.SignalError("billing", "payment refused", container.Bag{"invoice": 7})
		flush(logger)

		fmt.Println("\n3. Levels: entries less severe than the level of a stream are dropped")
		// debug is less severe than info: no stream writes it.
		logger.SignalDebug("orders", "order validated", container.Bag{"order": 42})
		logger.SignalWarning("orders", "order delayed", container.Bag{"order": 42})
		// Signal and Broadcast also take the level as a value, such as one
		// read from a request, which flam.LogLevel From resolves from a
		// name or a number, whatever its case.
		level := flam.LogNone.From("NOTICE")
		fmt.Println("   LogLevel From(\"NOTICE\") =", level, "From(2) =", flam.LogNone.From(2),
			"From(\"loud\", info) =", flam.LogNone.From("loud", flam.LogInfo))
		logger.Signal(level, "orders", "order shipped", container.Bag{"order": 42})
		flush(logger)

		fmt.Println("\n4. Changing a stream while the program runs")
		// The streams are taken from the factory by id, such as from an
		// administration endpoint turning the debug entries on.
		app, err := streams.Get("app")
		if err != nil {
			return err
		}
		if err := app.SetLevel(flam.LogDebug); err != nil {
			return err
		}
		if err := app.AddChannel("billing"); err != nil {
			return err
		}
		fmt.Println("   app: level", app.GetLevel(), "channels", app.ListChannels())
		logger.SignalDebug("orders", "order validated", container.Bag{"order": 43})
		logger.SignalInfo("billing", "invoice sent", container.Bag{"invoice": 8})
		flush(logger)

		fmt.Println("\n5. Removing a stream from the factory closes it, and the logger stops writing to it")
		if err := streams.Remove("errors"); err != nil {
			return err
		}
		fmt.Println("   streams left:", streams.Stored())
		logger.BroadcastFatal("this goes to the app stream only")
		// The fatal level is a severity like the others: logging at that
		// level neither flushes the logger nor stops the program.
		flush(logger)

		fmt.Println("\n6. Entries kept but not flushed are written when the application closes")
		logger.BroadcastNotice("service stopping")
		return nil
	})
	if err != nil {
		stdlog.Fatal(err)
	}
	fmt.Println("   (closing the application)")
}

// flush writes the entries kept by the logger to the streams. Flush
// returns the errors of the streams that failed to write, joined.
func flush(logger flam.ILogger) {
	if err := logger.Flush(); err != nil {
		stdlog.Println("flush:", err)
	}
}
