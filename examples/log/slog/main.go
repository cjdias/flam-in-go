// Command slog shows the bridge from the standard log/slog package to the
// logger of flam: the slogbridge bundle providing a *slog.Logger writing
// to the flam logger, and making it the default logger of log/slog, so
// that libraries logging with log/slog end up in the streams of flam; then
// a handler built directly, with a level changed at run time.
//
// Run it from the root of the repository:
//
//	go run ./examples/log/slog
//
// It needs no external service.
package main

import (
	"context"
	"fmt"
	stdlog "log"
	"log/slog"
	"time"

	"github.com/cjdias/flam-in-go/pkg/flam"
	"github.com/cjdias/flam-in-go/pkg/flam/app"
	"github.com/cjdias/flam-in-go/pkg/flam/container"
	"github.com/cjdias/flam-in-go/pkg/flam/factory"
	"github.com/cjdias/flam-in-go/pkg/flam/log"
	"github.com/cjdias/flam-in-go/pkg/flam/log/serializers/json"
	"github.com/cjdias/flam-in-go/pkg/flam/log/slogbridge"
	"github.com/cjdias/flam-in-go/pkg/flam/log/streams/console"
)

func main() {
	// The bridge is configured at the slogbridge paths, under
	// "flam.log.slog". The equivalent YAML is:
	//
	//	flam:
	//	  log:
	//	    flusher:
	//	      period: 0
	//	    slog:
	//	      channel: lib
	//	      level: debug
	//	      time_field: slog_time
	//	      set_default: true
	//	    streams:
	//	      console:
	//	        driver: flam.log.streams.driver.console
	//	        level: debug
	//	        channels: ["*"]
	//	        serializer: json
	values := container.Bag{}
	settings := map[string]any{
		log.FlusherPeriodConfigPath: 0, // the example flushes itself

		// the channel the records are signaled on, "slog" by default
		slogbridge.ChannelConfigPath: "lib",
		// the least level of the records handled, a flam level name,
		// "info" by default; "none" turns the logger off
		slogbridge.LevelConfigPath: "debug",
		// The flam logger stamps the entries with its own clock: the time
		// of the record is only kept, in the context, when a field is
		// named for it.
		slogbridge.TimeFieldConfigPath: "slog_time",
		// make the logger the default of log/slog when the app boots
		slogbridge.SetDefaultConfigPath: true,

		// The json serializer shows the groups of the records as nested
		// objects.
		log.StreamConfigPath + ".console": container.Bag{
			factory.ConfigFieldDriver:     console.Driver,
			console.ConfigFieldLevel:      "debug",
			console.ConfigFieldChannels:   []any{log.AllChannels},
			console.ConfigFieldSerializer: json.Id,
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
	// The bridge is not a core bundle: it is registered by the program.
	if err := a.RegisterBundle(slogbridge.NewBundle()); err != nil {
		stdlog.Fatal(err)
	}
	// keep the default logger of log/slog, to restore it at the end
	previous := slog.Default()
	defer slog.SetDefault(previous)

	// Booting makes the bridge the default logger of log/slog, as
	// set_default is true.
	if err := a.Boot(); err != nil {
		stdlog.Fatal(err)
	}

	err := a.Invoke(func(logger flam.ILogger, sl *slog.Logger) {
		fmt.Println("1. The functions of log/slog write to the flam logger, on the lib channel")
		slog.Info("cache warmed", "keys", 120)
		slog.Debug("debug records are handled too, as the level is debug")
		flush(logger)

		fmt.Println("\n2. Attributes, groups and WithAttrs become the context of the entry")
		// The *slog.Logger of the bundle is also in the container, for
		// the code taking it rather than using the default one.
		requests := sl.With("component", "http").WithGroup("request")
		requests.Warn("slow request",
			slog.String("method", "GET"),
			slog.Group("client", slog.String("ip", "10.0.0.7")),
			slog.Duration("took", 1500*time.Millisecond))
		flush(logger)

		fmt.Println("\n3. The levels of log/slog map to the flam levels")
		for _, level := range []slog.Level{slog.LevelDebug, slog.LevelInfo, slogbridge.LevelNotice,
			slog.LevelWarn, slog.LevelError, slogbridge.LevelFatal} {
			fmt.Printf("   slog %-7v -> flam %-7v -> slog %v\n",
				level, slogbridge.FlamLevel(level), slogbridge.SlogLevel(slogbridge.FlamLevel(level)))
		}
		// log/slog has no notice nor fatal level: the bridge declares
		// them, so that the flam levels can be logged.
		sl.Log(context.Background(), slogbridge.LevelNotice, "a notice, through log/slog")
		flush(logger)

		fmt.Println("\n4. A handler built directly, with its level changed at run time")
		// NewLogger builds a bridge of any flam.ILogger with options, such
		// as a channel per library. The level is read on every record, so
		// that a slog.LevelVar changes it while the program runs.
		var level slog.LevelVar
		level.Set(slog.LevelWarn)
		db := slogbridge.NewLogger(logger, &slogbridge.HandlerOptions{Channel: "db", Level: &level})
		db.Info("connected, but below the level: dropped")
		level.Set(slog.LevelInfo)
		db.Info("connected, now handled")
		flush(logger)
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
