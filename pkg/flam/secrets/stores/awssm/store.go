package awssm

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/aws/aws-sdk-go-v2/service/secretsmanager"
	"github.com/aws/aws-sdk-go-v2/service/secretsmanager/types"

	"github.com/cjdias/flam-in-go/pkg/flam"
	"github.com/cjdias/flam-in-go/pkg/flam/internal/jsonfields"
	"github.com/cjdias/flam-in-go/pkg/flam/internal/ttlcache"
)

// store is the awssm [flam.ISecretStore], reading the secrets of AWS
// Secrets Manager with its own client, and keeping the values read for its
// in its cache, for its ttl.
type store struct {
	id        string
	client    *secretsmanager.Client
	transport *http.Transport
	stage     string
	timeout   time.Duration
	cache     *ttlcache.Cache[storeRead] // by secret name
}

// compile time check that *store implements ISecretStore
var _ flam.ISecretStore = (*store)(nil)

func (s *store) Id() string {
	return s.id
}

// Close drops the cache and closes the idle connections of the client.
// The store remains usable.
func (s *store) Close() error {
	s.cache.Clear()
	s.transport.CloseIdleConnections()
	return nil
}

// Get returns the value of the secret of the key, a name, or the field of
// its JSON object for a key of the name#field form, failing with
// secrets.ErrInvalidKey for an empty name or field, secrets.ErrNotFound
// when the secret or the field does not exist, ErrFormat when a field is
// asked for and the value is not a JSON object, or with the errors of the
// request.
func (s *store) Get(
	ctx context.Context,
	key string,
) (string, error) {
	name, field, hasField := strings.Cut(key, "#")
	if name == "" || (hasField && field == "") {
		return "", newErrInvalidKey(storeGetMessage, s.id, key)
	}
	value, err := s.read(ctx, storeGetMessage, key, name)
	if err != nil || !hasField {
		return value, err
	}
	fields, err := s.fields(storeGetMessage, key, value)
	if err != nil {
		return "", err
	}
	text, ok := fields[field]
	if !ok {
		return "", newErrNotFound(storeGetMessage, s.id, key)
	}
	return text, nil
}

// GetMap returns the fields of the JSON object of the secret of the name,
// failing with secrets.ErrInvalidKey for an empty name or one holding a
// #, secrets.ErrNotFound when the secret does not exist, ErrFormat when
// its value is not a JSON object, or with the errors of the request.
func (s *store) GetMap(
	ctx context.Context,
	name string,
) (map[string]string, error) {
	if name == "" || strings.Contains(name, "#") {
		return nil, newErrInvalidKey(storeGetMapMessage, s.id, name)
	}
	value, err := s.read(ctx, storeGetMapMessage, name, name)
	if err != nil {
		return nil, err
	}
	return s.fields(storeGetMapMessage, name, value)
}

// Messages of the errors returned by the store.
const (
	storeGetMessage    = "unable to get awssm secret"
	storeGetMapMessage = "unable to get awssm secrets"
)

// read returns the value of the secret of the name, at the version stage
// of the store, from the cache when kept and not expired, or else from the
// service, keeping it in the cache when the store has a ttl, the callers reading
// the secret together sharing a single request.
func (s *store) read(
	ctx context.Context,
	message string,
	key string,
	name string,
) (string, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	read, err := s.cache.Get(ctx, name, func(ctx context.Context) (storeRead, error) {
		return s.fetch(ctx, name)
	})
	switch {
	case err == nil:
		return read.value, nil
	case read.fail != nil:
		return "", read.fail(message, key)
	}
	// the context of the caller was done while waiting for another one
	return "", newErrRequest(message, s.id, key, err)
}

// fetch returns the read of the value of the secret of the name from the
// service, within the timeout of the store, failing with errFetch.
func (s *store) fetch(
	ctx context.Context,
	name string,
) (storeRead, error) {
	ctx, cancel := context.WithTimeout(ctx, s.timeout)
	defer cancel()
	output, err := s.client.GetSecretValue(ctx, &secretsmanager.GetSecretValueInput{
		SecretId:     &name,
		VersionStage: &s.stage,
	})
	if err != nil {
		var notFound *types.ResourceNotFoundException
		if errors.As(err, &notFound) {
			return storeFailed(func(message, key string) *flam.Error {
				return newErrNotFound(message, s.id, key)
			})
		}
		return storeFailed(func(message, key string) *flam.Error {
			return newErrRequest(message, s.id, key, err)
		})
	}

	var value string
	switch {
	case output.SecretString != nil:
		value = *output.SecretString
	case output.SecretBinary != nil:
		value = string(output.SecretBinary)
	default:
		return storeFailed(func(message, key string) *flam.Error {
			return newErrResponse(message, s.id, key)
		})
	}
	return storeRead{value: value}, nil
}

// fields returns the fields of the JSON object of the value, a string field
// as is and any other JSON value as its JSON text, failing with ErrFormat
// when the value is not a JSON object.
func (s *store) fields(
	message string,
	key string,
	value string,
) (map[string]string, error) {
	fields, ok := jsonfields.Parse(value)
	if !ok {
		return nil, newErrFormat(message, s.id, key)
	}
	return fields, nil
}

// storeRead is the read of the value of a secret, shared by the callers
// reading it together, or the failure of the read, returning the error of
// each caller, of its message and its key.
type storeRead struct {
	value string
	fail  func(message string, key string) *flam.Error
}

// storeFailed returns the failed read of the failure, and errFetch.
func storeFailed(
	fail func(message string, key string) *flam.Error,
) (storeRead, error) {
	return storeRead{fail: fail}, errFetch
}

// errFetch is the error of a failed read, whose failure builds the error
// returned to its callers.
var errFetch = errors.New("unable to fetch awssm secret")
