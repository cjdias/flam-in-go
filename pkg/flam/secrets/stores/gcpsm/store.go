package gcpsm

import (
	"context"
	"errors"
	"hash/crc32"
	"regexp"
	"strings"
	"time"

	secretmanager "cloud.google.com/go/secretmanager/apiv1"
	"cloud.google.com/go/secretmanager/apiv1/secretmanagerpb"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/cjdias/flam-in-go/pkg/flam"
	"github.com/cjdias/flam-in-go/pkg/flam/internal/jsonfields"
	"github.com/cjdias/flam-in-go/pkg/flam/internal/ttlcache"
)

// store is the gcpsm [flam.ISecretStore], reading the secrets of Google
// Cloud Secret Manager with its own client, and keeping the values read
// in its cache, for its ttl.
type store struct {
	id      string
	client  *secretmanager.Client
	prefix  string // projects/{project}/secrets/
	version string
	timeout time.Duration
	cache   *ttlcache.Cache[storeRead] // by secret id
}

// compile time check that *store implements ISecretStore
var _ flam.ISecretStore = (*store)(nil)

func (s *store) Id() string {
	return s.id
}

// Close drops the cache and closes the client. The store must not be used
// after.
func (s *store) Close() error {
	s.cache.Clear()
	return s.client.Close()
}

// Get returns the value of the secret of the key, a secret id, or the
// field of its JSON object for a key of the id#field form, failing with
// secrets.ErrInvalidKey for an invalid id or an empty field,
// secrets.ErrNotFound when the secret, its version or the field does not
// exist, ErrFormat when a field is asked for and the value is not a JSON
// object, or with the errors of the request.
func (s *store) Get(
	ctx context.Context,
	key string,
) (string, error) {
	name, field, hasField := strings.Cut(key, "#")
	if !storeValidID(name) || (hasField && field == "") {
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

// GetMap returns the fields of the JSON object of the secret of the id,
// failing with secrets.ErrInvalidKey for an invalid id,
// secrets.ErrNotFound when the secret or its version does not exist,
// ErrFormat when its value is not a JSON object, or with the errors of the
// request.
func (s *store) GetMap(
	ctx context.Context,
	name string,
) (map[string]string, error) {
	if !storeValidID(name) {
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
	storeGetMessage    = "unable to get gcpsm secret"
	storeGetMapMessage = "unable to get gcpsm secrets"
)

// read returns the value of the version of the store of the secret of the
// id, from the cache when kept and not expired, or else from the service,
// keeping it in the cache when the store has a ttl, the callers reading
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
	response, err := s.client.AccessSecretVersion(ctx, &secretmanagerpb.AccessSecretVersionRequest{
		Name: s.prefix + name + "/versions/" + s.version,
	})
	if err != nil {
		if status.Code(err) == codes.NotFound {
			return storeFailed(func(message, key string) *flam.Error {
				return newErrNotFound(message, s.id, key)
			})
		}
		return storeFailed(func(message, key string) *flam.Error {
			return newErrRequest(message, s.id, key, err)
		})
	}

	payload := response.GetPayload()
	data := payload.GetData()
	if payload.DataCrc32C != nil && int64(crc32.Checksum(data, storeCastagnoli)) != *payload.DataCrc32C {
		return storeFailed(func(message, key string) *flam.Error {
			return newErrResponse(message, s.id, key)
		})
	}
	return storeRead{value: string(data)}, nil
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

// storeCastagnoli is the CRC32C table of the checksums of the payloads.
var storeCastagnoli = crc32.MakeTable(crc32.Castagnoli)

// storeIDPattern matches the valid secret ids: 1 to 255 letters, digits,
// hyphens and underscores.
var storeIDPattern = regexp.MustCompile(`^[A-Za-z0-9_-]{1,255}$`)

// storeValidID reports whether the secret id is valid.
func storeValidID(
	name string,
) bool {
	return storeIDPattern.MatchString(name)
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
var errFetch = errors.New("unable to fetch gcpsm secret")
