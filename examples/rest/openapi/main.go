// Command openapi shows the OpenAPI feature documenting the REST
// endpoints: the documentation fields of each flam.RestEndpoint, its
// summary, description, tags, and the Go types of its parameters, request
// and response, are turned into an OpenAPI 3.1 document, served as JSON
// by the server along with the Swagger UI page browsing it.
//
// Run it from the root of the repository:
//
//	go run ./examples/rest/openapi
//
// It needs no external service: the server listens on a free local port,
// the example fetches the document and prints a summary of it, then
// fetches the Swagger UI page, which a browser would render loading its
// scripts from a CDN, then closes the server. Run the program with a
// fixed address and open /docs in a browser to browse the API.
package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"slices"
	"strings"
	"time"

	"go.uber.org/dig"

	"github.com/cjdias/flam-in-go/pkg/flam"
	"github.com/cjdias/flam-in-go/pkg/flam/app"
	"github.com/cjdias/flam-in-go/pkg/flam/container"
	"github.com/cjdias/flam-in-go/pkg/flam/envelope"
	"github.com/cjdias/flam-in-go/pkg/flam/factory"
	"github.com/cjdias/flam-in-go/pkg/flam/rest"
	"github.com/cjdias/flam-in-go/pkg/flam/rest/openapi"
	"github.com/cjdias/flam-in-go/pkg/flam/rest/servers"
	"github.com/cjdias/flam-in-go/pkg/flam/rest/servers/standard"
	"github.com/cjdias/flam-in-go/pkg/flam/watchdog"
)

// Book is the data of the responses of the books endpoints. As a named
// struct, it is a component of the schemas of the document, referenced by
// the operations; its fields are named by their json tags, and required
// unless tagged omitempty.
type Book struct {
	Id        int       `json:"id"`
	Title     string    `json:"title"`
	Author    string    `json:"author"`
	Published time.Time `json:"published"`
	Tags      []string  `json:"tags,omitempty"`
}

// CreateBook is the body of the requests creating a book.
type CreateBook struct {
	Title  string `json:"title"`
	Author string `json:"author"`
}

// BookParams are the parameters of the requests of a book: its id, in the
// path, as the pattern has the {id} wildcard.
type BookParams struct {
	Id int `schema:"id"`
}

// ListParams are the query parameters of the list: the fields that are
// not wildcards of the pattern are query parameters, required when their
// schema tag says so.
type ListParams struct {
	Author string `schema:"author,required"`
	Start  int    `schema:"start"`
	Count  int    `schema:"count"`
}

// books is the endpoint register of the "api" group, its endpoints
// documented by their fields.
type books struct{}

// Group returns the group of the servers serving the endpoints.
func (books) Group() string {
	return "api"
}

// Register registers the endpoints with their documentation. The handler
// is the same for all: what matters here is the document.
func (books) Register(router flam.IRestRouter) error {
	handler := http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		_ = rest.WriteEnvelope(w, req, envelope.NewEnvelope())
	})
	for _, endpoint := range []flam.RestEndpoint{
		{Id: 1, Pattern: "GET /books", Summary: "List the books of an author", Tags: []string{"books"},
			Params: ListParams{}, Response: []Book{}},
		{Id: 2, Pattern: "GET /books/{id}", Summary: "Get a book", Tags: []string{"books"},
			Params: BookParams{}, Response: Book{}},
		{Id: 3, Pattern: "POST /books", Status: http.StatusCreated, Summary: "Create a book",
			Description: "Creates a book, answering it with its id.", Tags: []string{"books"},
			Request: CreateBook{}, Response: Book{}},
		{Id: 4, Pattern: "DELETE /books/{id}", Status: http.StatusNoContent, Summary: "Delete a book",
			Tags: []string{"books"}, Params: BookParams{}, Deprecated: true},
		{Id: 5, Pattern: "GET /books/events", Streaming: true, Summary: "Stream the changes of the books",
			Tags: []string{"events"}},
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
//	    service_id: 4
//	    servers:
//	      api: {driver: flam.rest.servers.driver.standard, address: 127.0.0.1:0}
//	    openapi:
//	      title: Library
//	      version: 2.1.0
//	      description: The books of the library.
//	      servers: [https://library.example.com]
//	      ui: {enabled: true}
func configuration() container.Bag {
	bag := container.Bag{}
	for path, value := range map[string]any{
		rest.ServiceIdConfigPath: 4,
		rest.ServerConfigPath + ".api": container.Bag{
			factory.ConfigFieldDriver:   standard.Driver,
			standard.ConfigFieldAddress: "127.0.0.1:0",
		},
		// the endpoints of the document serve the servers of the group
		// "api" by default, at /openapi.json, and the UI at /docs
		openapi.TitleConfigPath:       "Library",
		openapi.VersionConfigPath:     "2.1.0",
		openapi.DescriptionConfigPath: "The books of the library.",
		openapi.ServersConfigPath:     []any{"https://library.example.com"},
		openapi.UIConfigPath:          true,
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
	// openapi.NewBundle provides the endpoint register serving the
	// document of the endpoints of each server, and its UI.
	for _, b := range []flam.IBundle{rest.NewBundle(), servers.NewBundle(), openapi.NewBundle(), watchdog.NewBundle()} {
		if err := a.RegisterBundle(b); err != nil {
			log.Fatal(err)
		}
	}
	if err := a.Provide(func() flam.IRestEndpointRegister { return books{} }, dig.Group(rest.EndpointGroup)); err != nil {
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
		fmt.Println("> GET /openapi.json")
		summarize(get(base + "/openapi.json"))
		fmt.Println("> GET /docs")
		page := string(get(base + "/docs"))
		fmt.Printf("< the Swagger UI page, of %d bytes, loading the document: %v\n",
			len(page), strings.Contains(page, "/openapi.json"))
	}()

	if err := a.Run(); err != nil {
		log.Fatal(err)
	}
}

// summarize prints the main parts of the OpenAPI document: its info, its
// servers, its operations and their responses, and its schemas.
func summarize(data []byte) {
	var doc struct {
		OpenAPI string `json:"openapi"`
		Info    struct {
			Title, Version, Description string
		} `json:"info"`
		Servers []struct {
			URL string `json:"url"`
		} `json:"servers"`
		Paths map[string]map[string]struct {
			OperationId string                      `json:"operationId"`
			Summary     string                      `json:"summary"`
			Deprecated  bool                        `json:"deprecated"`
			Parameters  []struct{ Name, In string } `json:"parameters"`
			RequestBody json.RawMessage             `json:"requestBody"`
			Responses   map[string]struct {
				Ref     string                     `json:"$ref"`
				Content map[string]json.RawMessage `json:"content"`
			} `json:"responses"`
		} `json:"paths"`
		Components struct {
			Schemas map[string]json.RawMessage `json:"schemas"`
		} `json:"components"`
	}
	if err := json.Unmarshal(data, &doc); err != nil {
		log.Println(err)
		return
	}
	fmt.Printf("< OpenAPI %s: %q %s, %q\n", doc.OpenAPI, doc.Info.Title, doc.Info.Version, doc.Info.Description)
	for _, s := range doc.Servers {
		fmt.Println("  server:", s.URL)
	}
	for _, path := range sortedKeys(doc.Paths) {
		for _, method := range sortedKeys(doc.Paths[path]) {
			op := doc.Paths[path][method]
			fmt.Printf("  %-6s %-18s %-6s %q", strings.ToUpper(method), path, op.OperationId, op.Summary)
			if op.Deprecated {
				fmt.Print(" (deprecated)")
			}
			fmt.Println()
			for _, p := range op.Parameters {
				fmt.Printf("         parameter %s, in the %s\n", p.Name, p.In)
			}
			if op.RequestBody != nil {
				fmt.Println("         request body: JSON")
			}
			for _, status := range sortedKeys(op.Responses) {
				response := op.Responses[status]
				described := strings.Join(sortedKeys(response.Content), ", ")
				if response.Ref != "" {
					described = response.Ref
				} else if described == "" {
					described = "no content"
				}
				fmt.Printf("         response %s: %s\n", status, described)
			}
		}
	}
	fmt.Println("  schemas:", strings.Join(sortedKeys(doc.Components.Schemas), ", "))
	fmt.Println("  the schema of Book:", string(doc.Components.Schemas["Book"]))
}

// sortedKeys returns the keys of the map, sorted.
func sortedKeys[V any](m map[string]V) []string {
	keys := make([]string, 0, len(m))
	for key := range m {
		keys = append(keys, key)
	}
	slices.Sort(keys)
	return keys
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

// get returns the body of the response to a GET request of the URL.
func get(url string) []byte {
	resp, err := http.Get(url)
	if err != nil {
		log.Println(err)
		return nil
	}
	defer func() { _ = resp.Body.Close() }()
	data, _ := io.ReadAll(resp.Body)
	return data
}
