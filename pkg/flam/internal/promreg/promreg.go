// Package promreg holds the helpers registering the Prometheus metrics of
// the flam drivers, shared by the drivers of the same namespace, and
// reading the buckets of their histograms from their configuration.
package promreg

import (
	"errors"
	"fmt"
	"math"
	"reflect"
	"runtime"
	"slices"
	"sync"
	"weak"

	"github.com/prometheus/client_golang/prometheus"
)

// ErrBuckets is the error kept by a registration when a histogram is
// registered already, under the same description, with other buckets,
// which would otherwise be dropped silently, as the description of a
// histogram does not hold its buckets.
var ErrBuckets = errors.New("histogram registered already with other buckets")

// Registration registers the metrics of a driver, keeping the first error,
// after which it registers nothing, and the metrics it registered, to
// unregister them on failure.
type Registration struct {
	registerer prometheus.Registerer
	registered []prometheus.Collector
	err        error
}

// NewRegistration returns a registration of metrics on the registerer.
func NewRegistration(
	registerer prometheus.Registerer,
) *Registration {
	return &Registration{registerer: registerer}
}

// Done returns the first error of the registration, after unregistering
// the metrics it registered, or nil when every metric was registered or
// taken.
func (r *Registration) Done() error {
	if r.err == nil {
		return nil
	}
	mu.Lock()
	defer mu.Unlock()

	for _, collector := range r.registered {
		r.registerer.Unregister(collector)
		if histogram, ok := collector.(*prometheus.HistogramVec); ok {
			delete(histogramBuckets, weak.Make(histogram))
		}
	}
	r.registered = nil
	return r.err
}

// Register registers the metric, returning it, or the metric of the same
// type registered already under the same description, or the zero value
// once the registration failed.
func Register[C prometheus.Collector](
	r *Registration,
	collector C,
) C {
	mu.Lock()
	defer mu.Unlock()

	existing, _ := register(r, collector)
	return existing
}

// RegisterHistogram registers the histogram of the options and the labels,
// returning it, or the histogram registered already under the same
// description, when registered with the same buckets, or nil once the
// registration failed. The registration fails with ErrBuckets when the
// histogram registered already, by this package, has other buckets; those
// of a histogram registered by other means are not known, so it is taken
// as is.
func RegisterHistogram(
	r *Registration,
	opts prometheus.HistogramOpts,
	labels []string,
) *prometheus.HistogramVec {
	buckets := opts.Buckets
	if len(buckets) == 0 {
		buckets = prometheus.DefBuckets
	}
	buckets = slices.Clone(buckets)
	opts.Buckets = buckets

	mu.Lock()
	defer mu.Unlock()

	histogram, created := register(r, prometheus.NewHistogramVec(opts, labels))
	switch {
	case histogram == nil:
		return nil
	case created:
		remember(histogram, buckets)
		return histogram
	}
	if known, ok := histogramBuckets[weak.Make(histogram)]; ok && !slices.Equal(known, buckets) {
		r.err = fmt.Errorf("%w: %v, not %v", ErrBuckets, known, buckets)
		return nil
	}
	return histogram
}

// Buckets returns the buckets of the value, a []float64 or a []any of
// whole or floating numbers, and whether the value is a non-empty list of
// increasing numbers, none of which is NaN.
func Buckets(
	value any,
) ([]float64, bool) {
	var buckets []float64
	switch list := value.(type) {
	case []float64:
		buckets = slices.Clone(list)
	case []any:
		buckets = make([]float64, len(list))
		for i, item := range list {
			bucket, ok := Number(item)
			if !ok {
				return nil, false
			}
			buckets[i] = bucket
		}
	}
	if len(buckets) == 0 {
		return nil, false
	}
	for i, bucket := range buckets {
		if math.IsNaN(bucket) || (i > 0 && bucket <= buckets[i-1]) {
			return nil, false
		}
	}
	return buckets, true
}

// Number returns the value of the number, of any integer or float kind, as
// a float64, and whether the value is one.
func Number(
	value any,
) (float64, bool) {
	v := reflect.ValueOf(value)
	switch v.Kind() {
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		return float64(v.Int()), true
	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64, reflect.Uintptr:
		return float64(v.Uint()), true
	case reflect.Float32, reflect.Float64:
		return v.Float(), true
	}
	return 0, false
}

var (
	// mu serializes the registrations, so that the buckets of a histogram
	// are known as soon as it is registered.
	mu sync.Mutex

	// histogramBuckets holds the buckets of the histograms registered by
	// RegisterHistogram, by weak pointer, until unregistered by a failed
	// registration, or reclaimed, along with their registry, so that the
	// histograms of the registries of the apps gone are not kept.
	histogramBuckets = map[weak.Pointer[prometheus.HistogramVec]][]float64{}
)

// remember keeps the buckets of the histogram, while mu is held, until the
// histogram is reclaimed, when they are forgotten.
func remember(
	histogram *prometheus.HistogramVec,
	buckets []float64,
) {
	key := weak.Make(histogram)
	histogramBuckets[key] = buckets
	runtime.AddCleanup(histogram, forget, key)
}

// forget forgets the buckets of the histogram of the key, reclaimed.
func forget(
	key weak.Pointer[prometheus.HistogramVec],
) {
	mu.Lock()
	defer mu.Unlock()
	delete(histogramBuckets, key)
}

// register registers the metric, while mu is held, returning it and true,
// or the metric of the same type registered already under the same
// description and false, or the zero value once the registration failed.
func register[C prometheus.Collector](
	r *Registration,
	collector C,
) (C, bool) {
	var zero C
	if r.err != nil {
		return zero, false
	}
	err := r.registerer.Register(collector)
	if err == nil {
		r.registered = append(r.registered, collector)
		return collector, true
	}
	var registered prometheus.AlreadyRegisteredError
	if errors.As(err, &registered) {
		if existing, ok := registered.ExistingCollector.(C); ok {
			return existing, false
		}
	}
	r.err = err
	return zero, false
}
