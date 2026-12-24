// Command otlp shows the otlp stream of the logger of flam, exporting each
// entry it keeps as an OpenTelemetry log record to the OTLP/HTTP endpoint
// of a collector, such as the OpenTelemetry Collector, Grafana Alloy or
// any observability vendor accepting OTLP.
//
// Run it from the root of the repository:
//
//	go run ./examples/log/otlp
//
// It needs no external service: the example runs itself a local HTTP
// server standing for the collector, decoding the protobuf export
// requests it receives and printing their records.
package main

import (
	"errors"
	"fmt"
	"io"
	stdlog "log"
	"net/http"
	"net/http/httptest"
	"strings"
	"time"

	collogspb "go.opentelemetry.io/proto/otlp/collector/logs/v1"
	commonpb "go.opentelemetry.io/proto/otlp/common/v1"
	"google.golang.org/protobuf/proto"

	"github.com/cjdias/flam-in-go/pkg/flam"
	"github.com/cjdias/flam-in-go/pkg/flam/app"
	"github.com/cjdias/flam-in-go/pkg/flam/container"
	"github.com/cjdias/flam-in-go/pkg/flam/factory"
	"github.com/cjdias/flam-in-go/pkg/flam/log"
	"github.com/cjdias/flam-in-go/pkg/flam/log/streams/otlp"
)

// export is an export request received by the collector, with the
// authorization header it came with.
type export struct {
	authorization string
	body          *collogspb.ExportLogsServiceRequest
}

// newCollector returns a running fake collector, sending on exports each
// export request posted to its /v1/logs path, the path the otlp streams
// post to.
func newCollector(exports chan<- export) *httptest.Server {
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/v1/logs" {
			http.NotFound(w, r)
			return
		}
		data, err := io.ReadAll(r.Body)
		body := &collogspb.ExportLogsServiceRequest{}
		if err == nil {
			err = proto.Unmarshal(data, body)
		}
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		exports <- export{authorization: r.Header.Get("Authorization"), body: body}
		// an empty response tells the exporter every record was accepted
		response, _ := proto.Marshal(&collogspb.ExportLogsServiceResponse{})
		w.Header().Set("Content-Type", "application/x-protobuf")
		_, _ = w.Write(response)
	}))
}

func main() {
	if err := run(); err != nil {
		stdlog.Fatal(err)
	}
}

// run is the example, returning its failure, so that the deferred calls
// happen before the program exits.
func run() error {
	exports := make(chan export, 16)
	collector := newCollector(exports)
	defer collector.Close()
	// the endpoint is the host and port of the collector, without scheme
	endpoint := strings.TrimPrefix(collector.URL, "http://")
	fmt.Println("the collector listens on", endpoint)

	// The equivalent YAML is:
	//
	//	flam:
	//	  log:
	//	    flusher:
	//	      period: 0
	//	    streams:
	//	      otlp:
	//	        driver: flam.log.streams.driver.otlp
	//	        endpoint: localhost:4318
	//	        insecure: true
	//	        service_name: orders-api
	//	        headers: {Authorization: "Bearer secret"}
	//	        timeout: 5s
	//	        level: info
	//	        channels: ["*"]
	values := container.Bag{}
	settings := map[string]any{
		log.FlusherPeriodConfigPath: 0, // the example flushes itself

		log.StreamConfigPath + ".otlp": container.Bag{
			factory.ConfigFieldDriver: otlp.Driver,
			// the host and port of the collector, "localhost:4318" by
			// default, the records being posted to its /v1/logs path
			otlp.ConfigFieldEndpoint: endpoint,
			// plain HTTP, as the local collector has no certificate;
			// HTTPS is used unless set
			otlp.ConfigFieldInsecure: true,
			// the service.name of the resource of the records, telling
			// the collector which service they come from
			otlp.ConfigFieldServiceName: "orders-api",
			// the headers of the requests, such as the credentials of a
			// vendor
			otlp.ConfigFieldHeaders: container.Bag{"Authorization": "Bearer secret"},
			// the bound of each request, and of the last export when the
			// stream is closed
			otlp.ConfigFieldTimeout:  "5s",
			otlp.ConfigFieldLevel:    "info",
			otlp.ConfigFieldChannels: []any{log.AllChannels},
		},
	}
	for path, value := range settings {
		if err := values.Set(path, value); err != nil {
			return err
		}
	}

	a := app.New(values)
	defer func() { _ = a.Close() }() // a no-op once closed below
	if err := a.Boot(); err != nil {
		return err
	}

	err := a.Invoke(func(logger flam.ILogger) error {
		fmt.Println("\nlogging three entries, two of which the stream keeps")
		logger.SignalInfo("orders", "order created", container.Bag{
			"order":    42,
			"customer": container.Bag{"id": 7, "tier": "gold"},
		})
		logger.BroadcastDebug("below the level of the stream: dropped")
		logger.BroadcastError("payment refused", container.Bag{"error": errors.New("card expired")})
		return logger.Flush()
	})
	if err != nil {
		return err
	}

	// The stream exports its records in batches, in the background, so
	// that a slow or failing collector never slows down nor fails the
	// program. Closing the stream, as closing the application does,
	// exports the records not exported yet, within the timeout.
	fmt.Println("closing the application, which exports the records left")
	if err := a.Close(); err != nil {
		return err
	}

	select {
	case e := <-exports:
		fmt.Println("\nthe collector received, with authorization", e.authorization+":")
		for _, resource := range e.body.GetResourceLogs() {
			for _, attr := range resource.GetResource().GetAttributes() {
				fmt.Printf("   resource %s=%s\n", attr.GetKey(), format(attr.GetValue()))
			}
			for _, scope := range resource.GetScopeLogs() {
				fmt.Println("   scope", scope.GetScope().GetName())
				for _, record := range scope.GetLogRecords() {
					// The record holds the time of the entry, the severity
					// of its level, the level name as severity text, the
					// message as body, and the context as attributes,
					// the channel of a signaled entry included.
					fmt.Printf("   - %s %s(%d) %s\n",
						time.Unix(0, int64(record.GetTimeUnixNano())).UTC().Format(time.RFC3339),
						record.GetSeverityText(), record.GetSeverityNumber(), format(record.GetBody()))
					for _, attr := range record.GetAttributes() {
						fmt.Printf("       %s=%s\n", attr.GetKey(), format(attr.GetValue()))
					}
				}
			}
		}
	case <-time.After(10 * time.Second):
		return errors.New("the collector received no export")
	}
	return nil
}

// format returns the text of an OpenTelemetry value, nested maps written
// as {key=value ...}.
func format(v *commonpb.AnyValue) string {
	switch value := v.GetValue().(type) {
	case *commonpb.AnyValue_StringValue:
		return value.StringValue
	case *commonpb.AnyValue_IntValue:
		return fmt.Sprint(value.IntValue)
	case *commonpb.AnyValue_KvlistValue:
		parts := []string{}
		for _, kv := range value.KvlistValue.GetValues() {
			parts = append(parts, kv.GetKey()+"="+format(kv.GetValue()))
		}
		return "{" + strings.Join(parts, " ") + "}"
	default:
		return fmt.Sprint(v.GetValue())
	}
}
