package standard

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/prometheus/client_golang/prometheus"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	semconv "go.opentelemetry.io/otel/semconv/v1.43.0"
	"go.opentelemetry.io/otel/trace"

	"github.com/cjdias/flam-in-go/pkg/flam/internal/promreg"
)

// clientMetrics are the Prometheus metrics of the clients, shared by the
// clients of the same namespace.
type clientMetrics struct {
	requests *prometheus.CounterVec
	duration *prometheus.HistogramVec
}

// newClientMetrics registers the metrics of the namespace, its histogram
// of the buckets, on the registerer, or takes those registered already by
// a client of the same namespace, when of the same buckets, unregistering
// those it registered when one of them cannot be registered.
func newClientMetrics(
	registerer prometheus.Registerer,
	namespace string,
	buckets []float64,
) (*clientMetrics, error) {
	labels := []string{LabelClient, LabelMethod, LabelCode}
	r := promreg.NewRegistration(registerer)
	m := &clientMetrics{
		requests: promreg.Register(r, prometheus.NewCounterVec(prometheus.CounterOpts{
			Namespace: namespace,
			Subsystem: Subsystem,
			Name:      MetricRequests,
			Help:      metricRequestsHelp,
		}, labels)),
		duration: promreg.RegisterHistogram(r, prometheus.HistogramOpts{
			Namespace: namespace,
			Subsystem: Subsystem,
			Name:      MetricDuration,
			Help:      metricDurationHelp,
			Buckets:   buckets,
		}, labels),
	}
	if err := r.Done(); err != nil {
		return nil, err
	}
	return m, nil
}

// Help texts of the metrics.
const (
	metricRequestsHelp = "Number of attempts of the requests sent by the HTTP clients, by client, method and status or error."
	metricDurationHelp = "Time taken by the attempts of the requests sent by the HTTP clients to get their response headers, in seconds, by client, method and status or error."
)

// startSpan returns the context of the attempt of the request to the
// target URL, holding its client span, and the span, which is a no-op
// one, leaving the context of the request as is, without tracer.
func (c *httpClient) startSpan(
	req *http.Request,
	target *url.URL,
	attempt int,
) (context.Context, trace.Span) {
	ctx := req.Context()
	if c.tracer == nil {
		return ctx, trace.SpanFromContext(context.Background())
	}
	method, known := spanMethod(req.Method)
	name := spanNamePrefix + method
	attributes := []attribute.KeyValue{
		semconv.HTTPRequestMethodKey.String(method),
		semconv.URLFull(redact(target)),
		semconv.ServerAddress(target.Hostname()),
	}
	if !known {
		name = spanNameOther
		attributes = append(attributes, semconv.HTTPRequestMethodOriginal(req.Method))
	}
	if port, err := strconv.Atoi(target.Port()); err == nil {
		attributes = append(attributes, semconv.ServerPort(port))
	}
	if attempt > 0 {
		attributes = append(attributes, semconv.HTTPRequestResendCount(attempt))
	}
	return c.tracer.Start(ctx, name,
		trace.WithSpanKind(trace.SpanKindClient),
		trace.WithAttributes(attributes...),
	)
}

// observe records the outcome of the attempt of the request, its response
// or its error, on its span, then ends it, and on the metrics of the
// client, when it has some, the attempt having started at start.
func (c *httpClient) observe(
	span trace.Span,
	method string,
	start time.Time,
	resp *http.Response,
	err error,
) {
	defer span.End()
	var code string
	switch {
	case err != nil:
		code = errorType(err)
		span.RecordError(err)
		span.SetAttributes(semconv.ErrorTypeKey.String(code))
		span.SetStatus(codes.Error, err.Error())
	default:
		code = strconv.Itoa(resp.StatusCode)
		span.SetAttributes(semconv.HTTPResponseStatusCode(resp.StatusCode))
		if resp.StatusCode >= http.StatusBadRequest {
			span.SetAttributes(semconv.ErrorTypeKey.String(code))
			span.SetStatus(codes.Error, http.StatusText(resp.StatusCode))
		}
	}
	if c.metrics != nil {
		label, known := spanMethod(method)
		if !known {
			label = MethodOther
		}
		c.metrics.requests.WithLabelValues(c.id, label, code).Inc()
		c.metrics.duration.WithLabelValues(c.id, label, code).Observe(c.clock.Since(start).Seconds())
	}
}

// spanMethod returns the method of the request, GET when empty, as the
// semantic conventions name it, "_OTHER" for a method other than the
// standard ones, and whether it is a standard one.
func spanMethod(
	method string,
) (string, bool) {
	switch method {
	case "":
		return http.MethodGet, true
	case http.MethodGet, http.MethodHead, http.MethodPost, http.MethodPut, http.MethodPatch,
		http.MethodDelete, http.MethodConnect, http.MethodOptions, http.MethodTrace:
		return method, true
	}
	return semconv.HTTPRequestMethodOther.Value.AsString(), false
}

// errorType returns the type of the error of an attempt, as held by the
// "error.type" attribute of its span and by the LabelCode label of its
// metrics: ErrorTypeOpen when the circuit breaker refused it,
// ErrorTypeTimeout when it timed out, ErrorTypeCanceled when its context
// was cancelled, or else "_OTHER".
func errorType(
	err error,
) string {
	var timeout interface{ Timeout() bool }
	switch {
	case errors.Is(err, ErrOpen):
		return ErrorTypeOpen
	case errors.Is(err, context.DeadlineExceeded), errors.As(err, &timeout) && timeout.Timeout():
		return ErrorTypeTimeout
	case errors.Is(err, context.Canceled):
		return ErrorTypeCanceled
	}
	return semconv.ErrorTypeOther.Value.AsString()
}

// redact returns the URL, its user and password, if any, and the values
// of its sensitive query parameters replaced by "REDACTED", as the
// semantic conventions require.
func redact(
	target *url.URL,
) string {
	u := redactQuery(target)
	if u.User != nil {
		u.User = url.UserPassword(redacted, redacted)
	}
	return u.String()
}

// redactURL returns the URL, as held by the ErrorFieldURL context field of
// the errors, its password replaced by "xxxxx" and the values of its
// sensitive query parameters by "REDACTED".
func redactURL(
	target *url.URL,
) string {
	return redactQuery(target).Redacted()
}

// redactQuery returns a copy of the URL, the values of its sensitive query
// parameters, those named in redactedQueryParams, whatever their case,
// replaced by "REDACTED", the rest of its query left as is.
func redactQuery(
	target *url.URL,
) *url.URL {
	u := *target
	if u.RawQuery == "" {
		return &u
	}
	params := strings.Split(u.RawQuery, "&")
	for i, param := range params {
		raw, _, _ := strings.Cut(param, "=")
		name, err := url.QueryUnescape(raw)
		if err != nil {
			name = raw
		}
		if _, ok := redactedQueryParams[strings.ToLower(name)]; ok {
			params[i] = raw + "=" + redacted
		}
	}
	u.RawQuery = strings.Join(params, "&")
	return &u
}

// redactedQueryParams are the lowercase names of the query parameters
// whose values are redacted from the URLs of the spans and of the errors:
// the signatures and credentials of the presigned URLs of AWS S3 and
// Google Cloud Storage, and the API keys and tokens of the common APIs.
var redactedQueryParams = map[string]struct{}{
	"awsaccesskeyid":       {},
	"signature":            {},
	"sig":                  {},
	"x-goog-signature":     {},
	"x-goog-credential":    {},
	"x-amz-signature":      {},
	"x-amz-credential":     {},
	"x-amz-security-token": {},
	"api_key":              {},
	"apikey":               {},
	"access_token":         {},
	"token":                {},
}

// Names of the spans and replacement of the credentials of their URL.
const (
	spanNamePrefix = "HTTP "
	spanNameOther  = "HTTP"
	redacted       = "REDACTED"
)
