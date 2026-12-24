// Command registry walks through the Prometheus registry of flam: the
// collectors of the Go runtime and of the process it holds by default,
// the collectors an application provides in the metrics.CollectorGroup
// container group, and those it registers later on the
// prometheus.Registerer of the container.
//
// Run it from the root of the repository:
//
//	go run ./examples/metrics/registry
//
// It needs no external service. The metrics are read back with the
// prometheus.Gatherer of the container, as the /metrics endpoint does
// (see the endpoints example), and printed.
package main

import (
	"fmt"
	"log"
	"strings"

	"github.com/prometheus/client_golang/prometheus"
	dto "github.com/prometheus/client_model/go"
	"go.uber.org/dig"

	"github.com/cjdias/flam-in-go/pkg/flam/app"
	"github.com/cjdias/flam-in-go/pkg/flam/container"
	"github.com/cjdias/flam-in-go/pkg/flam/metrics"
)

// shopMetrics holds the metrics of the shop of the example. It is a value
// of the container, so that the services needing to count take it from
// there, while a provider below hands its collectors to the registry.
type shopMetrics struct {
	// orders counts the orders placed, by payment method: a label of a
	// few known values, never an id, so that the series stay bounded.
	orders *prometheus.CounterVec
}

func main() {
	// The metrics configuration lives under "flam.metrics". In YAML:
	//
	//	flam:
	//	  metrics:
	//	    collectors:
	//	      go: true
	//	      process: false
	//
	// go adds the go_* metrics of the runtime, such as go_goroutines;
	// process the process_* metrics, such as process_cpu_seconds_total,
	// as far as the platform reports them. Both default to true.
	values := container.Bag{}
	for path, value := range map[string]any{
		metrics.GoCollectorConfigPath:      true,
		metrics.ProcessCollectorConfigPath: false,
	} {
		if err := values.Set(path, value); err != nil {
			log.Fatal(err)
		}
	}

	a := app.New(values)
	defer func() {
		if err := a.Close(); err != nil {
			log.Println("close:", err)
		}
	}()
	// The metrics bundle provides a registry of its own, rather than the
	// global default registry of the Prometheus client, so that the
	// metrics of the application are only those it registers. It is
	// provided twice: as a prometheus.Registerer to register collectors
	// on, and as a prometheus.Gatherer to read them.
	if err := a.RegisterBundle(metrics.NewBundle()); err != nil {
		log.Fatal(err)
	}

	// 1. The metrics of the application are a value of the container,
	// created once, on first use.
	if err := a.Provide(func() shopMetrics {
		return shopMetrics{orders: prometheus.NewCounterVec(prometheus.CounterOpts{
			Namespace: "shop",
			Name:      "orders_total",
			Help:      "Orders placed, by payment method.",
		}, []string{"method"})}
	}); err != nil {
		log.Fatal(err)
	}
	// 2. Their collector is provided in the metrics.CollectorGroup group:
	// the registry registers every collector of the group when it is
	// created, failing, as the Prometheus registry does, on a duplicate
	// metric name.
	if err := a.Provide(func(m shopMetrics) prometheus.Collector {
		return m.orders
	}, dig.Group(metrics.CollectorGroup)); err != nil {
		log.Fatal(err)
	}
	fmt.Println("1. the shop counter is provided in the metrics.CollectorGroup group")

	err := a.Invoke(func(m shopMetrics, registerer prometheus.Registerer, gatherer prometheus.Gatherer) error {
		// 3. Collectors can also be registered at any time on the
		// registerer, such as by a library given it. A GaugeFunc reads
		// its value when gathered, here the size of a queue.
		queue := []string{"a", "b", "c"}
		if err := registerer.Register(prometheus.NewGaugeFunc(prometheus.GaugeOpts{
			Namespace: "shop",
			Name:      "queue_length",
			Help:      "Orders waiting to be shipped.",
		}, func() float64 { return float64(len(queue)) })); err != nil {
			return err
		}
		fmt.Println("2. the queue gauge is registered on the prometheus.Registerer")

		// Registering a metric of a name already in use, but of another
		// type or help, fails.
		err := registerer.Register(prometheus.NewCounter(prometheus.CounterOpts{
			Namespace: "shop", Name: "queue_length", Help: "duplicate",
		}))
		fmt.Println("   registering shop_queue_length again fails:", err != nil)

		// 4. The application counts as it works.
		m.orders.WithLabelValues("card").Add(3)
		m.orders.WithLabelValues("paypal").Inc()
		queue = append(queue, "d")
		fmt.Println("3. four orders placed, one more queued")

		// 5. Gathering reads every metric, as a scrape does.
		families, err := gatherer.Gather()
		if err != nil {
			return err
		}
		fmt.Println("4. gathering:")
		goFamilies := 0
		for _, family := range families {
			name := family.GetName()
			switch {
			case strings.HasPrefix(name, "shop_"):
				printFamily(family)
			case strings.HasPrefix(name, "go_"):
				goFamilies++
			case strings.HasPrefix(name, "process_"):
				fmt.Println("   unexpected process metric:", name)
			}
		}
		fmt.Printf("   and %d go_* metric families of the runtime; no process_* one, as disabled\n", goFamilies)
		return nil
	})
	if err != nil {
		log.Fatal(err)
	}
}

// printFamily prints the samples of a counter or gauge family, one line
// per series, in the text format of Prometheus.
func printFamily(family *dto.MetricFamily) {
	fmt.Printf("   # %s %s: %s\n", family.GetType(), family.GetName(), family.GetHelp())
	for _, metric := range family.GetMetric() {
		var labels []string
		for _, label := range metric.GetLabel() {
			labels = append(labels, fmt.Sprintf("%s=%q", label.GetName(), label.GetValue()))
		}
		value := metric.GetGauge().GetValue()
		if metric.GetCounter() != nil {
			value = metric.GetCounter().GetValue()
		}
		series := family.GetName()
		if len(labels) > 0 {
			series += "{" + strings.Join(labels, ",") + "}"
		}
		fmt.Printf("   %s %g\n", series, value)
	}
}
