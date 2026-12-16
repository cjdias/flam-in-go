package nats

import (
	"errors"
	"fmt"
	neturl "net/url"
	"strings"

	"github.com/cjdias/flam-in-go/pkg/flam"
)

var (
	// ErrInvalidField is the error wrapped by the error returned from the
	// creator when a field of the broker configuration, or its default,
	// does not hold a value of the expected type and range, or when the
	// stream is missing with JetStream.
	ErrInvalidField = errors.New("invalid nats broker field")

	// ErrConnect is the error wrapped, along with the error of the client,
	// by the error returned from the creator when it cannot connect to the
	// server.
	ErrConnect = errors.New("unable to connect nats broker")

	// ErrStream is the error wrapped, along with the error of JetStream,
	// by the error returned from the creator when the stream cannot be
	// created or updated with its subjects.
	ErrStream = errors.New("unable to create nats broker stream")
)

// newErrInvalidField returns the error wrapping ErrInvalidField with the
// message and the ErrorFieldID and ErrorFieldField context fields.
func newErrInvalidField(
	message string,
	id string,
	field string,
) *flam.Error {
	return flam.NewWrappedError(ErrInvalidField, message).
		With(ErrorFieldID, id).
		With(ErrorFieldField, field)
}

// newErrConnect returns the error wrapping ErrConnect, joined with the cause,
// with the message and the ErrorFieldID and ErrorFieldURL context fields,
// the credentials of the URL being redacted.
func newErrConnect(
	message string,
	id string,
	url string,
	cause error,
) *flam.Error {
	return flam.NewWrappedError(fmt.Errorf("%w: %w", ErrConnect, cause), message).
		With(ErrorFieldID, id).
		With(ErrorFieldURL, redactURL(url))
}

// newErrStream returns the error wrapping ErrStream, joined with the cause,
// with the message and the ErrorFieldID and ErrorFieldStream context fields.
func newErrStream(
	message string,
	id string,
	stream string,
	cause error,
) *flam.Error {
	return flam.NewWrappedError(fmt.Errorf("%w: %w", ErrStream, cause), message).
		With(ErrorFieldID, id).
		With(ErrorFieldStream, stream)
}

// redactURL returns the comma-separated server URLs with their
// credentials masked by redacted: the password of a user and password, as
// [neturl.URL.Redacted] does, and the whole user info when it holds no
// password, being a token, as is everything before the last "@" of a
// server that does not parse as a URL with a host.
func redactURL(
	url string,
) string {
	servers := strings.Split(url, ",")
	for i, server := range servers {
		servers[i] = redactServer(server)
	}
	return strings.Join(servers, ",")
}

// redacted is the mask of the credentials redacted by redactURL, the one
// of [neturl.URL.Redacted].
const redacted = "xxxxx"

// redactServer returns the URL of a server with its credentials masked.
func redactServer(
	server string,
) string {
	u, err := neturl.Parse(strings.TrimSpace(server))
	switch {
	case err == nil && u.User != nil:
		if _, ok := u.User.Password(); ok {
			return u.Redacted()
		}
		u.User = neturl.User(redacted)
		return u.String()
	case (err != nil || u.Host == "") && strings.Contains(server, "@"):
		return redacted + server[strings.LastIndex(server, "@"):]
	}
	return server
}
