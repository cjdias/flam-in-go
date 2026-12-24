// Command serializers shows the serializers of the logger of flam, which
// turn an entry into the line a stream writes: the stringify serializer,
// writing key=value text lines for humans, and the json serializer,
// writing JSON lines for log collectors, side by side, along with a
// serializer of a custom timestamp layout.
//
// Run it from the root of the repository:
//
//	go run ./examples/log/serializers
//
// It needs no external service. Each entry is written by three console
// streams, one per serializer, so that their outputs can be compared line
// by line.
package main

import (
	"errors"
	"fmt"
	stdlog "log"

	"github.com/cjdias/flam-in-go/pkg/flam"
	"github.com/cjdias/flam-in-go/pkg/flam/app"
	"github.com/cjdias/flam-in-go/pkg/flam/container"
	"github.com/cjdias/flam-in-go/pkg/flam/factory"
	"github.com/cjdias/flam-in-go/pkg/flam/log"
	"github.com/cjdias/flam-in-go/pkg/flam/log/serializers/json"
	"github.com/cjdias/flam-in-go/pkg/flam/log/serializers/stringify"
	"github.com/cjdias/flam-in-go/pkg/flam/log/streams/console"
)

func main() {
	// The serializers are described by the configuration at
	// log.SerializerConfigPath ("flam.log.serializers"), one entry per
	// serializer id. The serializer bundles already configure one
	// serializer each, of ids json.Id ("json") and stringify.Id
	// ("stringify"), with the default timestamp layout; more can be
	// added, such as one with another layout. A stream names its
	// serializer by id. The equivalent YAML is:
	//
	//	flam:
	//	  log:
	//	    flusher:
	//	      period: 0
	//	    serializers:
	//	      short:
	//	        driver: flam.log.serializers.driver.stringify
	//	        format: "15:04:05"
	//	    streams:
	//	      text:  {driver: flam.log.streams.driver.console, level: debug, channels: ["*"], serializer: stringify}
	//	      json:  {driver: flam.log.streams.driver.console, level: debug, channels: ["*"], serializer: json}
	//	      short: {driver: flam.log.streams.driver.console, level: debug, channels: ["*"], serializer: short}
	values := container.Bag{}
	settings := map[string]any{
		// the example flushes the logger itself, after each entry
		log.FlusherPeriodConfigPath: 0,

		// a stringify serializer writing the time of day only, a layout
		// of time.Time Format, such as for a terminal during development
		log.SerializerConfigPath + ".short": container.Bag{
			factory.ConfigFieldDriver:   stringify.Driver,
			stringify.ConfigFieldFormat: "15:04:05",
		},

		log.StreamConfigPath + ".text":  stream(stringify.Id),
		log.StreamConfigPath + ".json":  stream(json.Id),
		log.StreamConfigPath + ".short": stream("short"),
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
	if err := a.Boot(); err != nil {
		stdlog.Fatal(err)
	}

	err := a.Invoke(func(logger flam.ILogger, serializers flam.ILogSerializerFactory) {
		// The serializers configured, available to the streams. The
		// stream factory took those of its streams from this factory.
		fmt.Println("serializers configured:", serializers.Available())

		fmt.Println("\n1. A message alone: timestamp, level in upper case, message")
		logger.BroadcastInfo("service started")
		flush(logger)

		fmt.Println("\n2. The context: key order, the channel of a signaled entry")
		// The context is a bag of any values. The stringify serializer
		// writes them as key=value pairs in key order, the json
		// serializer as the members of the object, along with the time,
		// level and message fields, which win over context values of the
		// same keys. A signaled entry carries its channel in the context,
		// at log.ContextFieldChannel ("channel").
		logger.SignalWarning("orders", "order delayed", container.Bag{"order": 42, "delay": "2h"})
		flush(logger)

		fmt.Println("\n3. Nested bags and errors")
		// A nested bag becomes dotted keys for stringify ("db.host=...")
		// and a nested object for json. An error becomes its message, as
		// encoding/json would write most errors as an empty object.
		logger.BroadcastError("query failed", container.Bag{
			"db":    container.Bag{"host": "primary", "port": 5432},
			"error": errors.New("connection reset"),
		})
		flush(logger)

		fmt.Println("\n4. Quoting: values holding spaces, quotes or newlines")
		// stringify quotes such values, as strconv.Quote does, so that an
		// entry is always one line no value can split or forge pairs in;
		// json escapes them as JSON does.
		logger.BroadcastNotice(`user said "hi"`, container.Bag{
			"comment": "two words",
			"note":    "line one\nline two",
			"empty":   "",
		})
		flush(logger)

		fmt.Println("\n5. Several contexts are merged, the later ones winning")
		base := container.Bag{"service": "api", "region": "eu"}
		logger.BroadcastInfo("request served", base, container.Bag{"region": "us", "status": 200})
		flush(logger)
	})
	if err != nil {
		stdlog.Fatal(err)
	}
}

// stream returns the configuration of a console stream writing every
// entry, of every channel, with the serializer of the id.
func stream(serializer string) container.Bag {
	return container.Bag{
		factory.ConfigFieldDriver:     console.Driver,
		console.ConfigFieldLevel:      flam.LogDebug, // a flam.LogLevel is accepted too
		console.ConfigFieldChannels:   []any{log.AllChannels},
		console.ConfigFieldSerializer: serializer,
	}
}

// flush writes the entries kept by the logger to the streams, each stream
// writing them in turn, in stream id order.
func flush(logger flam.ILogger) {
	if err := logger.Flush(); err != nil {
		stdlog.Println("flush:", err)
	}
}
