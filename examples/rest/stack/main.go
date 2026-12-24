// Command stack runs a REST server with a production-like stack of
// middlewares, in the recommended order, the first being the outermost:
//
//	requestid, cors, secure, etag, compress, log, envelope,
//	jwt, authz, ratelimit, idempotency, bodylimit, timeout
//
// requestid first, so that everything after it sees the id of the
// request; cors and secure before the middlewares answering the requests
// themselves, so that their answers hold the CORS and security headers;
// etag before compress, and compress before log, so that the tags tell
// the encodings apart and the logged bodies are readable; log before
// envelope, so that it logs the answers to the panics; the authentication
// before authz, ratelimit and idempotency, which read its principal;
// bodylimit before the middlewares and handlers reading the bodies whole;
// and timeout last, so that it bounds the handler only. The tracing and
// metrics middlewares, of the tracing and metrics features, go near the
// outside, after requestid.
//
// Run it from the root of the repository:
//
//	go run ./examples/rest/stack
//
// It needs no external service: it uses the application of full.New, the
// rate limits and idempotent responses being held in memory, the server
// listens on a free local port, and the example sends it requests each
// showing a middleware at work, printing the status, the main headers and
// the body of each response, then closes the server.
package main

import (
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"strings"
	"sync/atomic"
	"time"

	gojwt "github.com/golang-jwt/jwt/v5"
	"go.uber.org/dig"

	"github.com/cjdias/flam-in-go/pkg/flam"
	"github.com/cjdias/flam-in-go/pkg/flam/app/full"
	"github.com/cjdias/flam-in-go/pkg/flam/cache"
	"github.com/cjdias/flam-in-go/pkg/flam/cache/adaptors/memory"
	"github.com/cjdias/flam-in-go/pkg/flam/container"
	"github.com/cjdias/flam-in-go/pkg/flam/envelope"
	"github.com/cjdias/flam-in-go/pkg/flam/factory"
	"github.com/cjdias/flam-in-go/pkg/flam/rest"
	"github.com/cjdias/flam-in-go/pkg/flam/rest/middlewares/authz"
	"github.com/cjdias/flam-in-go/pkg/flam/rest/middlewares/bodylimit"
	"github.com/cjdias/flam-in-go/pkg/flam/rest/middlewares/compress"
	"github.com/cjdias/flam-in-go/pkg/flam/rest/middlewares/cors"
	envelopemw "github.com/cjdias/flam-in-go/pkg/flam/rest/middlewares/envelope"
	"github.com/cjdias/flam-in-go/pkg/flam/rest/middlewares/etag"
	"github.com/cjdias/flam-in-go/pkg/flam/rest/middlewares/idempotency"
	"github.com/cjdias/flam-in-go/pkg/flam/rest/middlewares/jwt"
	restlog "github.com/cjdias/flam-in-go/pkg/flam/rest/middlewares/log"
	"github.com/cjdias/flam-in-go/pkg/flam/rest/middlewares/ratelimit"
	"github.com/cjdias/flam-in-go/pkg/flam/rest/middlewares/requestid"
	"github.com/cjdias/flam-in-go/pkg/flam/rest/middlewares/secure"
	"github.com/cjdias/flam-in-go/pkg/flam/rest/middlewares/timeout"
	"github.com/cjdias/flam-in-go/pkg/flam/rest/servers/standard"
)

// secret is the HMAC secret of the tokens, of 32 bytes at least.
const secret = "an example secret of 32 bytes ok"

// order is the data of the responses of the orders endpoints.
type order struct {
	Id   int64  `json:"id"`
	Item string `json:"item"`
}

// orders is the endpoint register of the "api" group.
type orders struct {
	created atomic.Int64
}

// Group returns the group of the servers serving the endpoints.
func (*orders) Group() string {
	return "api"
}

// Register registers the endpoints, whose ids the rules of the authz
// middleware name.
func (r *orders) Register(router flam.IRestRouter) error {
	for _, e := range []struct {
		endpoint flam.RestEndpoint
		handler  http.HandlerFunc
	}{
		{flam.RestEndpoint{Id: 1, Pattern: "GET /orders"}, r.list},
		{flam.RestEndpoint{Id: 2, Pattern: "POST /orders", Status: http.StatusCreated}, r.create},
		{flam.RestEndpoint{Id: 3, Pattern: "GET /orders/slow"}, r.slow},
		{flam.RestEndpoint{Id: 4, Pattern: "GET /orders/broken"}, r.broken},
	} {
		if err := router.Handle(e.endpoint, e.handler); err != nil {
			return err
		}
	}
	return nil
}

// list answers a list large enough to be compressed.
func (*orders) list(w http.ResponseWriter, req *http.Request) {
	list := make([]order, 40)
	for i := range list {
		list[i] = order{Id: int64(i + 1), Item: fmt.Sprintf("item number %d", i+1)}
	}
	_ = rest.WriteEnvelope(w, req, envelope.NewEnvelope(list))
}

// create creates the order of the body.
func (r *orders) create(w http.ResponseWriter, req *http.Request) {
	var body struct {
		Item string `json:"item"`
	}
	if err := rest.DecodeJSON(req, &body); err != nil {
		_ = rest.WriteEnvelope(w, req, envelope.NewEnvelope().WithNewError(rest.RequestBodyStatus(err), err))
		return
	}
	_ = rest.WriteEnvelope(w, req, envelope.NewEnvelope(order{Id: r.created.Add(1), Item: body.Item}))
}

// slow runs longer than the timeout, stopping once its context is done.
func (*orders) slow(w http.ResponseWriter, req *http.Request) {
	select {
	case <-time.After(5 * time.Second):
		_ = rest.WriteEnvelope(w, req, envelope.NewEnvelope("finally"))
	case <-req.Context().Done():
	}
}

// broken panics, as a handler with a bug does, with an error whose
// message must not reach the client.
func (*orders) broken(http.ResponseWriter, *http.Request) {
	panic(errors.New("connection to db-primary.internal:5432 refused"))
}

// configuration returns the configuration of the application, the
// equivalent of the YAML:
//
//	flam:
//	  cache:
//	    adaptors:
//	      idempotency: {driver: flam.cache.adaptors.driver.memory}
//	  rest:
//	    service_id: 1
//	    defaults:
//	      servers:
//	        middlewares: [requestid, cors, secure, etag, compress, log, envelope,
//	                      jwt, authz, ratelimit, idempotency, bodylimit, timeout]
//	    servers:
//	      api: {driver: flam.rest.servers.driver.standard, address: 127.0.0.1:0}
//	    middlewares:
//	      cors: {driver: flam.rest.middlewares.driver.cors, allowed_origins: [https://app.example.com]}
//	      jwt: {driver: flam.rest.middlewares.driver.jwt, secret: ...}
//	      authz:
//	        driver: flam.rest.middlewares.driver.authz
//	        rules:
//	          - {endpoints: [1, 3, 4], scopes: [orders:read]}
//	          - {endpoints: [2], scopes: [orders:write]}
//	      ratelimit: {driver: flam.rest.middlewares.driver.ratelimit, rate: 2, burst: 12}
//	      idempotency: {driver: flam.rest.middlewares.driver.idempotency, cache: idempotency}
//	      bodylimit: {driver: flam.rest.middlewares.driver.bodylimit, max_bytes: 1024}
//	      timeout: {driver: flam.rest.middlewares.driver.timeout, timeout: 300ms}
//
// The requestid, secure, etag, compress, log and envelope middlewares keep
// the configuration their bundles give them by default. No log stream is
// configured, so that the entries of the log middleware go nowhere: the
// log example shows them.
func configuration() container.Bag {
	bag := container.Bag{}
	middleware := func(id string) string { return rest.MiddlewareConfigPath + "." + id }
	for path, value := range map[string]any{
		rest.ServiceIdConfigPath: 1,
		// the default middlewares of the servers listing none
		rest.DefaultMiddlewaresConfigPath: []any{
			requestid.Id, cors.Id, secure.Id, etag.Id, compress.Id, restlog.Id, envelopemw.Id,
			jwt.Id, authz.Id, ratelimit.Id, idempotency.Id, bodylimit.Id, timeout.Id,
		},
		rest.ServerConfigPath + ".api": container.Bag{
			factory.ConfigFieldDriver:   standard.Driver,
			standard.ConfigFieldAddress: "127.0.0.1:0",
		},
		middleware(cors.Id): container.Bag{
			factory.ConfigFieldDriver:      cors.Driver,
			cors.ConfigFieldAllowedOrigins: []any{"https://app.example.com"},
		},
		middleware(jwt.Id): container.Bag{
			factory.ConfigFieldDriver: jwt.Driver,
			jwt.ConfigFieldSecret:     secret,
		},
		middleware(authz.Id): container.Bag{
			factory.ConfigFieldDriver: authz.Driver,
			authz.ConfigFieldRules: []any{
				container.Bag{authz.RuleFieldEndpoints: []any{1, 3, 4}, authz.RuleFieldScopes: []any{"orders:read"}},
				container.Bag{authz.RuleFieldEndpoints: []any{2}, authz.RuleFieldScopes: []any{"orders:write"}},
			},
		},
		middleware(ratelimit.Id): container.Bag{
			factory.ConfigFieldDriver:  ratelimit.Driver,
			ratelimit.ConfigFieldRate:  2.0,
			ratelimit.ConfigFieldBurst: 12,
		},
		cache.AdaptorConfigPath + ".idempotency": container.Bag{factory.ConfigFieldDriver: memory.Driver},
		middleware(idempotency.Id): container.Bag{
			factory.ConfigFieldDriver:    idempotency.Driver,
			idempotency.ConfigFieldCache: "idempotency",
		},
		middleware(bodylimit.Id): container.Bag{
			factory.ConfigFieldDriver:     bodylimit.Driver,
			bodylimit.ConfigFieldMaxBytes: 1024,
		},
		middleware(timeout.Id): container.Bag{
			factory.ConfigFieldDriver:  timeout.Driver,
			timeout.ConfigFieldTimeout: "300ms",
		},
	} {
		if err := bag.Set(path, value); err != nil {
			log.Fatal(err)
		}
	}
	return bag
}

func main() {
	// full.New registers every feature, the REST middlewares and the
	// stores they use, the rate limit stores and the caches, among them.
	a := full.New(configuration())
	defer func() {
		if err := a.Close(); err != nil {
			log.Println("close:", err)
		}
	}()
	if err := a.Provide(func() flam.IRestEndpointRegister { return &orders{} }, dig.Group(rest.EndpointGroup)); err != nil {
		log.Fatal(err)
	}

	if err := a.Boot(); err != nil {
		log.Fatal(err)
	}
	var server flam.IRestServer
	if err := a.Invoke(func(f flam.IRestServerFactory) (err error) {
		server, err = f.Get("api")
		return err
	}); err != nil {
		log.Fatal(err)
	}

	go func() {
		defer func() { _ = server.Close() }()
		base, err := waitListening(server)
		if err != nil {
			log.Println(err)
			return
		}
		url := base + "/orders"
		token := bearer("ada", "orders:read orders:write")
		auth := func(extra map[string]string) map[string]string {
			headers := map[string]string{"Authorization": token, "Origin": "https://app.example.com"}
			for name, value := range extra {
				headers[name] = value
			}
			return headers
		}

		fmt.Println("# cors answers the preflight requests, carrying no credentials, before jwt")
		call(http.MethodOptions, url, "", map[string]string{
			"Origin": "https://app.example.com", "Access-Control-Request-Method": "POST",
		})
		fmt.Println("# jwt refuses the requests without token; the answer holds the CORS and security headers")
		call(http.MethodGet, url, "", map[string]string{"Origin": "https://app.example.com"})
		fmt.Println("# authz refuses a token without the scope of the endpoint")
		call(http.MethodPost, url, `{"item":"book"}`, map[string]string{"Authorization": bearer("bob", "orders:read")})
		fmt.Println("# an authorized request: compressed and tagged")
		etagValue := call(http.MethodGet, url, "", auth(map[string]string{"Accept-Encoding": "gzip"}))
		fmt.Println("# the same request, conditional: 304")
		call(http.MethodGet, url, "", auth(map[string]string{"Accept-Encoding": "gzip", "If-None-Match": etagValue}))
		fmt.Println("# idempotency: the retry of a creation is replayed")
		call(http.MethodPost, url, `{"item":"book"}`, auth(map[string]string{"Idempotency-Key": "k-1"}))
		call(http.MethodPost, url, `{"item":"book"}`, auth(map[string]string{"Idempotency-Key": "k-1"}))
		fmt.Println("# bodylimit refuses a body over 1 KiB")
		call(http.MethodPost, url, `{"item":"`+strings.Repeat("x", 2000)+`"}`, auth(nil))
		fmt.Println("# timeout answers a 503 for a handler running over 300ms")
		call(http.MethodGet, url+"/slow", "", auth(nil))
		fmt.Println("# envelope answers the panic of a handler with a 500, hiding its details")
		call(http.MethodGet, url+"/broken", "", auth(nil))
		fmt.Println("# ratelimit: ada soon spends the rest of her burst of 12 tokens, refilled at 2 per second")
		for i := 1; i <= 20; i++ {
			req, _ := http.NewRequest(http.MethodGet, url, nil)
			req.Header.Set("Authorization", token)
			resp, err := client.Do(req)
			if err != nil {
				log.Println(err)
				return
			}
			_ = resp.Body.Close()
			if resp.StatusCode == http.StatusTooManyRequests {
				fmt.Printf("  %d more requests were served, then:\n", i-1)
				call(http.MethodGet, url, "", auth(nil))
				break
			}
		}
	}()

	if err := a.Run(); err != nil {
		log.Fatal(err)
	}
}

// bearer returns the Authorization header of a token of the subject and
// the scopes, valid for an hour.
func bearer(subject, scope string) string {
	token, err := gojwt.NewWithClaims(gojwt.SigningMethodHS256, gojwt.MapClaims{
		"sub": subject, "scope": scope, "exp": time.Now().Add(time.Hour).Unix(),
	}).SignedString([]byte(secret))
	if err != nil {
		log.Fatal(err)
	}
	return "Bearer " + token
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

// client is an HTTP client that neither asks for compressed responses nor
// decompresses them, so that the example shows them as sent.
var client = &http.Client{Transport: &http.Transport{DisableCompression: true}}

// call sends the request of the method, URL, body and headers, printing
// the status, the headers set by the middlewares and the start of the
// body of its response. It returns the ETag of the response.
func call(method, url, body string, headers map[string]string) string {
	req, err := http.NewRequest(method, url, strings.NewReader(body))
	if err != nil {
		log.Println(err)
		return ""
	}
	for name, value := range headers {
		req.Header.Set(name, value)
	}
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := client.Do(req)
	if err != nil {
		log.Println(err)
		return ""
	}
	defer func() { _ = resp.Body.Close() }()
	data, _ := io.ReadAll(resp.Body)
	fmt.Printf("> %s %s\n< %d", method, req.URL.Path, resp.StatusCode)
	for _, name := range []string{"Access-Control-Allow-Origin", "X-Content-Type-Options", "Content-Encoding",
		"ETag", idempotency.ReplayedHeader, "Retry-After", "WWW-Authenticate"} {
		if value := resp.Header.Get(name); value != "" {
			fmt.Printf(", %s: %s", name, value)
		}
	}
	text := string(data)
	switch {
	case resp.Header.Get("Content-Encoding") != "":
		text = fmt.Sprintf("(%d compressed bytes)", len(data))
	case len(text) > 110:
		text = text[:110] + "..."
	}
	fmt.Printf("\n  X-Request-Id: %s, body: %s\n", resp.Header.Get("X-Request-Id"), strings.TrimSpace(text))
	return resp.Header.Get("ETag")
}
