// Command responses shows the envelope of the successful responses of a
// REST API: wrapping the data of a response, and describing the page of a
// paginated collection with its previous and next links. A local HTTP
// server answers with envelopes, and the example calls it and prints the
// JSON it gets.
//
// Run it from the root of the repository:
//
//	go run ./examples/envelope/responses
//
// It needs no external service: the server listens on a free local port
// for the time of the example.
package main

import (
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"

	"github.com/cjdias/flam-in-go/pkg/flam/envelope"
)

// user is the resource served by the API.
type user struct {
	Id   int    `json:"id"`
	Name string `json:"name"`
}

// users is the collection the API pages through.
var users = []user{
	{1, "ada"}, {2, "alan"}, {3, "barbara"}, {4, "edsger"}, {5, "grace"},
}

// getUser answers a single user, wrapped in an envelope: its data field
// holds the payload, and the errors and filter fields, empty, are left out
// of the JSON.
func getUser(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, envelope.NewEnvelope(users[0]))
}

// listUsers answers a page of the users matching the search parameter.
// WithPagination sets the filter of the envelope to the page description:
// the search term, the start offset, the count asked for and the total of
// matching items, along with the links of the previous and next pages,
// built on the given path so that a client follows them as they are.
func listUsers(w http.ResponseWriter, r *http.Request) {
	query := r.URL.Query()
	search := query.Get("search")
	start, _ := strconv.ParseInt(query.Get("start"), 10, 64)
	count, err := strconv.ParseInt(query.Get("count"), 10, 64)
	if err != nil {
		count = 2
	}

	var matching []user
	for _, u := range users {
		if strings.Contains(u.Name, search) {
			matching = append(matching, u)
		}
	}
	total := int64(len(matching))
	end := min(start+count, total)
	page := []user{}
	if start < total {
		page = matching[start:end]
	}

	env := envelope.NewEnvelope(page).WithPagination(search, start, count, total, "/users")
	writeJSON(w, http.StatusOK, env)
}

// writeJSON writes the value as the JSON body of the response.
func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	// without HTML escaping, so that the & of the links is written as is
	enc := json.NewEncoder(w)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(v); err != nil {
		log.Println("encode:", err)
	}
}

func main() {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /users/1", getUser)
	mux.HandleFunc("GET /users", listUsers)
	server := httptest.NewServer(mux)
	defer server.Close()

	fmt.Println("1. A single resource: the data of the envelope")
	get(server.URL + "/users/1")

	// The client follows the next links of the pages until the last one,
	// which has none: the filter of the envelope tells it where to go.
	fmt.Println("2. A paginated collection, following the next links")
	next := "/users?count=2&start=0"
	for next != "" {
		body := get(server.URL + next)
		var env struct {
			Filter envelope.Pagination `json:"filter"`
		}
		if err := json.Unmarshal(body, &env); err != nil {
			log.Fatal(err)
		}
		next = env.Filter.Next
	}

	// The search term is kept in the links, encoded, so that the pages
	// stay filtered.
	fmt.Println("3. A filtered collection")
	get(server.URL + "/users?search=a&count=2&start=2")

	// Envelopes are values: every With method returns a changed copy, so
	// that a base envelope can be shared and specialised.
	fmt.Println("4. Envelopes are values")
	base := envelope.NewEnvelope(users)
	paged := base.WithPagination("", 0, 2, 5)
	fmt.Printf("   base filter: %v, paged filter: %+v\n", base.Filter, *paged.Filter.(*envelope.Pagination))
}

// get requests the URL, prints the body of its response and returns it.
func get(url string) []byte {
	resp, err := http.Get(url)
	if err != nil {
		log.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		log.Fatal(err)
	}
	fmt.Printf("   GET %s -> %d %s", strings.TrimPrefix(url, "http://"+resp.Request.Host), resp.StatusCode, body)
	return body
}
