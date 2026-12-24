// Command jwt shows the jwt middleware authenticating the requests by the
// JSON Web Token of their "Authorization: Bearer" header, with each kind
// of key it verifies the tokens with: a shared HMAC secret, a PEM public
// key, and the keys of a JSON Web Key Set fetched from an identity
// provider. The claims of a valid token are given to the handler, and its
// subject becomes the principal of the request, for the other middlewares
// such as the rate limiter.
//
// Run it from the root of the repository:
//
//	go run ./examples/rest/jwt
//
// It needs no external service: the tokens are signed by the example
// itself, with keys generated in memory, the key set is served over TLS
// by an httptest server standing for the identity provider, fetched with
// a flam client trusting its certificate, and the three REST servers
// listen on free local ports. The example calls them,
// printing the requests and responses, then closes them.
package main

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/http/httptest"
	"strings"
	"time"

	gojwt "github.com/golang-jwt/jwt/v5"
	"go.uber.org/dig"

	"github.com/cjdias/flam-in-go/pkg/flam"
	"github.com/cjdias/flam-in-go/pkg/flam/app"
	"github.com/cjdias/flam-in-go/pkg/flam/client"
	"github.com/cjdias/flam-in-go/pkg/flam/container"
	"github.com/cjdias/flam-in-go/pkg/flam/envelope"
	"github.com/cjdias/flam-in-go/pkg/flam/factory"
	"github.com/cjdias/flam-in-go/pkg/flam/rest"
	"github.com/cjdias/flam-in-go/pkg/flam/rest/middlewares"
	"github.com/cjdias/flam-in-go/pkg/flam/rest/middlewares/jwt"
	"github.com/cjdias/flam-in-go/pkg/flam/rest/servers"
	"github.com/cjdias/flam-in-go/pkg/flam/rest/servers/standard"
	"github.com/cjdias/flam-in-go/pkg/flam/watchdog"
)

// secret is the HMAC secret shared by the issuer of the tokens and the
// API: at least 32 bytes for HS256, the length of its hash.
const secret = "an example secret of 32 bytes ok"

// me is the endpoint register of the "api" group, served by the three
// servers, answering the principal and the claims of the request.
type me struct{}

// Group returns the group of the servers serving the endpoints.
func (me) Group() string {
	return "api"
}

// Register registers the endpoint.
func (me) Register(router flam.IRestRouter) error {
	return router.Handle(flam.RestEndpoint{Id: 1, Pattern: "GET /me"},
		http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
			// rest.PrincipalOf reads the principal any authentication
			// middleware set, here the subject of the token, and
			// jwt.ClaimsOf the claims of the token
			principal, _ := rest.PrincipalOf(req.Context())
			claims, _ := jwt.ClaimsOf(req.Context())
			_ = rest.WriteEnvelope(w, req, envelope.NewEnvelope(map[string]any{
				"principal": principal, "name": claims["name"],
			}))
		}))
}

// idpClientId is the id of the client fetching the key set, in the client
// factory, named by the jwks_client field of the jwt_jwks middleware.
const idpClientId = "idp"

// tlsClient is a flam.IClient sending the requests with an *http.Client,
// here the client of the httptest server, trusting its self-signed
// certificate. The standard client driver of the client feature builds
// its own transport, from the system certificates: a client of a custom
// transport is created by the application and stored in the client
// factory instead.
type tlsClient struct {
	http *http.Client
}

// compile time check that tlsClient implements IClient
var _ flam.IClient = (*tlsClient)(nil)

// Id returns the id of the client in the client factory.
func (c *tlsClient) Id() string { return idpClientId }

// Close closes the idle connections of the client. The client factory
// calls it when it closes, along with the application.
func (c *tlsClient) Close() error {
	c.http.CloseIdleConnections()
	return nil
}

// Do sends the request, as http.Client.Do does.
func (c *tlsClient) Do(req *http.Request) (*http.Response, error) {
	return c.http.Do(req)
}

// Request sends the request of the method, for the URL, with the body,
// under the context.
func (c *tlsClient) Request(ctx context.Context, method, url string, body io.Reader) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, method, url, body)
	if err != nil {
		return nil, err
	}
	return c.Do(req)
}

// configuration returns the configuration of the application, the
// equivalent of the YAML:
//
//	flam:
//	  rest:
//	    servers:
//	      hmac: {driver: flam.rest.servers.driver.standard, address: 127.0.0.1:0, group: api, middlewares: [jwt_hmac]}
//	      pem:  {driver: flam.rest.servers.driver.standard, address: 127.0.0.1:0, group: api, middlewares: [jwt_pem]}
//	      jwks: {driver: flam.rest.servers.driver.standard, address: 127.0.0.1:0, group: api, middlewares: [jwt_jwks]}
//	    middlewares:
//	      jwt_hmac:
//	        driver: flam.rest.middlewares.driver.jwt
//	        algorithms: [HS256]
//	        secret: an example secret of 32 bytes ok
//	        issuer: https://auth.example.com
//	        audience: orders-api
//	        leeway: 5s
//	      jwt_pem:
//	        driver: flam.rest.middlewares.driver.jwt
//	        algorithms: [ES256]
//	        public_key: |
//	          -----BEGIN PUBLIC KEY-----
//	          ...
//	      jwt_jwks:
//	        driver: flam.rest.middlewares.driver.jwt
//	        algorithms: [ES256]
//	        jwks_url: https://idp.example.com/jwks
//	        jwks_client: idp
//	        optional: true
func configuration(publicKeyPEM, jwksURL string) container.Bag {
	bag := container.Bag{}
	server := func(middleware string) container.Bag {
		return container.Bag{
			factory.ConfigFieldDriver:       standard.Driver,
			standard.ConfigFieldAddress:     "127.0.0.1:0",
			standard.ConfigFieldGroup:       "api",
			standard.ConfigFieldMiddlewares: []any{middleware},
		}
	}
	for path, value := range map[string]any{
		rest.ServerConfigPath + ".hmac": server("jwt_hmac"),
		rest.ServerConfigPath + ".pem":  server("jwt_pem"),
		rest.ServerConfigPath + ".jwks": server("jwt_jwks"),
		// HS256 tokens of the shared secret, of the issuer and for the
		// audience given, valid in time with 5 seconds of leeway
		rest.MiddlewareConfigPath + ".jwt_hmac": container.Bag{
			factory.ConfigFieldDriver: jwt.Driver,
			jwt.ConfigFieldAlgorithms: []any{"HS256"},
			jwt.ConfigFieldSecret:     secret,
			jwt.ConfigFieldIssuer:     "https://auth.example.com",
			jwt.ConfigFieldAudience:   "orders-api",
			jwt.ConfigFieldLeeway:     "5s",
		},
		// ES256 tokens verified with the PEM public key of the issuer
		rest.MiddlewareConfigPath + ".jwt_pem": container.Bag{
			factory.ConfigFieldDriver: jwt.Driver,
			jwt.ConfigFieldAlgorithms: []any{"ES256"},
			jwt.ConfigFieldPublicKey:  publicKeyPEM,
		},
		// ES256 tokens verified with the key of the key set named by
		// their "kid" header; optional: a request without token is
		// served, without claims nor principal. The key set is fetched
		// with the client of the id from the client factory, rather
		// than with a plain HTTP client.
		rest.MiddlewareConfigPath + ".jwt_jwks": container.Bag{
			factory.ConfigFieldDriver: jwt.Driver,
			jwt.ConfigFieldAlgorithms: []any{"ES256"},
			jwt.ConfigFieldJWKSURL:    jwksURL,
			jwt.ConfigFieldJWKSClient: idpClientId,
			jwt.ConfigFieldOptional:   true,
		},
	} {
		if err := bag.Set(path, value); err != nil {
			log.Fatal(err)
		}
	}
	return bag
}

func main() {
	// The keys of the issuers: an ECDSA P-256 key whose public key is
	// given as PEM, and another one published in the key set of the
	// identity provider.
	pemKey, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		log.Fatal(err)
	}
	der, err := x509.MarshalPKIXPublicKey(&pemKey.PublicKey)
	if err != nil {
		log.Fatal(err)
	}
	publicKeyPEM := string(pem.EncodeToMemory(&pem.Block{Type: "PUBLIC KEY", Bytes: der}))
	jwksKey, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		log.Fatal(err)
	}

	// The identity provider serves its key set over TLS: the middleware
	// only fetches the key sets from https URLs.
	idp := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		fmt.Println("  (the identity provider serves its key set)")
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"keys": []any{jwk("key-1", &jwksKey.PublicKey)}})
	}))
	defer idp.Close()
	// The certificate of the httptest server is self-signed, which the
	// plain HTTP client of the middleware would refuse. A real identity
	// provider has a certificate of a public authority, and needs no
	// client; here the middleware fetches the key set with the client
	// named by jwt.ConfigFieldJWKSClient, stored below.

	a := app.New(configuration(publicKeyPEM, idp.URL+"/jwks"))
	defer func() {
		if err := a.Close(); err != nil {
			log.Println("close:", err)
		}
	}()
	// The client bundle provides the client factory, from which the jwt
	// middleware takes the client named by its jwks_client field.
	for _, b := range []flam.IBundle{
		client.NewBundle(), rest.NewBundle(), servers.NewBundle(), middlewares.NewBundle(), watchdog.NewBundle(),
	} {
		if err := a.RegisterBundle(b); err != nil {
			log.Fatal(err)
		}
	}
	// The client of the httptest server, trusting its certificate, is
	// stored in the client factory under the id the middleware names,
	// before the boot creates the middleware. A client stored needs no
	// configuration, and the factory closes it when it closes.
	if err := a.Invoke(func(clients flam.IClientFactory) error {
		return clients.Store(idpClientId, &tlsClient{http: idp.Client()})
	}); err != nil {
		log.Fatal(err)
	}
	if err := a.Provide(func() flam.IRestEndpointRegister { return me{} }, dig.Group(rest.EndpointGroup)); err != nil {
		log.Fatal(err)
	}

	if err := a.Boot(); err != nil {
		log.Fatal(err)
	}
	running := map[string]flam.IRestServer{}
	if err := a.Invoke(func(f flam.IRestServerFactory) error {
		for _, id := range f.Available() {
			server, err := f.Get(id)
			if err != nil {
				return err
			}
			running[id] = server
		}
		return nil
	}); err != nil {
		log.Fatal(err)
	}

	go func() {
		defer func() {
			for _, server := range running {
				_ = server.Close()
			}
		}()
		bases := map[string]string{}
		for id, server := range running {
			base, err := waitListening(server)
			if err != nil {
				log.Println(err)
				return
			}
			bases[id] = base + "/me"
		}

		now := time.Now()
		valid := gojwt.MapClaims{
			"sub": "user-1", "name": "Ada", "iss": "https://auth.example.com", "aud": "orders-api",
			"iat": now.Unix(), "exp": now.Add(time.Hour).Unix(),
		}
		with := func(changes gojwt.MapClaims) gojwt.MapClaims {
			claims := gojwt.MapClaims{}
			for k, v := range valid {
				claims[k] = v
			}
			for k, v := range changes {
				if v == nil {
					delete(claims, k)
				} else {
					claims[k] = v
				}
			}
			return claims
		}

		fmt.Println("## HMAC secret (HS256)")
		fmt.Println("# a valid token: its subject is the principal")
		call(bases["hmac"], sign(gojwt.SigningMethodHS256, []byte(secret), "", valid))
		fmt.Println("# no token: 401, with the Bearer challenge")
		call(bases["hmac"], "")
		fmt.Println("# an expired token, beyond the leeway")
		call(bases["hmac"], sign(gojwt.SigningMethodHS256, []byte(secret), "",
			with(gojwt.MapClaims{"exp": now.Add(-time.Minute).Unix()})))
		fmt.Println("# a token for another audience")
		call(bases["hmac"], sign(gojwt.SigningMethodHS256, []byte(secret), "",
			with(gojwt.MapClaims{"aud": "billing-api"})))
		fmt.Println("# a token without expiration, required by default")
		call(bases["hmac"], sign(gojwt.SigningMethodHS256, []byte(secret), "", with(gojwt.MapClaims{"exp": nil})))
		fmt.Println("# a token signed with another secret")
		call(bases["hmac"], sign(gojwt.SigningMethodHS256, []byte("another secret of at least 32 b!"), "", valid))
		fmt.Println("# an unsigned token (alg none) is never accepted")
		call(bases["hmac"], sign(gojwt.SigningMethodNone, gojwt.UnsafeAllowNoneSignatureType, "", valid))

		fmt.Println("## PEM public key (ES256)")
		call(bases["pem"], sign(gojwt.SigningMethodES256, pemKey, "", with(gojwt.MapClaims{"sub": "user-2"})))
		fmt.Println("# a token signed with the HMAC algorithm: no algorithm confusion")
		call(bases["pem"], sign(gojwt.SigningMethodHS256, []byte(secret), "", valid))

		fmt.Println("## JSON Web Key Set (ES256), optional")
		fmt.Println("# the key set is fetched when a token first needs it, then kept")
		call(bases["jwks"], sign(gojwt.SigningMethodES256, jwksKey, "key-1", with(gojwt.MapClaims{"sub": "user-3"})))
		call(bases["jwks"], sign(gojwt.SigningMethodES256, jwksKey, "key-1", with(gojwt.MapClaims{"sub": "user-4"})))
		fmt.Println("# without token, the optional middleware serves the request, without principal")
		call(bases["jwks"], "")
		fmt.Println("# an invalid token is refused even by an optional middleware")
		call(bases["jwks"], sign(gojwt.SigningMethodES256, pemKey, "key-1", valid))
	}()

	if err := a.Run(); err != nil {
		log.Fatal(err)
	}
}

// sign returns the token of the claims, signed with the method and key,
// and naming the key id in its header, unless empty.
func sign(method gojwt.SigningMethod, key any, kid string, claims gojwt.MapClaims) string {
	token := gojwt.NewWithClaims(method, claims)
	if kid != "" {
		token.Header["kid"] = kid
	}
	signed, err := token.SignedString(key)
	if err != nil {
		log.Fatal(err)
	}
	return signed
}

// jwk returns the JSON Web Key of the ECDSA P-256 public key, of the id,
// as an identity provider publishes it.
func jwk(kid string, key *ecdsa.PublicKey) map[string]any {
	point, err := key.Bytes() // 0x04 || X || Y
	if err != nil {
		log.Fatal(err)
	}
	b64 := base64.RawURLEncoding.EncodeToString
	return map[string]any{
		"kty": "EC", "crv": "P-256", "kid": kid, "alg": "ES256", "use": "sig",
		"x": b64(point[1:33]), "y": b64(point[33:]),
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

// call sends a GET request of the URL, with the bearer token unless
// empty, printing the status, the WWW-Authenticate header and the body of
// its response.
func call(url, token string) {
	req, err := http.NewRequest(http.MethodGet, url, nil)
	if err != nil {
		log.Println(err)
		return
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
		fmt.Printf("> GET /me (Bearer %.20s...)\n", token)
	} else {
		fmt.Println("> GET /me (no token)")
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		log.Println(err)
		return
	}
	defer func() { _ = resp.Body.Close() }()
	data, _ := io.ReadAll(resp.Body)
	fmt.Printf("< %d %s\n", resp.StatusCode, strings.TrimSpace(string(data)))
	if challenge := resp.Header.Get("WWW-Authenticate"); challenge != "" {
		fmt.Println("  WWW-Authenticate:", challenge)
	}
}
