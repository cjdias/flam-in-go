package rest

import (
	"encoding/json"
	"net/http"

	"github.com/cjdias/flam-in-go/pkg/flam/envelope"
)

// WriteEnvelope writes the envelope as the JSON response to the request.
//
// The ids of the service and of the endpoint held by the context of the
// request, read by [EndpointOf], are set on the errors of the envelope. An
// envelope with errors is written as the [envelope.Problem] of its first
// error, of the [envelope.ContentTypeProblem] content type, with its
// status, or 500 when out of the 400 to 599 range. An envelope with no
// error is written as it is, with the status of the endpoint, or 200 when
// unset. A response of a status allowing no body, such as 204, is written
// without body.
//
// The Content-Length and Content-Encoding headers set beforehand, such as
// by the handler before failing, are removed, as they would not describe
// the envelope, along with the ETag, Last-Modified and
// Content-Disposition ones for an envelope with errors, as they would not
// describe the error.
//
// It fails with ErrEncode when the envelope cannot be encoded, writing
// nothing, and with ErrWrite when the response cannot be written.
func WriteEnvelope(
	w http.ResponseWriter,
	req *http.Request,
	env envelope.Envelope,
) error {
	endpoint, _ := EndpointOf(req.Context())
	env = env.WithServiceId(endpoint.ServiceId).WithEndpointId(endpoint.Id)

	status, contentType, value := http.StatusOK, contentTypeJSON, any(env)
	switch {
	case len(env.Errors) > 0:
		problem := envelope.NewProblem(env)
		status, contentType, value = problem.Status, envelope.ContentTypeProblem, problem
	case endpoint.Status != 0:
		status = endpoint.Status
	}

	data, err := json.Marshal(value)
	if err != nil {
		return newErrEncode(writeEnvelopeMessage, err)
	}

	header := w.Header()
	// the headers describing the body the handler meant to write would
	// describe the envelope wrongly, such as with a length or an encoding
	// it does not have
	for _, name := range representationHeaders {
		header.Del(name)
	}
	if len(env.Errors) > 0 {
		for _, name := range validatorHeaders {
			header.Del(name)
		}
	}
	header.Set("Content-Type", contentType)
	w.WriteHeader(status)
	if !bodyAllowed(status) {
		return nil
	}
	if _, err := w.Write(data); err != nil {
		return newErrWrite(writeEnvelopeMessage, err)
	}
	return nil
}

// writeEnvelopeMessage is the message of the errors returned by
// WriteEnvelope.
const writeEnvelopeMessage = "unable to write rest envelope"

// representationHeaders are the headers describing the body of a
// response that WriteEnvelope removes, as they do not describe the
// envelope it writes.
var representationHeaders = []string{"Content-Length", "Content-Encoding"}

// validatorHeaders are the headers describing the resource of a response
// that WriteEnvelope removes when writing an error, as they do not
// describe it.
var validatorHeaders = []string{"ETag", "Last-Modified", "Content-Disposition"}

// bodyAllowed reports whether a response of the status, a final one, may
// have a body.
func bodyAllowed(
	status int,
) bool {
	return status != http.StatusNoContent && status != http.StatusNotModified
}
