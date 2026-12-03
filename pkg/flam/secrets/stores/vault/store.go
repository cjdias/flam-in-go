package vault

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"maps"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"

	"github.com/cjdias/flam-in-go/pkg/flam"
	"github.com/cjdias/flam-in-go/pkg/flam/internal/jsonfields"
	"github.com/cjdias/flam-in-go/pkg/flam/internal/ttlcache"
)

// store is the vault [flam.ISecretStore], reading the secrets of a KV
// version 2 secrets engine with its own HTTP client, and keeping the
// fields of the secrets read in its cache, for its ttl.
type store struct {
	id        string
	base      string // the URL of the secrets, ending with /data/
	namespace string
	token     string // the token, unless read from tokenFile
	tokenFile string
	timeout   time.Duration
	transport *http.Transport
	client    *http.Client
	cache     *ttlcache.Cache[storeRead] // by secret path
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

// Get returns the field of the secret of the key, of the path#field form,
// failing with secrets.ErrInvalidKey for a key of another form,
// secrets.ErrNotFound when the secret or the field does not exist, or with
// the errors of the request.
func (s *store) Get(
	ctx context.Context,
	key string,
) (string, error) {
	path, field, ok := strings.Cut(key, "#")
	if !ok || field == "" || !storeValidPath(path) {
		return "", newErrInvalidKey(storeGetMessage, s.id, key)
	}
	values, err := s.read(ctx, storeGetMessage, key, path)
	if err != nil {
		return "", err
	}
	value, ok := values[field]
	if !ok {
		return "", newErrNotFound(storeGetMessage, s.id, key)
	}
	return value, nil
}

// GetMap returns the fields of the secret of the path, failing with
// secrets.ErrInvalidKey for an invalid path, secrets.ErrNotFound when the
// secret does not exist, or with the errors of the request.
func (s *store) GetMap(
	ctx context.Context,
	path string,
) (map[string]string, error) {
	if !storeValidPath(path) {
		return nil, newErrInvalidKey(storeGetMapMessage, s.id, path)
	}
	values, err := s.read(ctx, storeGetMapMessage, path, path)
	if err != nil {
		return nil, err
	}
	return maps.Clone(values), nil
}

// Messages of the errors returned by the store.
const (
	storeGetMessage    = "unable to get vault secret"
	storeGetMapMessage = "unable to get vault secrets"
)

// read returns the fields of the secret of the path, from the cache when
// kept and not expired, or else from the server, keeping them in the cache
// when the store has a ttl, the callers reading the path together sharing
// a single request. The returned map must not be changed.
func (s *store) read(
	ctx context.Context,
	message string,
	key string,
	path string,
) (map[string]string, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	read, err := s.cache.Get(ctx, path, func(ctx context.Context) (storeRead, error) {
		return s.fetch(ctx, path)
	})
	switch {
	case err == nil:
		return read.values, nil
	case read.fail != nil:
		return nil, read.fail(message, key)
	}
	// the context of the caller was done while waiting for another one
	return nil, newErrRequest(message, s.id, key, err)
}

// fetch returns the read of the fields of the secret of the path from the
// server, within the timeout of the store, failing with errFetch.
func (s *store) fetch(
	ctx context.Context,
	path string,
) (storeRead, error) {
	token, err := s.readToken()
	if err != nil {
		return storeFailed(func(message, key string) *flam.Error {
			return newErrToken(message, s.id, key, err)
		})
	}

	ctx, cancel := context.WithTimeout(ctx, s.timeout)
	defer cancel()
	// the method is valid and the URL made of a valid address and escaped
	// elements: the request is always built
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, s.base+storeEscape(path), nil)
	req.Header.Set(HeaderToken, token)
	if s.namespace != "" {
		req.Header.Set(HeaderNamespace, s.namespace)
	}

	resp, err := s.client.Do(req)
	if err != nil {
		return storeFailed(func(message, key string) *flam.Error {
			return newErrRequest(message, s.id, key, err)
		})
	}
	defer func() { _ = resp.Body.Close() }()

	switch resp.StatusCode {
	case http.StatusOK:
	case http.StatusNotFound:
		return storeFailed(func(message, key string) *flam.Error {
			return newErrNotFound(message, s.id, key)
		})
	default:
		return storeFailed(func(message, key string) *flam.Error {
			return newErrStatus(message, s.id, key, resp.StatusCode)
		})
	}

	var body struct {
		Data struct {
			Data map[string]any `json:"data"`
		} `json:"data"`
	}
	decoder := json.NewDecoder(io.LimitReader(resp.Body, maxResponseSize))
	decoder.UseNumber()
	if err := decoder.Decode(&body); err != nil {
		return storeFailed(func(message, key string) *flam.Error {
			return newErrResponse(message, s.id, key, err)
		})
	}
	if body.Data.Data == nil {
		return storeFailed(func(message, key string) *flam.Error {
			return newErrNotFound(message, s.id, key)
		})
	}
	return storeRead{values: jsonfields.Strings(body.Data.Data)}, nil
}

// storeRead is the read of the fields of a secret, shared by the callers
// reading it together, or the failure of the read, returning the error of
// each caller, of its message and its key.
type storeRead struct {
	values map[string]string
	fail   func(message string, key string) *flam.Error
}

// storeFailed returns the failed read of the failure, and errFetch.
func storeFailed(
	fail func(message string, key string) *flam.Error,
) (storeRead, error) {
	return storeRead{fail: fail}, errFetch
}

// errFetch is the error of a failed read, whose failure builds the error
// returned to its callers.
var errFetch = errors.New("unable to fetch vault secret")

// readToken returns the token of the store, or the content of its token
// file without its surrounding spaces, failing with the error of the
// reading, or with no error for an empty file.
func (s *store) readToken() (string, error) {
	if s.tokenFile == "" {
		return s.token, nil
	}
	data, err := os.ReadFile(s.tokenFile)
	if err != nil {
		return "", err
	}
	token := strings.TrimSpace(string(data))
	if token == "" {
		return "", errEmptyToken
	}
	return token, nil
}

// errEmptyToken is the cause of the ErrToken error of an empty token file.
var errEmptyToken = errors.New("empty token file")

// storeValidPath reports whether the slash separated path is not empty,
// and holds no empty, "." or ".." element.
func storeValidPath(
	path string,
) bool {
	if path == "" {
		return false
	}
	for element := range strings.SplitSeq(path, "/") {
		if element == "" || element == "." || element == ".." {
			return false
		}
	}
	return true
}

// storeEscape returns the slash separated path with each of its elements
// escaped for a URL path.
func storeEscape(
	path string,
) string {
	elements := strings.Split(path, "/")
	for i, element := range elements {
		elements[i] = url.PathEscape(element)
	}
	return strings.Join(elements, "/")
}
