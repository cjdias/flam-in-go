// Command https serves a REST API over HTTPS: the standard server serves
// TLS when its configuration names the PEM files of a certificate and its
// private key. It also shows the secure middleware sending the
// Strict-Transport-Security header over TLS only, as the browsers ignore
// it otherwise.
//
// Run it from the root of the repository:
//
//	go run ./examples/rest/https
//
// It needs no external service: a self-signed certificate of 127.0.0.1 is
// generated in memory, written to a temporary directory removed at the
// end, and trusted by the client of the example, which calls the server
// on a free local port, printing the responses, then closes the server.
package main

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"log"
	"math/big"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"go.uber.org/dig"

	"github.com/cjdias/flam-in-go/pkg/flam"
	"github.com/cjdias/flam-in-go/pkg/flam/app"
	"github.com/cjdias/flam-in-go/pkg/flam/container"
	"github.com/cjdias/flam-in-go/pkg/flam/envelope"
	"github.com/cjdias/flam-in-go/pkg/flam/factory"
	"github.com/cjdias/flam-in-go/pkg/flam/rest"
	"github.com/cjdias/flam-in-go/pkg/flam/rest/middlewares"
	"github.com/cjdias/flam-in-go/pkg/flam/rest/middlewares/secure"
	"github.com/cjdias/flam-in-go/pkg/flam/rest/servers"
	"github.com/cjdias/flam-in-go/pkg/flam/rest/servers/standard"
	"github.com/cjdias/flam-in-go/pkg/flam/watchdog"
)

// hello is the endpoint register of the "api" group, answering whether
// the request came over TLS.
type hello struct{}

// Group returns the group of the servers serving the endpoints.
func (hello) Group() string {
	return "api"
}

// Register registers the endpoint.
func (hello) Register(router flam.IRestRouter) error {
	return router.Handle(flam.RestEndpoint{Id: 1, Pattern: "GET /hello"},
		http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
			_ = rest.WriteEnvelope(w, req, envelope.NewEnvelope(map[string]any{
				"tls": req.TLS != nil, "protocol": req.Proto,
			}))
		}))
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
//	        cert_file: /etc/api/cert.pem
//	        key_file: /etc/api/key.pem
//	        middlewares: [secure]
func configuration(certFile, keyFile string) container.Bag {
	bag := container.Bag{}
	for path, value := range map[string]any{
		rest.ServerConfigPath + ".api": container.Bag{
			factory.ConfigFieldDriver:       standard.Driver,
			standard.ConfigFieldAddress:     "127.0.0.1:0",
			standard.ConfigFieldCertFile:    certFile,
			standard.ConfigFieldKeyFile:     keyFile,
			standard.ConfigFieldMiddlewares: []any{secure.Id},
		},
	} {
		if err := bag.Set(path, value); err != nil {
			log.Fatal(err)
		}
	}
	return bag
}

func main() {
	dir, err := os.MkdirTemp("", "flam-https-*")
	if err != nil {
		log.Fatal(err)
	}
	defer func() { _ = os.RemoveAll(dir) }()
	certFile, keyFile, certPEM := certificate(dir)

	a := app.New(configuration(certFile, keyFile))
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
	if err := a.Provide(func() flam.IRestEndpointRegister { return hello{} }, dig.Group(rest.EndpointGroup)); err != nil {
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
		address, err := waitListening(server)
		if err != nil {
			log.Println(err)
			return
		}
		// a client trusting the self-signed certificate only, trying
		// HTTP/2, which the server negotiates over TLS
		roots := x509.NewCertPool()
		roots.AppendCertsFromPEM(certPEM)
		trusting := &http.Client{Transport: &http.Transport{
			TLSClientConfig:   &tls.Config{RootCAs: roots},
			ForceAttemptHTTP2: true,
		}}

		fmt.Println("# a client trusting the certificate: served over TLS, with the HSTS header")
		call(trusting, "https://"+address+"/hello")
		// the failed handshakes are reported by the server to its logger
		// adaptor, or to the standard logger without one, as here
		fmt.Println("# a client not trusting it: the TLS handshake fails")
		call(http.DefaultClient, "https://"+address+"/hello")
		fmt.Println("# plain HTTP to the TLS port: refused by the server with a 400")
		call(http.DefaultClient, "http://"+address+"/hello")
	}()

	if err := a.Run(); err != nil {
		log.Fatal(err)
	}
}

// certificate generates a self-signed certificate of 127.0.0.1, valid for
// an hour, writing its PEM file and the one of its private key in the
// directory, and returning their paths and the PEM of the certificate.
func certificate(dir string) (certFile, keyFile string, certPEM []byte) {
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		log.Fatal(err)
	}
	template := &x509.Certificate{
		SerialNumber: big.NewInt(1),
		Subject:      pkix.Name{CommonName: "flam example"},
		NotBefore:    time.Now().Add(-time.Minute),
		NotAfter:     time.Now().Add(time.Hour),
		KeyUsage:     x509.KeyUsageDigitalSignature | x509.KeyUsageCertSign,
		ExtKeyUsage:  []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		IPAddresses:  []net.IP{net.ParseIP("127.0.0.1")},
		IsCA:         true,

		BasicConstraintsValid: true,
	}
	der, err := x509.CreateCertificate(rand.Reader, template, template, &key.PublicKey, key)
	if err != nil {
		log.Fatal(err)
	}
	keyDER, err := x509.MarshalPKCS8PrivateKey(key)
	if err != nil {
		log.Fatal(err)
	}
	certPEM = pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})
	certFile, keyFile = filepath.Join(dir, "cert.pem"), filepath.Join(dir, "key.pem")
	if err := os.WriteFile(certFile, certPEM, 0o600); err != nil {
		log.Fatal(err)
	}
	if err := os.WriteFile(keyFile, pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: keyDER}), 0o600); err != nil {
		log.Fatal(err)
	}
	return certFile, keyFile, certPEM
}

// waitListening waits, for 5 seconds at most, until the server listens,
// returning its address.
func waitListening(server flam.IRestServer) (string, error) {
	for range 500 {
		if address := server.Address(); !strings.HasSuffix(address, ":0") {
			return address, nil
		}
		time.Sleep(10 * time.Millisecond)
	}
	return "", errors.New("the server did not start listening")
}

// call sends a GET request of the URL with the client, printing the
// status, the Strict-Transport-Security header and the body of its
// response, or the error of the request.
func call(client *http.Client, url string) {
	fmt.Println("> GET", url)
	resp, err := client.Get(url)
	if err != nil {
		fmt.Println("< error:", err)
		return
	}
	defer func() { _ = resp.Body.Close() }()
	data, _ := io.ReadAll(resp.Body)
	fmt.Printf("< %d %s\n", resp.StatusCode, strings.TrimSpace(string(data)))
	if hsts := resp.Header.Get("Strict-Transport-Security"); hsts != "" {
		fmt.Println("  Strict-Transport-Security:", hsts)
	}
}
