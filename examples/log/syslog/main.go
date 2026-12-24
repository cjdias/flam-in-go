//go:build !windows && !plan9

// Command syslog shows the syslog stream of the logger of flam, sending
// each entry it keeps to a syslog daemon, with the priority of its level
// in the facility of the stream, and the tag of the stream.
//
// Run it from the root of the repository:
//
//	go run ./examples/log/syslog
//
// It needs no external service: the example listens itself on a local UDP
// port, standing for the syslog daemon, and prints the messages it
// receives. Without the network and address fields, a stream sends to the
// local daemon of the machine instead, through its unix socket.
//
// The syslog stream relies on the log/syslog package, which Go does not
// provide on windows and plan9: the stream driver is not registered there,
// and this example, constrained by its build tag, does not build there.
package main

import (
	"errors"
	"fmt"
	stdlog "log"
	"net"
	"strings"
	"time"

	"github.com/cjdias/flam-in-go/pkg/flam"
	"github.com/cjdias/flam-in-go/pkg/flam/app"
	"github.com/cjdias/flam-in-go/pkg/flam/container"
	"github.com/cjdias/flam-in-go/pkg/flam/factory"
	"github.com/cjdias/flam-in-go/pkg/flam/log"
	"github.com/cjdias/flam-in-go/pkg/flam/log/streams/syslog"
)

func main() {
	if err := run(); err != nil {
		stdlog.Fatal(err)
	}
}

// run is the example, returning its failure, so that the deferred calls
// happen before the program exits.
func run() error {
	// the "daemon": a UDP socket on a free local port
	daemon, err := net.ListenPacket("udp", "127.0.0.1:0")
	if err != nil {
		return err
	}
	defer func() { _ = daemon.Close() }()
	fmt.Println("the daemon listens on", daemon.LocalAddr())

	// The equivalent YAML is:
	//
	//	flam:
	//	  log:
	//	    flusher:
	//	      period: 0
	//	    streams:
	//	      syslog:
	//	        driver: flam.log.streams.driver.syslog
	//	        network: udp
	//	        address: 127.0.0.1:51400
	//	        facility: local0
	//	        tag: orders-api
	//	        level: info
	//	        channels: [orders]
	values := container.Bag{}
	settings := map[string]any{
		log.FlusherPeriodConfigPath: 0, // the example flushes itself

		log.StreamConfigPath + ".syslog": container.Bag{
			factory.ConfigFieldDriver: syslog.Driver,
			// The network and address of the daemon, as given to
			// net.Dial, such as "tcp" or "unixgram"; an empty network
			// stands for the local daemon.
			syslog.ConfigFieldNetwork: "udp",
			syslog.ConfigFieldAddress: daemon.LocalAddr().String(),
			// The facility of the messages, "user" by default, local0 to
			// local7 being those left to the applications.
			syslog.ConfigFieldFacility: "local0",
			// The tag of the messages, the name of the program by
			// default.
			syslog.ConfigFieldTag:      "orders-api",
			syslog.ConfigFieldLevel:    "info",
			syslog.ConfigFieldChannels: []any{"orders"},
			// The serializer writes the message after the syslog header:
			// stringify unless set, json for a daemon forwarding to a log
			// collector.
		},
	}
	for path, value := range settings {
		if err := values.Set(path, value); err != nil {
			return err
		}
	}

	a := app.New(values)
	defer func() {
		if err := a.Close(); err != nil {
			stdlog.Println("close:", err)
		}
	}()
	// Booting creates the stream, which connects to its daemon at once: a
	// daemon that cannot be reached fails the boot.
	if err := a.Boot(); err != nil {
		return err
	}

	err = a.Invoke(func(logger flam.ILogger) error {
		fmt.Println("\nlogging four entries, three of which the stream keeps")
		logger.SignalInfo("orders", "order created", container.Bag{"order": 42})
		logger.SignalDebug("orders", "below the level of the stream: dropped")
		logger.BroadcastWarning("disk almost full", container.Bag{"free": "2%"})
		logger.BroadcastError("payment service down")
		return logger.Flush()
	})
	if err != nil {
		return err
	}

	// Each message starts with its priority between angle brackets: the
	// facility times 8 plus the severity, so 16*8+6 = 134 for an info
	// entry of local0. The levels map to the severities fatal: crit,
	// error: err, warning: warning, notice: notice, info: info and
	// debug: debug.
	fmt.Println("\nthe daemon received:")
	buf := make([]byte, 4096)
	for range 3 {
		if err := daemon.SetReadDeadline(time.Now().Add(5 * time.Second)); err != nil {
			return err
		}
		n, _, err := daemon.ReadFrom(buf)
		if err != nil {
			return errors.Join(errors.New("no message received"), err)
		}
		// log/syslog ends each message with a newline
		fmt.Println("  ", strings.TrimSpace(string(buf[:n])))
	}
	return nil
}
