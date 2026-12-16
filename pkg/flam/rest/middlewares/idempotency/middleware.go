package idempotency

import (
	"bytes"
	"compress/flate"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"io"
	"maps"
	"math"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/cjdias/flam-in-go/pkg/flam"
	"github.com/cjdias/flam-in-go/pkg/flam/envelope"
	"github.com/cjdias/flam-in-go/pkg/flam/rest"
)

// middleware is the idempotency [flam.IRestMiddleware], storing the
// responses to the requests of its methods holding an idempotency key in
// its cache adaptor, to replay them, along with the keys of the requests
// in flight in the process.
type middleware struct {
	id          string
	cache       flam.ICacheAdaptor
	header      string
	methods     map[string]struct{}
	required    bool
	ttl         time.Duration
	lockTTL     time.Duration
	maxBodySize int
	headers     []string

	mu       sync.Mutex
	inFlight map[string]struct{} // of the record ids in flight
}

// record is the response stored under the id of an idempotency key, or
// the marker of the request in flight under it, along with the hash of the
// body of its request. Its fields are exported for the serializer of the
// cache adaptor, its Id keying it for the default key generator.
type record struct {
	Id      string
	Hash    string
	Pending bool
	Status  int
	Header  http.Header
	Body    []byte
}

// compile time check that *middleware implements IRestMiddleware
var _ flam.IRestMiddleware = (*middleware)(nil)

func (m *middleware) Id() string {
	return m.id
}

// Wrap returns the handler serving the requests of the methods holding an
// idempotency key once only, replaying the response stored to the
// repeated ones, answering with an envelope the ones whose key is missing,
// when required, invalid, in flight, or reused for another body, and
// serving the other requests through next as they are. It returns next
// itself for a streaming endpoint, whose response cannot be stored.
func (m *middleware) Wrap(
	endpoint flam.RestEndpoint,
	next http.Handler,
) http.Handler {
	if endpoint.Streaming {
		return next
	}
	return http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		if _, ok := m.methods[req.Method]; !ok {
			next.ServeHTTP(w, req)
			return
		}
		key := req.Header.Get(m.header)
		switch {
		case key == "" && !m.required:
			next.ServeHTTP(w, req)
			return
		case key == "":
			middlewareFail(w, req, http.StatusBadRequest, ErrMissingKey)
			return
		case len(key) > MaxKeyLength:
			middlewareFail(w, req, http.StatusBadRequest, ErrInvalidKey)
			return
		}

		hash, ok := middlewareHash(w, req)
		if !ok {
			return
		}
		id := m.recordId(req, key)
		if !m.acquire(id) {
			middlewareFail(w, req, http.StatusConflict, ErrInFlight)
			return
		}
		m.serve(w, req, next, id, hash)
	})
}

// serve replays the response stored under the id, or answers with an
// envelope when the request stored is still in flight, or of another
// body, or else serves the request through next, under the marker of the
// requests in flight, storing its response unless of a 5xx status, longer
// than the maximum body size, or answered while its handler runs on, the
// marker being removed then, as when next panics, so that the request can
// be made again. The id, acquired by the caller, is released once the
// request is served, or, when a middleware listed after this one, such as
// the timeout middleware, reports by
// [github.com/cjdias/flam-in-go/pkg/flam/rest.Detach] that the handler
// runs on once the request is answered, only once the handler ends, the
// marker being removed then too, so that a retry never runs the handler
// alongside it.
func (m *middleware) serve(
	w http.ResponseWriter,
	req *http.Request,
	next http.Handler,
	id string,
	hash string,
) {
	ctx := req.Context()
	marked, kept := false, false
	var running <-chan struct{}
	defer func() {
		end := func() {
			if marked && !kept {
				// the cache is updated even once the client went away
				_ = m.cache.Del(context.WithoutCancel(ctx), &record{Id: id})
			}
			m.release(id)
		}
		if running == nil {
			end()
			return
		}
		go func() {
			<-running
			end()
		}()
	}()

	stored := &record{Id: id}
	found, err := m.cache.Get(ctx, stored)
	if err != nil {
		middlewareFail(w, req, http.StatusServiceUnavailable, ErrCache)
		return
	}
	if found[0] != nil {
		switch {
		case stored.Hash != hash:
			middlewareFail(w, req, http.StatusUnprocessableEntity, ErrKeyReused)
		case stored.Pending:
			middlewareFail(w, req, http.StatusConflict, ErrInFlight)
		default:
			middlewareReplay(w, req, stored)
		}
		return
	}
	if err := m.cache.SetEphemeral(ctx, m.lockTTL, &record{Id: id, Hash: hash, Pending: true}); err != nil {
		middlewareFail(w, req, http.StatusServiceUnavailable, ErrCache)
		return
	}
	marked = true

	tracked, detached := rest.TrackDetached(ctx)
	rw := &writer{IRestResponseWriter: rest.NewResponseWriter(w), max: m.maxBodySize}
	next.ServeHTTP(rw, req.WithContext(tracked))
	if running = detached(); running != nil {
		// answered while the handler runs on, by a timeout: its outcome
		// is unknown, the marker locking the key until the handler ends
		return
	}
	ctx = context.WithoutCancel(ctx)
	if status := rw.Status(); status < 500 && !rw.truncated {
		kept = m.cache.SetEphemeral(ctx, m.ttl, &record{
			Id:     id,
			Hash:   hash,
			Status: status,
			Header: m.selected(rw.Header()),
			Body:   rw.body.Bytes(),
		}) == nil
	}
}

// recordId returns the id of the record of the idempotency key of the
// request, scoped by the middleware, the principal of the request, its
// method and its path, hashed so that it is of a fixed length whatever
// they hold.
func (m *middleware) recordId(
	req *http.Request,
	key string,
) string {
	principal, _ := rest.PrincipalOf(req.Context())
	h := sha256.New()
	for _, part := range []string{principal, req.Method, req.URL.Path, key} {
		// each part prefixed by its length, so that no two lists of parts
		// hash alike
		_, _ = io.WriteString(h, strconv.Itoa(len(part))+":"+part)
	}
	return m.id + ":" + hex.EncodeToString(h.Sum(nil))
}

// acquire marks the record id as in flight in the process, reporting
// whether it was not already.
func (m *middleware) acquire(
	id string,
) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, ok := m.inFlight[id]; ok {
		return false
	}
	m.inFlight[id] = struct{}{}
	return true
}

// release unmarks the record id as in flight in the process.
func (m *middleware) release(
	id string,
) {
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.inFlight, id)
}

// selected returns a copy of the headers of the middleware, and of the
// headers describing the representation of the body, held by the header
// of a response.
func (m *middleware) selected(
	header http.Header,
) http.Header {
	selected := http.Header{}
	for _, name := range slices.Concat(m.headers, middlewareRepresentationHeaders) {
		if values := header.Values(name); len(values) > 0 {
			selected[name] = slices.Clone(values)
		}
	}
	return selected
}

// middlewareHash returns the hexadecimal SHA-256 hash of the body of the
// request, read whole, then given back to the request, or answers the
// request with an envelope of ErrReadBody when it cannot be read,
// reporting whether it could.
func middlewareHash(
	w http.ResponseWriter,
	req *http.Request,
) (string, bool) {
	var body []byte
	if req.Body != nil {
		var err error
		if body, err = io.ReadAll(req.Body); err != nil {
			middlewareFail(w, req, rest.RequestBodyStatus(err), ErrReadBody)
			return "", false
		}
		req.Body = io.NopCloser(bytes.NewReader(body))
	}
	sum := sha256.Sum256(body)
	return hex.EncodeToString(sum[:]), true
}

// middlewareReplay writes the response stored, along with the
// ReplayedHeader header, its body decoded, without its Content-Encoding
// header, when compressed by gzip or deflate, as the compress middleware
// listed after this one does, in an encoding the request does not accept,
// so that a retry never gets a body it cannot read.
func middlewareReplay(
	w http.ResponseWriter,
	req *http.Request,
	stored *record,
) {
	header := w.Header()
	maps.Copy(header, stored.Header)
	body := stored.Body
	if encoding := strings.ToLower(strings.TrimSpace(header.Get("Content-Encoding"))); encoding != "" &&
		len(header.Values("Content-Encoding")) == 1 &&
		!middlewareAccepts(req.Header.Values("Accept-Encoding"), encoding) {
		if decoded, ok := middlewareDecode(encoding, body); ok {
			header.Del("Content-Encoding")
			header.Del("Content-Length")
			body = decoded
		}
	}
	header.Set(ReplayedHeader, "true")
	w.WriteHeader(stored.Status)
	if len(body) > 0 {
		_, _ = w.Write(body)
	}
}

// middlewareFail answers the request with an envelope of the status and
// the error.
func middlewareFail(
	w http.ResponseWriter,
	req *http.Request,
	status int,
	err error,
) {
	_ = rest.WriteEnvelope(w, req, envelope.NewEnvelope().WithNewError(status, err))
}

// middlewareRepresentationHeaders are the headers stored with every
// response, whatever the headers of the middleware, as they describe the
// body stored, such as one compressed by a middleware listed after this
// one, which would not be read back without them.
var middlewareRepresentationHeaders = []string{"Content-Encoding", "Vary"}

// middlewareAccepts reports whether the values of the Accept-Encoding
// header of a request accept the encoding, by its own entry, or else by
// the one of "*", of a quality above 0, "x-gzip" standing for "gzip". A
// request without the header accepts none, as the compress middleware
// then compresses nothing.
func middlewareAccepts(
	values []string,
	encoding string,
) bool {
	if encoding == "x-gzip" {
		encoding = "gzip"
	}
	quality, anyQuality, found, anyFound := 0.0, 0.0, false, false
	for _, value := range values {
		for part := range strings.SplitSeq(value, ",") {
			name, params, _ := strings.Cut(part, ";")
			name = strings.ToLower(strings.TrimSpace(name))
			if name == "x-gzip" {
				name = "gzip"
			}
			switch name {
			case encoding:
				quality, found = middlewareQuality(params), true
			case "*":
				anyQuality, anyFound = middlewareQuality(params), true
			}
		}
	}
	switch {
	case found:
		return quality > 0
	case anyFound:
		return anyQuality > 0
	default:
		return false
	}
}

// middlewareQuality returns the quality of the parameters of an
// Accept-Encoding entry, 1 without q parameter, and 0 for an invalid one,
// out of the 0 to 1 range.
func middlewareQuality(
	params string,
) float64 {
	for param := range strings.SplitSeq(params, ";") {
		key, value, _ := strings.Cut(param, "=")
		if !strings.EqualFold(strings.TrimSpace(key), "q") {
			continue
		}
		quality, err := strconv.ParseFloat(strings.TrimSpace(value), 64)
		if err != nil || math.IsNaN(quality) || quality < 0 || quality > 1 {
			return 0
		}
		return quality
	}
	return 1
}

// middlewareDecode returns the body decoded from the encoding, gzip,
// x-gzip or deflate, as the compress middleware writes them, and whether
// it could be, failing for any other encoding.
func middlewareDecode(
	encoding string,
	body []byte,
) ([]byte, bool) {
	var r io.Reader
	switch encoding {
	case "gzip", "x-gzip":
		zr, err := gzip.NewReader(bytes.NewReader(body))
		if err != nil {
			return nil, false
		}
		r = zr
	case "deflate":
		r = flate.NewReader(bytes.NewReader(body))
	default:
		return nil, false
	}
	decoded, err := io.ReadAll(r)
	if err != nil {
		return nil, false
	}
	return decoded, true
}
