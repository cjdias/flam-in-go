// Command lazy shows how the connections of the mongo feature reach their
// deployment: a connection is created without waiting for it, the client
// monitoring it in the background, so that an unreachable deployment
// fails the operations, and Ping, within the server selection timeout,
// rather than the creation; unless the connection asks to be pinged when
// created, failing then. It also shows the configuration errors.
//
// Run it from the root of the repository:
//
//	go run ./examples/mongo/lazy
//
// It needs no external service: it connects to a port nobody listens on,
// on purpose. The crud example shows a connection to a real deployment.
package main

import (
	"context"
	"errors"
	"fmt"
	"log"
	"time"

	gomongo "go.mongodb.org/mongo-driver/v2/mongo"

	"github.com/cjdias/flam-in-go/pkg/flam"
	"github.com/cjdias/flam-in-go/pkg/flam/app"
	"github.com/cjdias/flam-in-go/pkg/flam/container"
	"github.com/cjdias/flam-in-go/pkg/flam/factory"
	"github.com/cjdias/flam-in-go/pkg/flam/mongo"
	"github.com/cjdias/flam-in-go/pkg/flam/mongo/connections/standard"
)

// unreachable is the URI of a deployment nobody listens on: port 1 of the
// local host, reached directly rather than discovering a replica set.
const unreachable = "mongodb://127.0.0.1:1/?directConnection=true"

func main() {
	if err := run(); err != nil {
		log.Fatal(err)
	}
}

// run holds the example, so that its deferred cleanups run before main
// exits, even on failure.
func run() error {
	// Three connections to the unreachable deployment. As YAML:
	//
	//	flam:
	//	  mongo:
	//	    connections:
	//	      lazy:
	//	        driver: flam.mongo.connections.driver.standard
	//	        uri: mongodb://127.0.0.1:1/?directConnection=true
	//	        database: shop
	//	        app_name: flam-example
	//	        server_selection_timeout: 300ms
	//	        connect_timeout: 300ms
	//	      eager:
	//	        driver: flam.mongo.connections.driver.standard
	//	        uri: mongodb://127.0.0.1:1/?directConnection=true
	//	        server_selection_timeout: 300ms
	//	        ping: true
	//	      invalid:
	//	        driver: flam.mongo.connections.driver.standard
	//	        max_pool_size: -1
	a := app.New(container.Bag{
		"flam": container.Bag{
			"mongo": container.Bag{
				"connections": container.Bag{
					"lazy": container.Bag{
						factory.ConfigFieldDriver: standard.Driver,
						// The connection string, which may hold the
						// credentials and any client option; the fields
						// below take precedence over the options of the
						// URI.
						standard.ConfigFieldURI: unreachable,
						// The default database of the connection, the
						// one Database returns, "flam" unless given.
						standard.ConfigFieldDatabase: "shop",
						// The name of the application, sent to the
						// deployment and shown in its logs.
						standard.ConfigFieldAppName: "flam-example",
						// The time an operation, Ping included, waits for
						// a suitable server: 30s by default, short here
						// so that the example ends quickly.
						standard.ConfigFieldServerSelectionTimeout: "300ms",
						standard.ConfigFieldConnectTimeout:         "300ms",
					},
					"eager": container.Bag{
						factory.ConfigFieldDriver:                  standard.Driver,
						standard.ConfigFieldURI:                    unreachable,
						standard.ConfigFieldServerSelectionTimeout: "300ms",
						// The creation pings the deployment, failing when
						// it cannot be reached within the server
						// selection timeout, so that a service refuses to
						// start without its database.
						standard.ConfigFieldPing: true,
					},
					"invalid": container.Bag{
						factory.ConfigFieldDriver: standard.Driver,
						// A pool size cannot be negative.
						standard.ConfigFieldMaxPoolSize: -1,
					},
				},
			},
		},
	})
	defer func() {
		// Closing the application closes the connection factory, which
		// disconnects the clients, waiting for their operations under way
		// for their close timeout at most, 10s unless configured.
		if err := a.Close(); err != nil {
			log.Println("close:", err)
		}
	}()

	// The mongo feature is opt-in: its bundle provides the connection
	// factory, and the standard bundle its driver.
	for _, b := range []flam.IBundle{mongo.NewBundle(), standard.NewBundle()} {
		if err := a.RegisterBundle(b); err != nil {
			return err
		}
	}

	return a.Invoke(func(connections flam.IMongoConnectionFactory) error {
		fmt.Println("1. The configured connections:", connections.Available())

		// The creation does not reach the deployment: it succeeds.
		start := time.Now()
		conn, err := connections.Get("lazy")
		if err != nil {
			return err
		}
		fmt.Printf("2. Connection %q created in %s, its default database %q\n",
			conn.Id(), time.Since(start).Round(time.Millisecond), conn.Database().Name())

		// Ping, as an operation would, waits for a server up to the
		// server selection timeout, or the end of its context, then
		// fails. A health check of the health feature calls Ping, with
		// the deadline of the check.
		start = time.Now()
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if err := conn.Ping(ctx); err != nil {
			fmt.Printf("3. Ping failed after %s: %.80s...\n", time.Since(start).Round(100*time.Millisecond), err)
		}

		// The client is the one of the official driver, shared by every
		// consumer of the connection, for the APIs flam does not wrap.
		fmt.Println("4. The client of the driver is at hand:", conn.Client() != nil)

		// The eager connection pings at creation, failing with the error
		// of the ping, a server selection timeout of the driver, as
		// gomongo.IsTimeout tells. The creation fails with
		// standard.ErrConnect when the driver refuses the client options,
		// such as an URI it cannot parse.
		if _, err := connections.Get("eager"); gomongo.IsTimeout(err) {
			fmt.Printf("5. The eager connection failed to be created: %.90s...\n", err)
		}

		// An invalid field fails with standard.ErrInvalidField, the
		// field in the context of the error.
		if _, err := connections.Get("invalid"); errors.Is(err, standard.ErrInvalidField) {
			fmt.Println("6. The invalid connection failed to be created:", err)
		}
		return nil
	})
}
