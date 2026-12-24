// Command log shows the logging of a REST server: the log middleware
// logging two entries per request, one when it is received and one once
// it is served, the credentials of their headers, query parameters and
// JSON bodies redacted, the request id and the principal added to every
// entry by the logcontext bundle, and the lifecycle of the server reported
// by the standard REST logger adaptor.
//
// Run it from the root of the repository:
//
//	go run ./examples/rest/log
//
// It needs no external service: the log entries are written as JSON lines
// to the standard output by a console stream. As the logger keeps its
// entries until flushed, every second or when the application closes, the
// example prints them once its requests are done.
package main

import (
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"strings"
	"time"

	"go.uber.org/dig"

	"github.com/cjdias/flam-in-go/pkg/flam"
	"github.com/cjdias/flam-in-go/pkg/flam/app"
	"github.com/cjdias/flam-in-go/pkg/flam/container"
	"github.com/cjdias/flam-in-go/pkg/flam/envelope"
	"github.com/cjdias/flam-in-go/pkg/flam/factory"
	flamlog "github.com/cjdias/flam-in-go/pkg/flam/log"
	"github.com/cjdias/flam-in-go/pkg/flam/log/serializers/json"
	"github.com/cjdias/flam-in-go/pkg/flam/log/streams/console"
	"github.com/cjdias/flam-in-go/pkg/flam/rest"
	"github.com/cjdias/flam-in-go/pkg/flam/rest/logcontext"
	"github.com/cjdias/flam-in-go/pkg/flam/rest/loggers"
	"github.com/cjdias/flam-in-go/pkg/flam/rest/middlewares"
	restlog "github.com/cjdias/flam-in-go/pkg/flam/rest/middlewares/log"
	"github.com/cjdias/flam-in-go/pkg/flam/rest/middlewares/requestid"
	"github.com/cjdias/flam-in-go/pkg/flam/rest/servers"
	"github.com/cjdias/flam-in-go/pkg/flam/rest/servers/standard"
	"github.com/cjdias/flam-in-go/pkg/flam/watchdog"
)

// login is the endpoint register of the "api" servers. Its handler logs
// an entry of its own with the context of the request, so that the entry
// holds the request id too, as the log middleware's do.
type login struct {
	logger flam.IContextLogger
}

// Group returns the group of the servers serving the endpoints.
func (login) Group() string {
	return "api"
}

// Register registers the endpoint, of status 200: its 401 responses are
// logged with their body, as their status is not the one of the endpoint.
func (r login) Register(router flam.IRestRouter) error {
	return router.Handle(flam.RestEndpoint{Id: 1, Pattern: "POST /login"},
		http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
			var body struct {
				User     string `json:"user"`
				Password string `json:"password"`
			}
			if err := rest.DecodeJSON(req, &body); err != nil || body.Password != "s3cret" {
				r.logger.SignalWarningContext(req.Context(), "app", "failed login",
					container.Bag{"user": body.User})
				_ = rest.WriteEnvelope(w, req, envelope.NewEnvelope().
					WithNewError(http.StatusUnauthorized, errors.New("invalid credentials")))
				return
			}
			_ = rest.WriteEnvelope(w, req, envelope.NewEnvelope(map[string]any{"user": body.User}))
		}))
}

// configuration returns the configuration of the application, the
// equivalent of the YAML:
//
//	flam:
//	  log:
//	    streams:
//	      console: {driver: flam.log.streams.driver.console, channels: ["*"], serializer: json}
//	  rest:
//	    servers:
//	      api:
//	        driver: flam.rest.servers.driver.standard
//	        address: 127.0.0.1:0
//	        middlewares: [requestid, log]
//	    middlewares:
//	      log:
//	        driver: flam.rest.middlewares.driver.log
//	        max_body: 4096
//	        parse_json: true
//	        redact_headers: [Authorization, Cookie, X-Session]
//	        redact_params: [password, token, card]
func configuration() container.Bag {
	bag := container.Bag{}
	for path, value := range map[string]any{
		// a stream writing the entries of every channel, of the info
		// level or more severe, as JSON lines, to the standard output
		flamlog.StreamConfigPath + ".console": container.Bag{
			factory.ConfigFieldDriver:     console.Driver,
			console.ConfigFieldChannels:   []any{flamlog.AllChannels},
			console.ConfigFieldSerializer: json.Id,
		},
		// no periodic flush: the example flushes the logger itself, so
		// that the entries are printed after the requests
		flamlog.FlusherPeriodConfigPath: "0s",
		rest.ServerConfigPath + ".api": container.Bag{
			factory.ConfigFieldDriver:   standard.Driver,
			standard.ConfigFieldAddress: "127.0.0.1:0",
			// requestid first, so that the log middleware sees the id
			standard.ConfigFieldMiddlewares: []any{requestid.Id, restlog.Id},
		},
		rest.MiddlewareConfigPath + "." + restlog.Id: container.Bag{
			factory.ConfigFieldDriver: restlog.Driver,
			// the bodies are left out by default, as they may hold
			// private data: they are logged up to 4 KiB here, and the
			// JSON ones decoded too, their listed keys redacted
			restlog.ConfigFieldMaxBody:   4096,
			restlog.ConfigFieldParseJSON: true,
			// a list given replaces the defaults: repeat the ones kept
			restlog.ConfigFieldRedactHeaders: []any{"Authorization", "Cookie", "X-Session"},
			restlog.ConfigFieldRedactParams:  []any{"password", "token", "card"},
		},
	} {
		if err := bag.Set(path, value); err != nil {
			log.Fatal(err)
		}
	}
	return bag
}

func main() {
	a := app.New(configuration())
	defer func() {
		if err := a.Close(); err != nil {
			log.Println("close:", err)
		}
	}()
	// loggers.NewBundle registers the standard REST logger adaptor,
	// made the default adaptor of the servers, reporting their start,
	// errors, shutdown and end. logcontext.NewBundle adds the request id
	// and principal of the context of a request to the entries given with
	// it.
	for _, b := range []flam.IBundle{
		rest.NewBundle(), servers.NewBundle(), loggers.NewBundle(), middlewares.NewBundle(),
		logcontext.NewBundle(), watchdog.NewBundle(),
	} {
		if err := a.RegisterBundle(b); err != nil {
			log.Fatal(err)
		}
	}
	if err := a.Provide(func(logger flam.IContextLogger) flam.IRestEndpointRegister {
		return login{logger: logger}
	}, dig.Group(rest.EndpointGroup)); err != nil {
		log.Fatal(err)
	}

	if err := a.Boot(); err != nil {
		log.Fatal(err)
	}
	var server flam.IRestServer
	var logger flam.ILogger
	if err := a.Invoke(func(f flam.IRestServerFactory, l flam.ILogger) (err error) {
		logger = l
		server, err = f.Get("api")
		return err
	}); err != nil {
		log.Fatal(err)
	}

	go func() {
		base, err := waitListening(server)
		if err != nil {
			log.Println(err)
			_ = server.Close()
			return
		}
		fmt.Println("# a successful login, its password redacted from the logged body")
		call(base+"/login?token=abc&page=1", `{"user":"ada","password":"s3cret"}`,
			map[string]string{"Authorization": "Bearer xyz", "X-Session": "42"})
		fmt.Println("# a failed login: the response is logged at the response level, with its body")
		call(base+"/login", `{"user":"ada","password":"wrong","card":{"number":"4111"}}`, nil)

		// closing the server waits for the requests under way, so that
		// every entry is signaled before the flush
		_ = server.Close()
		fmt.Println("# the log entries, as written by the console stream:")
		if err := logger.Flush(); err != nil {
			log.Println(err)
		}
	}()

	if err := a.Run(); err != nil {
		log.Fatal(err)
	}
}

// waitListening waits, for 5 seconds at most, until the server listens,
// returning its base URL.
func waitListening(server flam.IRestServer) (string, error) {
	for range 500 {
		if address := server.Address(); !strings.HasSuffix(address, ":0") {
			return "http://" + address, nil
		}
		time.Sleep(10 * time.Millisecond)
	}
	return "", errors.New("the server did not start listening")
}

// call sends a POST request of the URL, JSON body and headers, printing it
// with the status and the body of its response.
func call(url, body string, headers map[string]string) {
	req, err := http.NewRequest(http.MethodPost, url, strings.NewReader(body))
	if err != nil {
		log.Println(err)
		return
	}
	req.Header.Set("Content-Type", "application/json")
	for name, value := range headers {
		req.Header.Set(name, value)
	}
	fmt.Println("> POST", req.URL.RequestURI(), body)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		log.Println(err)
		return
	}
	defer func() { _ = resp.Body.Close() }()
	data, _ := io.ReadAll(resp.Body)
	fmt.Printf("< %d %s\n", resp.StatusCode, strings.TrimSpace(string(data)))
}
