// Command authz shows the authz middleware authorizing the requests of
// each endpoint, once an authentication middleware listed before it
// authenticated them: by the scopes and roles of the claims of a JSON Web
// Token, or by the roles given to the principal of an API key. Its rules
// match the endpoints by id or by pattern, the first rule matching an
// endpoint applying to it, and its policy decides for the endpoints no
// rule matches, failing closed by default.
//
// Run it from the root of the repository:
//
//	go run ./examples/rest/authz
//
// It needs no external service: the tokens are signed by the example with
// a shared secret, the server listens on a free local port, and the
// example calls it as several clients, printing the requests and
// responses, then closes the server.
package main

import (
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"strings"
	"time"

	gojwt "github.com/golang-jwt/jwt/v5"
	"go.uber.org/dig"

	"github.com/cjdias/flam-in-go/pkg/flam"
	"github.com/cjdias/flam-in-go/pkg/flam/app"
	"github.com/cjdias/flam-in-go/pkg/flam/container"
	"github.com/cjdias/flam-in-go/pkg/flam/envelope"
	"github.com/cjdias/flam-in-go/pkg/flam/factory"
	"github.com/cjdias/flam-in-go/pkg/flam/rest"
	"github.com/cjdias/flam-in-go/pkg/flam/rest/middlewares"
	"github.com/cjdias/flam-in-go/pkg/flam/rest/middlewares/apikey"
	"github.com/cjdias/flam-in-go/pkg/flam/rest/middlewares/authz"
	"github.com/cjdias/flam-in-go/pkg/flam/rest/middlewares/jwt"
	"github.com/cjdias/flam-in-go/pkg/flam/rest/servers"
	"github.com/cjdias/flam-in-go/pkg/flam/rest/servers/standard"
	"github.com/cjdias/flam-in-go/pkg/flam/watchdog"
)

// secret is the HMAC secret of the tokens, of 32 bytes at least.
const secret = "an example secret of 32 bytes ok"

// orders is the endpoint register of the "api" group. Every endpoint
// answers its pattern and the principal of the request: what matters is
// whether the authz middleware lets the request reach it.
type orders struct{}

// Group returns the group of the servers serving the endpoints.
func (orders) Group() string {
	return "api"
}

// Register registers the endpoints, whose ids and patterns the rules of
// the authz middleware match.
func (orders) Register(router flam.IRestRouter) error {
	handler := http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		endpoint, _ := rest.EndpointOf(req.Context())
		principal, _ := rest.PrincipalOf(req.Context())
		_ = rest.WriteEnvelope(w, req, envelope.NewEnvelope(map[string]any{
			"endpoint": endpoint.Pattern, "principal": principal,
		}))
	})
	for _, endpoint := range []flam.RestEndpoint{
		{Id: 1, Pattern: "GET /health"},
		{Id: 2, Pattern: "GET /orders"},
		{Id: 3, Pattern: "POST /orders"},
		{Id: 4, Pattern: "DELETE /orders/{id}"},
		{Id: 5, Pattern: "GET /reports"},
		{Id: 10, Pattern: "GET /admin/stats"},
		{Id: 11, Pattern: "POST /admin/reindex"},
	} {
		if err := router.Handle(endpoint, handler); err != nil {
			return err
		}
	}
	return nil
}

// configuration returns the configuration of the application, the
// equivalent of the YAML:
//
//	flam:
//	  rest:
//	    servers:
//	      api:
//	        driver: flam.rest.servers.driver.standard
//	        address: 127.0.0.1:0
//	        middlewares: [jwt, apikey, authz]
//	    middlewares:
//	      jwt: {driver: flam.rest.middlewares.driver.jwt, secret: ..., optional: true}
//	      apikey: {driver: flam.rest.middlewares.driver.apikey, optional: true, keys: {ops-bot: key-ops}}
//	      authz:
//	        driver: flam.rest.middlewares.driver.authz
//	        policy: deny
//	        roles_claim: roles
//	        principals: {ops-bot: [admin]}
//	        rules:
//	          - {endpoints: [1], public: true}
//	          - {endpoints: [2], scopes: [orders:read]}
//	          - {endpoints: [3], scopes: [orders:write]}
//	          - {endpoints: [4], roles: [admin, support]}
//	          - {patterns: ["* /admin/*"], roles: [admin]}
func configuration() container.Bag {
	bag := container.Bag{}
	for path, value := range map[string]any{
		rest.ServerConfigPath + ".api": container.Bag{
			factory.ConfigFieldDriver:   standard.Driver,
			standard.ConfigFieldAddress: "127.0.0.1:0",
			// the authentication middlewares first, then authz, which
			// reads the claims and principal they set
			standard.ConfigFieldMiddlewares: []any{jwt.Id, apikey.Id, authz.Id},
		},
		// both authentications are optional, so that a request may come
		// with either, or none for the public endpoints: authz answers
		// the unauthenticated requests of the other endpoints with a 401
		rest.MiddlewareConfigPath + "." + jwt.Id: container.Bag{
			factory.ConfigFieldDriver: jwt.Driver,
			jwt.ConfigFieldSecret:     secret,
			jwt.ConfigFieldOptional:   true,
		},
		rest.MiddlewareConfigPath + "." + apikey.Id: container.Bag{
			factory.ConfigFieldDriver:  apikey.Driver,
			apikey.ConfigFieldOptional: true,
			apikey.ConfigFieldKeys:     container.Bag{"ops-bot": "key-ops"},
		},
		rest.MiddlewareConfigPath + "." + authz.Id: container.Bag{
			factory.ConfigFieldDriver: authz.Driver,
			// the endpoints no rule matches are denied, here GET /reports
			authz.ConfigFieldPolicy: authz.PolicyDeny,
			// the claim of the token holding its roles
			authz.ConfigFieldRolesClaim: "roles",
			// the roles of the principals of the API keys only: a token
			// whose subject is "ops-bot" does not get them
			authz.ConfigFieldPrincipals: container.Bag{"ops-bot": []any{"admin"}},
			authz.ConfigFieldRules: []any{
				container.Bag{authz.RuleFieldEndpoints: []any{1}, authz.RuleFieldPublic: true},
				// every scope listed is required, held by the "scope"
				// claim, space separated, or the "scp" claim
				container.Bag{authz.RuleFieldEndpoints: []any{2}, authz.RuleFieldScopes: []any{"orders:read"}},
				container.Bag{authz.RuleFieldEndpoints: []any{3}, authz.RuleFieldScopes: []any{"orders:write"}},
				// one of the roles listed is required
				container.Bag{authz.RuleFieldEndpoints: []any{4}, authz.RuleFieldRoles: []any{"admin", "support"}},
				// the patterns match the patterns of the endpoints, as
				// path.Match does: any method, any path under /admin
				container.Bag{authz.RuleFieldPatterns: []any{"* /admin/*"}, authz.RuleFieldRoles: []any{"admin"}},
			},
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
	for _, b := range []flam.IBundle{
		rest.NewBundle(), servers.NewBundle(), middlewares.NewBundle(), watchdog.NewBundle(),
	} {
		if err := a.RegisterBundle(b); err != nil {
			log.Fatal(err)
		}
	}
	if err := a.Provide(func() flam.IRestEndpointRegister { return orders{} }, dig.Group(rest.EndpointGroup)); err != nil {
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
		reader := bearer(gojwt.MapClaims{"sub": "reader", "scope": "orders:read"})
		writer := bearer(gojwt.MapClaims{"sub": "writer", "scope": "orders:read orders:write"})
		support := bearer(gojwt.MapClaims{"sub": "support", "roles": []string{"support"}})
		admin := bearer(gojwt.MapClaims{"sub": "admin", "roles": []string{"admin"}})
		impostor := bearer(gojwt.MapClaims{"sub": "ops-bot"})
		bot := map[string]string{"X-Api-Key": "key-ops"}

		fmt.Println("# a public endpoint serves anyone")
		call("anonymous", http.MethodGet, base+"/health", nil)
		fmt.Println("# the other endpoints need an authenticated request: 401")
		call("anonymous", http.MethodGet, base+"/orders", nil)
		fmt.Println("# scopes: reading needs orders:read, writing orders:write")
		call("reader", http.MethodGet, base+"/orders", reader)
		call("reader", http.MethodPost, base+"/orders", reader)
		call("writer", http.MethodPost, base+"/orders", writer)
		fmt.Println("# roles: deleting needs admin or support")
		call("writer", http.MethodDelete, base+"/orders/7", writer)
		call("support", http.MethodDelete, base+"/orders/7", support)
		fmt.Println("# patterns: the admin endpoints need admin")
		call("support", http.MethodGet, base+"/admin/stats", support)
		call("admin", http.MethodPost, base+"/admin/reindex", admin)
		fmt.Println("# the principal of an API key gets the roles of the configuration")
		call("ops-bot (api key)", http.MethodGet, base+"/admin/stats", bot)
		fmt.Println("# ... while a token of the same subject does not")
		call("ops-bot (token)", http.MethodGet, base+"/admin/stats", impostor)
		fmt.Println("# an endpoint no rule matches is denied by the policy, even to admin")
		call("admin", http.MethodGet, base+"/reports", admin)
		fmt.Println("# an unknown endpoint is answered with a 404, whatever the policy")
		call("anonymous", http.MethodGet, base+"/nowhere", nil)
	}()

	if err := a.Run(); err != nil {
		log.Fatal(err)
	}
}

// bearer returns the Authorization header of a token of the claims, valid
// for an hour, signed with the secret.
func bearer(claims gojwt.MapClaims) map[string]string {
	claims["exp"] = time.Now().Add(time.Hour).Unix()
	token, err := gojwt.NewWithClaims(gojwt.SigningMethodHS256, claims).SignedString([]byte(secret))
	if err != nil {
		log.Fatal(err)
	}
	return map[string]string{"Authorization": "Bearer " + token}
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

// call sends the request of the method, URL and headers as the client of
// the name, printing the status and the body of its response.
func call(client, method, url string, headers map[string]string) {
	req, err := http.NewRequest(method, url, nil)
	if err != nil {
		log.Println(err)
		return
	}
	for name, value := range headers {
		req.Header.Set(name, value)
	}
	fmt.Printf("> %s %s, as %s\n", method, req.URL.Path, client)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		log.Println(err)
		return
	}
	defer func() { _ = resp.Body.Close() }()
	data, _ := io.ReadAll(resp.Body)
	fmt.Printf("< %d %s\n", resp.StatusCode, strings.TrimSpace(string(data)))
}
