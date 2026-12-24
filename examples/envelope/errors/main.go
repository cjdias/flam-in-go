// Command errors shows how a REST API reports its errors with envelopes:
// creating envelope errors from Go errors, a *flam.Error giving them its
// context, identifying them by the ids of the service, the endpoint, the
// param and the error code, reporting several errors at once, and writing
// the response as the RFC 9457 problem details of its first error. A local
// HTTP server answers with such problems, and the example calls it and
// prints what it gets.
//
// Run it from the root of the repository:
//
//	go run ./examples/envelope/errors
//
// It needs no external service: the server listens on a free local port
// for the time of the example.
package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/http/httptest"
	"strings"

	"github.com/cjdias/flam-in-go/pkg/flam"
	"github.com/cjdias/flam-in-go/pkg/flam/envelope"
)

// The ids identifying where an error comes from: the service, then the
// endpoint within it, then the param of the request in error, then the
// code of the error. They form the id of the error, such as
// "s:7.e:2.p:1.c:10", which a client can match whatever the language of
// the message, and which tells the support where to look.
const (
	serviceId = 7

	endpointGetUser    = 1
	endpointCreateUser = 2

	paramName  = 1
	paramEmail = 2

	codeNotFound = 10
	codeRequired = 20
	codeInvalid  = 21
)

// errUserNotFound is the sentinel error of the service for a missing user,
// wrapped in *flam.Error values carrying the id of the user looked for.
var errUserNotFound = errors.New("user not found")

// findUser fails as a flam service would: with a *flam.Error wrapping a
// sentinel error, and holding the details of the failure in its context.
func findUser(id string) error {
	return flam.NewWrappedError(errUserNotFound, "unable to find user").With("user", id)
}

// getUser answers a missing user with a problem of status 404. NewError
// takes the message of the error, and merges in the context of the first
// *flam.Error of its chain, so that the details of the failure reach the
// client without copying them by hand: keep internal details out of such
// errors, as the context is sent in the response.
func getUser(w http.ResponseWriter, r *http.Request) {
	err := findUser(r.PathValue("id"))
	env := envelope.NewEnvelope().
		WithError(envelope.NewError(http.StatusNotFound, err).WithErrorId(codeNotFound)).
		// the service and endpoint ids are set on every error of the
		// envelope at once, typically by the code serving the endpoint
		WithServiceId(serviceId).
		WithEndpointId(endpointGetUser)
	writeProblem(w, env)
}

// createUser validates its body and reports every invalid param at once:
// each error of the envelope names its param, and the problem holds them
// all at "errors", its own members describing the first one.
func createUser(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Name  string `json:"name"`
		Email string `json:"email"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		// the decoding error, with extra context given as a map
		writeProblem(w, envelope.NewEnvelope().
			WithNewError(http.StatusBadRequest, err, map[string]any{"hint": "send a JSON object"}).
			WithServiceId(serviceId).
			WithEndpointId(endpointCreateUser))
		return
	}

	env := envelope.NewEnvelope()
	if body.Name == "" {
		env = env.WithError(envelope.NewError(http.StatusUnprocessableEntity, errors.New("name is required")).
			WithParamId(paramName).
			WithErrorId(codeRequired))
	}
	if body.Email == "" || body.Email[0] == '@' {
		env = env.WithError(envelope.NewError(http.StatusUnprocessableEntity, errors.New("email is invalid")).
			WithParamId(paramEmail).
			WithErrorId(codeInvalid).
			WithContext("value", body.Email))
	}
	if len(env.Errors) > 0 {
		writeProblem(w, env.WithServiceId(serviceId).WithEndpointId(endpointCreateUser))
		return
	}
	w.WriteHeader(http.StatusCreated)
}

// writeProblem writes the envelope as the problem details of its first
// error, with the problem content type, and the status of the problem: the
// status of that error, or 500 when it is not an error status.
func writeProblem(w http.ResponseWriter, env envelope.Envelope) {
	problem := envelope.NewProblem(env)
	w.Header().Set("Content-Type", envelope.ContentTypeProblem)
	w.WriteHeader(problem.Status)
	if err := json.NewEncoder(w).Encode(problem); err != nil {
		log.Println("encode:", err)
	}
}

func main() {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /users/{id}", getUser)
	mux.HandleFunc("POST /users", createUser)
	server := httptest.NewServer(mux)
	defer server.Close()

	fmt.Println("1. A missing user: the context of the *flam.Error reaches the client")
	call(server, http.MethodGet, "/users/42", "")

	fmt.Println("2. An invalid body: several errors, each naming its param")
	call(server, http.MethodPost, "/users", `{"name":"","email":"@nowhere"}`)

	fmt.Println("3. A body that is not JSON: an error with extra context")
	call(server, http.MethodPost, "/users", `not json`)

	fmt.Println("4. A valid body")
	call(server, http.MethodPost, "/users", `{"name":"ada","email":"ada@example.com"}`)

	// An envelope error is an error too, whose message is the message of
	// the error it was made of, or the text of its status without one.
	fmt.Println("5. Envelope errors are errors")
	e := envelope.NewError(http.StatusConflict, nil).WithServiceId(serviceId).WithErrorId("duplicate")
	fmt.Printf("   message %q, id %q (a code that is not a number is written as is)\n", e.Error(), e.Id)
	fmt.Printf("   an envelope without error is a problem of status %d\n", envelope.NewProblem(envelope.NewEnvelope()).Status)
}

// call sends the request to the server and prints its response.
func call(server *httptest.Server, method, path, body string) {
	var reader io.Reader
	if body != "" {
		reader = strings.NewReader(body)
	}
	req, err := http.NewRequest(method, server.URL+path, reader)
	if err != nil {
		log.Fatal(err)
	}
	resp, err := server.Client().Do(req)
	if err != nil {
		log.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	out, err := io.ReadAll(resp.Body)
	if err != nil {
		log.Fatal(err)
	}
	fmt.Printf("   %s %s -> %d %s\n", method, path, resp.StatusCode, resp.Header.Get("Content-Type"))
	if len(out) > 0 {
		fmt.Printf("   %s", out)
	}
}
