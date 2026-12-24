// Command collectors adds the pool statistics of the database and Redis
// connections to the Prometheus registry of flam, with the collector
// bundles of the metrics feature: the go_sql_* metrics of the database
// connections, and the go_redis_pool_* metrics of the Redis connections,
// each labelled by the id of its connection at db_name.
//
// Run it from the root of the repository:
//
//	go run ./examples/metrics/collectors
//
// It needs no external service: the database is a SQLite file in a
// temporary directory, removed at the end, and the Redis server is
// in-process, through the mini driver.
package main

import (
	"context"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"strings"

	"github.com/prometheus/client_golang/prometheus"
	dto "github.com/prometheus/client_model/go"

	"github.com/cjdias/flam-in-go/pkg/flam"
	"github.com/cjdias/flam-in-go/pkg/flam/app"
	"github.com/cjdias/flam-in-go/pkg/flam/container"
	"github.com/cjdias/flam-in-go/pkg/flam/database"
	"github.com/cjdias/flam-in-go/pkg/flam/database/configs"
	"github.com/cjdias/flam-in-go/pkg/flam/database/dialects"
	"github.com/cjdias/flam-in-go/pkg/flam/database/dialects/sqlite"
	"github.com/cjdias/flam-in-go/pkg/flam/factory"
	"github.com/cjdias/flam-in-go/pkg/flam/metrics"
	metricsdatabase "github.com/cjdias/flam-in-go/pkg/flam/metrics/collectors/database"
	metricsredis "github.com/cjdias/flam-in-go/pkg/flam/metrics/collectors/redis"
	"github.com/cjdias/flam-in-go/pkg/flam/redis"
	"github.com/cjdias/flam-in-go/pkg/flam/redis/connections"
	"github.com/cjdias/flam-in-go/pkg/flam/redis/connections/mini"
)

func main() {
	if err := run(); err != nil {
		log.Fatal(err)
	}
}

// run holds the body of the example, so that its deferred calls, such as
// the removal of the temporary directory, run before the program exits.
func run() error {
	dir, err := os.MkdirTemp("", "flam-metrics-collectors-")
	if err != nil {
		return err
	}
	defer func() { _ = os.RemoveAll(dir) }()

	a := app.New(configuration(dir))
	defer func() {
		if err := a.Close(); err != nil {
			log.Println("close:", err)
		}
	}()
	for _, b := range []flam.IBundle{
		database.NewBundle(), configs.NewBundle(), dialects.NewBundle(),
		redis.NewBundle(), connections.NewBundle(),
		// The registry, then a bundle per collector: each provides, in
		// the metrics.CollectorGroup group, one collector per
		// connection, taking the connections from their factory, and so
		// opening them, when the registry is created.
		metrics.NewBundle(), metricsdatabase.NewBundle(), metricsredis.NewBundle(),
	} {
		if err := a.RegisterBundle(b); err != nil {
			return err
		}
	}
	if err := a.Boot(); err != nil {
		return err
	}

	return a.Invoke(func(
		gatherer prometheus.Gatherer,
		databases flam.IDatabaseConnectionFactory,
		redises flam.IRedisConnectionFactory,
	) error {
		// Taking the gatherer created the registry, and so the
		// connections of the collectors. Use them, so that the pools
		// hold connections to report.
		fmt.Println("1. using the connections")
		db, err := databases.Get("main")
		if err != nil {
			return err
		}
		var answer int
		if err := db.Raw("SELECT 42").Scan(&answer).Error; err != nil {
			return err
		}
		fmt.Println("   SELECT 42 on \"main\" ->", answer)
		conn, err := redises.Get("cache")
		if err != nil {
			return err
		}
		ctx := context.Background()
		if err := conn.Set(ctx, "greeting", "hello", 0).Err(); err != nil {
			return err
		}
		value, err := conn.Get(ctx, "greeting").Result()
		if err != nil {
			return err
		}
		fmt.Println("   GET greeting on \"cache\" ->", value)

		// 2. Gathering reads the statistics of the pools at that moment.
		families, err := gatherer.Gather()
		if err != nil {
			return err
		}
		fmt.Println("2. gathering the pool statistics")
		for _, family := range families {
			name := family.GetName()
			if name == "go_sql_open_connections" || name == "go_sql_max_open_connections" ||
				name == metricsredis.MetricConnections || name == metricsredis.MetricIdleConnections ||
				name == metricsredis.MetricHits || name == metricsredis.MetricMisses {
				printFamily(family)
			}
		}
		count := 0
		for _, family := range families {
			if strings.HasPrefix(family.GetName(), "go_sql_") || strings.HasPrefix(family.GetName(), "go_redis_pool_") {
				count++
			}
		}
		fmt.Printf("   (%d go_sql_* and go_redis_pool_* families in all, the others left out)\n", count)
		return nil
	})
}

// configuration returns the configuration of the example. In YAML:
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
//	  metrics:
//	    collectors:
//	      go: false
//	      process: false
//	      database:
//	        connections: [main]
//	      redis:
//	        connections: [cache]
func configuration(dir string) flam.IBag {
	values := container.Bag{}
	for path, value := range map[string]any{
		database.DialectConfigPath + ".main": container.Bag{
			factory.ConfigFieldDriver: sqlite.Driver,
			sqlite.ConfigFieldPath:    filepath.Join(dir, "app.db"),
		},
		database.ConnectionConfigPath + ".main": container.Bag{
			database.ConfigFieldDialect: "main",
		},
		redis.ConnectionConfigPath + ".cache": container.Bag{
			factory.ConfigFieldDriver: mini.Driver,
		},
		// The runtime and process metrics are left out, to keep the
		// output short.
		metrics.GoCollectorConfigPath:      false,
		metrics.ProcessCollectorConfigPath: false,
		// The connections whose pools are measured. Unless set, every
		// connection configured in the factory is, and so opened when the
		// registry is created: list them to leave some out, such as one
		// only opened by a command.
		metricsdatabase.ConnectionsConfigPath: []any{"main"},
		metricsredis.ConnectionsConfigPath:    []any{"cache"},
	} {
		if err := values.Set(path, value); err != nil {
			log.Fatal(err)
		}
	}
	return values
}

// printFamily prints the samples of a counter or gauge family, one line
// per series.
func printFamily(family *dto.MetricFamily) {
	for _, metric := range family.GetMetric() {
		var labels []string
		for _, label := range metric.GetLabel() {
			labels = append(labels, fmt.Sprintf("%s=%q", label.GetName(), label.GetValue()))
		}
		value := metric.GetGauge().GetValue()
		if metric.GetCounter() != nil {
			value = metric.GetCounter().GetValue()
		}
		fmt.Printf("   %s{%s} %g\n", family.GetName(), strings.Join(labels, ","), value)
	}
}
