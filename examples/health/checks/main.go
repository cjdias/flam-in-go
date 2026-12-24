// Command checks walks through every health check driver of flam,
// configured rather than written: database, redis, disk, http, broker and
// kennel. Each is a few lines of configuration naming the resource it
// checks, created by the check factory and added to the registry when the
// application boots.
//
// Run it from the root of the repository:
//
//	go run ./examples/health/checks
//
// It needs no external service: the database is a SQLite file in a
// temporary directory, removed at the end, the Redis server is in-process
// (the mini driver, over miniredis), the disk is in memory, and the HTTP
// services are httptest servers started by the example.
package main

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"

	"github.com/cjdias/flam-in-go/pkg/flam"
	"github.com/cjdias/flam-in-go/pkg/flam/app"
	"github.com/cjdias/flam-in-go/pkg/flam/broker"
	"github.com/cjdias/flam-in-go/pkg/flam/broker/brokers"
	brokerredis "github.com/cjdias/flam-in-go/pkg/flam/broker/brokers/redis"
	"github.com/cjdias/flam-in-go/pkg/flam/client"
	"github.com/cjdias/flam-in-go/pkg/flam/client/breakers"
	"github.com/cjdias/flam-in-go/pkg/flam/client/clients"
	clientstandard "github.com/cjdias/flam-in-go/pkg/flam/client/clients/standard"
	"github.com/cjdias/flam-in-go/pkg/flam/container"
	"github.com/cjdias/flam-in-go/pkg/flam/database"
	"github.com/cjdias/flam-in-go/pkg/flam/database/configs"
	"github.com/cjdias/flam-in-go/pkg/flam/database/dialects"
	"github.com/cjdias/flam-in-go/pkg/flam/database/dialects/sqlite"
	"github.com/cjdias/flam-in-go/pkg/flam/disk/disks/memory"
	"github.com/cjdias/flam-in-go/pkg/flam/factory"
	"github.com/cjdias/flam-in-go/pkg/flam/health"
	"github.com/cjdias/flam-in-go/pkg/flam/health/checks"
	checkbroker "github.com/cjdias/flam-in-go/pkg/flam/health/checks/broker"
	checkdatabase "github.com/cjdias/flam-in-go/pkg/flam/health/checks/database"
	checkdisk "github.com/cjdias/flam-in-go/pkg/flam/health/checks/disk"
	checkhttp "github.com/cjdias/flam-in-go/pkg/flam/health/checks/http"
	checkkennel "github.com/cjdias/flam-in-go/pkg/flam/health/checks/kennel"
	checkredis "github.com/cjdias/flam-in-go/pkg/flam/health/checks/redis"
	"github.com/cjdias/flam-in-go/pkg/flam/redis"
	"github.com/cjdias/flam-in-go/pkg/flam/redis/connections"
	"github.com/cjdias/flam-in-go/pkg/flam/redis/connections/mini"
	"github.com/cjdias/flam-in-go/pkg/flam/watchdog"
)

func main() {
	if err := run(); err != nil {
		log.Fatal(err)
	}
}

// run holds the body of the example, so that its deferred calls, such as
// the removal of the temporary directory, run before the program exits,
// which log.Fatal in main would skip.
func run() error {
	// The SQLite database lives in a temporary directory, removed at the
	// end of the example.
	dir, err := os.MkdirTemp("", "flam-health-checks-")
	if err != nil {
		return err
	}
	defer func() { _ = os.RemoveAll(dir) }()

	// Two HTTP services the application depends on: "search" answers
	// 200, while "legacy" answers 503, as a service being down would.
	search := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	defer search.Close()
	legacy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusServiceUnavailable)
	}))
	defer legacy.Close()

	a := app.New(configuration(dir, search.URL, legacy.URL))
	defer func() {
		if err := a.Close(); err != nil {
			log.Println("close:", err)
		}
	}()

	// app.New registers the core bundles only, the disks among them.
	// Every other feature a check reaches is registered here: a check of
	// a feature not registered fails to be created, failing the boot.
	// (full.New registers them all at once, at the cost of a bigger
	// binary.)
	for _, b := range []flam.IBundle{
		// the database connections, their gorm configs and SQL dialects
		database.NewBundle(), configs.NewBundle(), dialects.NewBundle(),
		// the redis connections and their drivers, mini among them
		redis.NewBundle(), connections.NewBundle(),
		// the brokers and their drivers, the redis one among them
		broker.NewBundle(), brokers.NewBundle(),
		// the outgoing HTTP clients and circuit breakers
		client.NewBundle(), clients.NewBundle(), breakers.NewBundle(),
		// the kennel of the long running processes
		watchdog.NewBundle(),
		// the health registry and check factory, then every check driver
		health.NewBundle(), checks.NewBundle(),
	} {
		if err := a.RegisterBundle(b); err != nil {
			return err
		}
	}

	// Booting creates every configured check, through its driver, and
	// adds it to the registry. A driver only checks its configuration
	// then: the resource it checks, such as the database connection, is
	// taken from its factory, and so opened, on the first run of the
	// check, so a boot never waits for a backend.
	fmt.Println("1. booting: the configured checks are added to the registry")
	if err := a.Boot(); err != nil {
		return err
	}

	return a.Invoke(func(registry flam.IHealthRegistry, disks flam.IDiskFactory) error {
		fmt.Println("   checks:", registry.Available())

		// The "uploads" check stats /uploads on the memory disk: create
		// it, as the application would have, so that the check passes.
		fs, err := disks.Get(memory.Id)
		if err != nil {
			return err
		}
		if err := fs.MkdirAll("/uploads", 0o750); err != nil {
			return err
		}

		ctx := context.Background()

		// 2. The liveness probe only runs the checks of the liveness
		// kind, or both. Every driver defaults to readiness, as a backend
		// that does not answer makes the program unable to serve rather
		// than broken; "cache" sets its kind to both.
		fmt.Println("2. liveness probe")
		printJSON(registry.Liveness(ctx))

		// 3. The readiness probe runs the others. "legacy" (503) and
		// "reports" (a missing path) are down, so the probe is down. The
		// report marshals to the JSON the endpoints serve.
		fmt.Println("3. readiness probe")
		printJSON(registry.Readiness(ctx))
		return nil
	})
}

// configuration returns the configuration of the example: the resources
// the checks reach, then the checks themselves. The equivalent YAML is:
//
//	flam:
//	  database:
//	    dialects:
//	      main: {driver: flam.database.dialects.driver.sqlite, path: <dir>/app.db}
//	    connections:
//	      main: {dialect: main}
//	  redis:
//	    connections:
//	      cache: {driver: flam.redis.connections.driver.mini}
//	  broker:
//	    brokers:
//	      events: {driver: flam.broker.brokers.driver.redis, connection: cache}
//	  client:
//	    clients:
//	      search: {driver: flam.client.clients.driver.standard, base_url: <search>}
//	  health:
//	    checks:
//	      main:    {driver: flam.health.checks.driver.database}
//	      cache:   {driver: flam.health.checks.driver.redis, kind: both}
//	      uploads: {driver: flam.health.checks.driver.disk, disk: memory, path: /uploads}
//	      reports: {driver: flam.health.checks.driver.disk, disk: memory, path: /reports}
//	      search:  {driver: flam.health.checks.driver.http, client: search, url: /health}
//	      legacy:  {driver: flam.health.checks.driver.http, url: <legacy>, timeout: 1s}
//	      events:  {driver: flam.health.checks.driver.broker}
//	      servers: {driver: flam.health.checks.driver.kennel}
func configuration(dir, searchURL, legacyURL string) flam.IBag {
	values := container.Bag{}
	for path, value := range map[string]any{
		// A SQLite dialect on a file, and the connection using it.
		database.DialectConfigPath + ".main": container.Bag{
			factory.ConfigFieldDriver: sqlite.Driver,
			sqlite.ConfigFieldPath:    filepath.Join(dir, "app.db"),
		},
		database.ConnectionConfigPath + ".main": container.Bag{
			database.ConfigFieldDialect: "main",
		},
		// An in-process Redis server, through the mini driver.
		redis.ConnectionConfigPath + ".cache": container.Bag{
			factory.ConfigFieldDriver: mini.Driver,
		},
		// A broker over that Redis connection, in pub/sub mode.
		broker.BrokerConfigPath + ".events": container.Bag{
			factory.ConfigFieldDriver:         brokerredis.Driver,
			brokerredis.ConfigFieldConnection: "cache",
		},
		// An HTTP client of the "search" service, by its base URL.
		client.ClientConfigPath + ".search": container.Bag{
			factory.ConfigFieldDriver:         clientstandard.Driver,
			clientstandard.ConfigFieldBaseURL: searchURL,
		},

		// database: pings a connection of the database factory. Its
		// connection field defaults to the check id, "main" here.
		health.CheckConfigPath + ".main": container.Bag{
			factory.ConfigFieldDriver: checkdatabase.Driver,
		},
		// redis: sends a PING on a redis connection, the "cache" one
		// here, again by the check id. The kind field, shared by every
		// driver, makes it count for both probes.
		health.CheckConfigPath + ".cache": container.Bag{
			factory.ConfigFieldDriver: checkredis.Driver,
			health.ConfigFieldKind:    health.KindBoth,
		},
		// disk: stats a path of a disk, "/" unless set, failing when the
		// path does not exist, or the backend, such as a bucket, does not
		// answer.
		health.CheckConfigPath + ".uploads": container.Bag{
			factory.ConfigFieldDriver: checkdisk.Driver,
			checkdisk.ConfigFieldDisk: memory.Id,
			checkdisk.ConfigFieldPath: "/uploads",
		},
		health.CheckConfigPath + ".reports": container.Bag{
			factory.ConfigFieldDriver: checkdisk.Driver,
			checkdisk.ConfigFieldDisk: memory.Id,
			checkdisk.ConfigFieldPath: "/reports",
		},
		// http: requests a URL with GET, healthy for a status from
		// min_status to max_status, 200 to 299 unless set. With a client,
		// the URL is resolved against the base URL of the client, and
		// sent with its headers, retries and circuit breaker.
		health.CheckConfigPath + ".search": container.Bag{
			factory.ConfigFieldDriver:   checkhttp.Driver,
			checkhttp.ConfigFieldClient: "search",
			checkhttp.ConfigFieldURL:    "/health",
		},
		// Without a client, the URL must be absolute; timeout bounds the
		// wait for the response, within the timeout of the probe.
		health.CheckConfigPath + ".legacy": container.Bag{
			factory.ConfigFieldDriver:    checkhttp.Driver,
			checkhttp.ConfigFieldURL:     legacyURL,
			checkhttp.ConfigFieldTimeout: "1s",
		},
		// broker: pings the broker when its driver can, as the redis and
		// nats drivers can; otherwise it publishes an empty message on
		// the topic field, when set.
		health.CheckConfigPath + ".events": container.Bag{
			factory.ConfigFieldDriver: checkbroker.Driver,
		},
		// kennel: fails when a process of the kennel, such as a REST
		// server, is not running while the kennel runs, or once the
		// kennel drains on a shutdown signal (see the draining example).
		// It passes here, as the kennel does not run: the example never
		// calls Run.
		health.CheckConfigPath + ".servers": container.Bag{
			factory.ConfigFieldDriver: checkkennel.Driver,
		},
	} {
		if err := values.Set(path, value); err != nil {
			log.Fatal(err)
		}
	}
	return values
}

// printJSON prints the report as the JSON it marshals to, indented.
func printJSON(report flam.HealthReport) {
	out, err := json.MarshalIndent(report, "   ", "  ")
	if err != nil {
		log.Println("marshal:", err)
		return
	}
	fmt.Println("  ", string(out))
}
