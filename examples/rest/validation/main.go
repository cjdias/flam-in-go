// Command validation shows the request helpers of the REST feature: the
// JSON bodies decoded and validated with a flam validator, whose failures
// are answered as envelope errors identified by the id of the param and
// the code of the rule, and the collections paginated by the query of the
// request, their envelope holding the pagination with the links to the
// previous and next pages.
//
// Run it from the root of the repository:
//
//	go run ./examples/rest/validation
//
// It needs no external service: it uses the application of full.New,
// which registers every feature, the validator and the translator
// included, serves on a free local port, calls the server, printing each
// request and response, then closes the server.
package main

import (
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/gorilla/schema"
	"go.uber.org/dig"

	"github.com/cjdias/flam-in-go/pkg/flam"
	"github.com/cjdias/flam-in-go/pkg/flam/app/full"
	"github.com/cjdias/flam-in-go/pkg/flam/container"
	"github.com/cjdias/flam-in-go/pkg/flam/envelope"
	"github.com/cjdias/flam-in-go/pkg/flam/factory"
	"github.com/cjdias/flam-in-go/pkg/flam/rest"
	"github.com/cjdias/flam-in-go/pkg/flam/rest/servers/standard"
	"github.com/cjdias/flam-in-go/pkg/flam/translator/translators/english"
	"github.com/cjdias/flam-in-go/pkg/flam/validator"
	envelopeconverter "github.com/cjdias/flam-in-go/pkg/flam/validator/converters/envelope"
	standardparser "github.com/cjdias/flam-in-go/pkg/flam/validator/parsers/standard"
	standardvalidator "github.com/cjdias/flam-in-go/pkg/flam/validator/validators/standard"
)

// user is a user of the API, the data of the responses.
type user struct {
	Id    int    `json:"id"`
	Name  string `json:"name"`
	Email string `json:"email"`
	Age   int    `json:"age"`
}

// createUser is the body of the requests creating a user. The validate
// tags hold the go-playground rules of each field, and the paramId tags
// the id of the field, set as the param id of the envelope errors, so that
// an error is identified as "s:<service>.e:<endpoint>.p:<param>.c:<rule>".
type createUser struct {
	Name  string `json:"name" validate:"required,min=2" paramId:"1"`
	Email string `json:"email" validate:"required,email" paramId:"2"`
	Age   int    `json:"age" validate:"gte=18" paramId:"3"`
}

// users is the endpoint register of the users collection, of the "api"
// group. It holds the validator of id "standard", taken from the
// validator factory, and the schema decoder of the rest bundle.
type users struct {
	decoder   *schema.Decoder
	validator flam.IValidator

	mu   sync.Mutex
	list []user
}

// Group returns the group of the servers serving the endpoints.
func (r *users) Group() string {
	return "api"
}

// Register registers the list and create endpoints.
func (r *users) Register(router flam.IRestRouter) error {
	if err := router.Handle(flam.RestEndpoint{Id: 1, Pattern: "GET /users"}, http.HandlerFunc(r.page)); err != nil {
		return err
	}
	return router.Handle(flam.RestEndpoint{Id: 2, Pattern: "POST /users", Status: http.StatusCreated},
		http.HandlerFunc(r.create))
}

// page answers a page of the users. rest.DecodePage decodes the "search",
// "start" and "count" query parameters into a rest.Page, the count
// bounded by rest.DefaultPageCount and rest.MaxPageCount, and
// Page.Envelope answers the items with the envelope.Pagination of the
// page, under "filter", its prev and next links leading to the path of
// the request.
func (r *users) page(w http.ResponseWriter, req *http.Request) {
	page, err := rest.DecodePage(r.decoder, req)
	if err != nil {
		_ = rest.WriteEnvelope(w, req, envelope.NewEnvelope().WithNewError(http.StatusBadRequest, err))
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	matching := []user{}
	for _, u := range r.list {
		if strings.Contains(u.Name, page.Search) {
			matching = append(matching, u)
		}
	}
	items := matching[min(page.Start, len(matching)):min(page.Start+page.Count, len(matching))]
	_ = rest.WriteEnvelope(w, req, page.Envelope(req, items, int64(len(matching))))
}

// create adds the user of the body. rest.DecodeJSONAndValidate decodes the
// body, then validates it, returning the envelope to answer with when
// either fails: a 400 for a body that is not JSON, or the envelope of the
// converter of the validator, holding one error per failed rule.
func (r *users) create(w http.ResponseWriter, req *http.Request) {
	var body createUser
	if env, ok := rest.DecodeJSONAndValidate(req, r.validator, &body); !ok {
		_ = rest.WriteEnvelope(w, req, env)
		return
	}
	r.mu.Lock()
	u := user{Id: len(r.list) + 1, Name: body.Name, Email: body.Email, Age: body.Age}
	r.list = append(r.list, u)
	r.mu.Unlock()
	_ = rest.WriteEnvelope(w, req, envelope.NewEnvelope(u))
}

// configuration returns the configuration of the application, the
// equivalent of the YAML:
//
//	flam:
//	  rest:
//	    service_id: 3
//	    servers:
//	      api: {driver: flam.rest.servers.driver.standard, address: 127.0.0.1:0}
//	  validator:
//	    defaults:
//	      validators: {converter: envelope}
//	      parsers:
//	        standard: {translator: en}
func configuration() container.Bag {
	bag := container.Bag{}
	for path, value := range map[string]any{
		rest.ServiceIdConfigPath: 3,
		rest.ServerConfigPath + ".api": container.Bag{
			factory.ConfigFieldDriver:   standard.Driver,
			standard.ConfigFieldAddress: "127.0.0.1:0",
		},
		// the validators answer envelopes, through the converter the
		// envelope converter bundle configures under its id
		validator.DefaultConverterConfigPath: envelopeconverter.Id,
		// the messages of the failures are translated in English
		standardparser.DefaultTranslatorConfigPath: english.Id,
	} {
		if err := bag.Set(path, value); err != nil {
			log.Fatal(err)
		}
	}
	return bag
}

func main() {
	// full.New registers every feature of flam, the REST servers, the
	// watchdog, the validator and the translator among them.
	a := full.New(configuration())
	defer func() {
		if err := a.Close(); err != nil {
			log.Println("close:", err)
		}
	}()

	// The register takes the validator configured by the bundle of the
	// standard validator driver, under its id.
	if err := a.Provide(func(decoder *schema.Decoder, validators flam.IValidatorFactory) (flam.IRestEndpointRegister, error) {
		v, err := validators.Get(standardvalidator.Id)
		if err != nil {
			return nil, err
		}
		return &users{decoder: decoder, validator: v, list: []user{
			{1, "ada", "ada@example.com", 36}, {2, "alan", "alan@example.com", 41},
			{3, "grace", "grace@example.com", 85}, {4, "linus", "linus@example.com", 54},
			{5, "barbara", "barbara@example.com", 60},
		}}, nil
	}, dig.Group(rest.EndpointGroup)); err != nil {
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
		fmt.Println("# a page of 2 users from the second, with links to the previous and next pages")
		call(http.MethodGet, base+"/users?start=1&count=2", "")
		fmt.Println("# the users whose name holds \"a\", in pages of the default count")
		call(http.MethodGet, base+"/users?search=a", "")
		fmt.Println("# a valid user is created")
		call(http.MethodPost, base+"/users", `{"name":"margaret","email":"margaret@example.com","age":34}`)
		fmt.Println("# a single failed rule: the problem identifies the param 2 and its rule")
		call(http.MethodPost, base+"/users", `{"name":"ken","email":"not-an-email","age":30}`)
		fmt.Println("# several failed rules: the problem of the first, and all of them under \"errors\"")
		call(http.MethodPost, base+"/users", `{"name":"x","age":12}`)
		fmt.Println("# a body that is not JSON never reaches the validator")
		call(http.MethodPost, base+"/users", `{"name":`)
	}()

	if err := a.Run(); err != nil {
		log.Fatal(err)
	}
	fmt.Println("the application run ended")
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

// call sends the request of the method, URL and JSON body, printing it
// with the status and the body of its response.
func call(method, url, body string) {
	req, err := http.NewRequest(method, url, strings.NewReader(body))
	if err != nil {
		log.Println(err)
		return
	}
	req.Header.Set("Content-Type", "application/json")
	fmt.Println(">", method, req.URL.RequestURI(), body)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		log.Println(err)
		return
	}
	defer func() { _ = resp.Body.Close() }()
	data, _ := io.ReadAll(resp.Body)
	fmt.Printf("< %d %s\n", resp.StatusCode, strings.TrimSpace(string(data)))
}
