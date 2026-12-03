package promreg

import (
	"errors"
	"math"
	"reflect"
	"testing"

	"github.com/prometheus/client_golang/prometheus"
)

// The test lives next to the package, unlike the other tests of flam,
// since an internal package cannot be imported from the tests directory.

// equal fails the test when got is not deeply equal to want.
func equal(t *testing.T, name string, got, want any) {
	t.Helper()
	if !reflect.DeepEqual(got, want) {
		t.Errorf("%s = %v, want %v", name, got, want)
	}
}

// histogramOpts returns the options of the histogram "h" of the buckets.
func histogramOpts(buckets []float64) prometheus.HistogramOpts {
	return prometheus.HistogramOpts{Name: "h", Help: "h", Buckets: buckets}
}

func Test_Register(t *testing.T) {
	t.Run("should register a metric, or take the one of the same description", func(t *testing.T) {
		registry := prometheus.NewRegistry()
		first := Register(NewRegistration(registry), prometheus.NewCounterVec(prometheus.CounterOpts{Name: "c", Help: "c"}, nil))
		r := NewRegistration(registry)
		second := Register(r, prometheus.NewCounterVec(prometheus.CounterOpts{Name: "c", Help: "c"}, nil))
		equal(t, "same", first == second, true)
		equal(t, "Done()", r.Done(), nil)
	})

	t.Run("should fail on a metric of another type, then register nothing", func(t *testing.T) {
		registry := prometheus.NewRegistry()
		if err := registry.Register(prometheus.NewGauge(prometheus.GaugeOpts{Name: "c", Help: "c"})); err != nil {
			t.Fatal(err)
		}
		r := NewRegistration(registry)
		counter := Register(r, prometheus.NewCounterVec(prometheus.CounterOpts{Name: "c", Help: "c"}, nil))
		equal(t, "counter", counter, (*prometheus.CounterVec)(nil))
		other := Register(r, prometheus.NewCounterVec(prometheus.CounterOpts{Name: "d", Help: "d"}, nil))
		equal(t, "other", other, (*prometheus.CounterVec)(nil))
		var already prometheus.AlreadyRegisteredError
		equal(t, "already registered", errors.As(r.Done(), &already), true)
		equal(t, "d registered", registry.Unregister(prometheus.NewCounterVec(prometheus.CounterOpts{Name: "d", Help: "d"}, nil)), false)
	})

	t.Run("should fail on an invalid metric", func(t *testing.T) {
		r := NewRegistration(prometheus.NewRegistry())
		Register(r, prometheus.NewCounterVec(prometheus.CounterOpts{Name: "\xff", Help: "c"}, nil))
		if r.Done() == nil {
			t.Fatal("Done() = nil, want an error")
		}
	})
}

func Test_RegisterHistogram(t *testing.T) {
	t.Run("should share a histogram of the same buckets", func(t *testing.T) {
		registry := prometheus.NewRegistry()
		first := RegisterHistogram(NewRegistration(registry), histogramOpts([]float64{1, 2}), nil)
		r := NewRegistration(registry)
		second := RegisterHistogram(r, histogramOpts([]float64{1, 2}), nil)
		equal(t, "same", first == second, true)
		equal(t, "Done()", r.Done(), nil)
	})

	t.Run("should take no buckets as the default ones", func(t *testing.T) {
		registry := prometheus.NewRegistry()
		first := RegisterHistogram(NewRegistration(registry), histogramOpts(nil), nil)
		r := NewRegistration(registry)
		second := RegisterHistogram(r, histogramOpts(prometheus.DefBuckets), nil)
		equal(t, "same", first == second, true)
		equal(t, "Done()", r.Done(), nil)
	})

	t.Run("should fail on a histogram of other buckets", func(t *testing.T) {
		registry := prometheus.NewRegistry()
		RegisterHistogram(NewRegistration(registry), histogramOpts([]float64{1, 2}), nil)
		r := NewRegistration(registry)
		histogram := RegisterHistogram(r, histogramOpts([]float64{1, 3}), nil)
		equal(t, "histogram", histogram, (*prometheus.HistogramVec)(nil))
		err := r.Done()
		equal(t, "ErrBuckets", errors.Is(err, ErrBuckets), true)
		equal(t, "Error()", err.Error(), "histogram registered already with other buckets: [1 2], not [1 3]")
	})

	t.Run("should take a histogram registered by other means as is", func(t *testing.T) {
		registry := prometheus.NewRegistry()
		existing := prometheus.NewHistogramVec(histogramOpts([]float64{1, 2}), nil)
		if err := registry.Register(existing); err != nil {
			t.Fatal(err)
		}
		r := NewRegistration(registry)
		equal(t, "same", RegisterHistogram(r, histogramOpts([]float64{1, 3}), nil) == existing, true)
		equal(t, "Done()", r.Done(), nil)
	})

	t.Run("should register nothing once the registration failed", func(t *testing.T) {
		r := NewRegistration(prometheus.NewRegistry())
		Register(r, prometheus.NewCounterVec(prometheus.CounterOpts{Name: "\xff", Help: "c"}, nil))
		equal(t, "histogram", RegisterHistogram(r, histogramOpts(nil), nil), (*prometheus.HistogramVec)(nil))
	})

	t.Run("should not change the buckets of the options", func(t *testing.T) {
		buckets := []float64{1, 2}
		histogram := RegisterHistogram(NewRegistration(prometheus.NewRegistry()), histogramOpts(buckets), nil)
		buckets[0] = 0
		mu.Lock()
		defer mu.Unlock()
		equal(t, "buckets", histogramBuckets[histogram], []float64{1, 2})
	})
}

func Test_Registration_Done(t *testing.T) {
	t.Run("should unregister the metrics registered on failure, forgetting their buckets", func(t *testing.T) {
		registry := prometheus.NewRegistry()
		if err := registry.Register(prometheus.NewGauge(prometheus.GaugeOpts{Name: "g", Help: "g"})); err != nil {
			t.Fatal(err)
		}
		r := NewRegistration(registry)
		Register(r, prometheus.NewCounterVec(prometheus.CounterOpts{Name: "c", Help: "c"}, nil))
		histogram := RegisterHistogram(r, histogramOpts([]float64{1}), nil)
		Register(r, prometheus.NewCounterVec(prometheus.CounterOpts{Name: "g", Help: "g"}, nil))
		if r.Done() == nil {
			t.Fatal("Done() = nil, want an error")
		}
		equal(t, "c registered", registry.Unregister(prometheus.NewCounterVec(prometheus.CounterOpts{Name: "c", Help: "c"}, nil)), false)
		equal(t, "h registered", registry.Unregister(prometheus.NewHistogramVec(histogramOpts([]float64{1}), nil)), false)
		mu.Lock()
		_, known := histogramBuckets[histogram]
		mu.Unlock()
		equal(t, "buckets known", known, false)
	})
}

func Test_Buckets(t *testing.T) {
	t.Run("should accept a non-empty list of increasing numbers", func(t *testing.T) {
		for _, tc := range []struct {
			name  string
			value any
			want  []float64
		}{
			{"floats", []float64{0.5, 2}, []float64{0.5, 2}},
			{"numbers", []any{int8(0), uint(1), float32(1.5), 2}, []float64{0, 1, 1.5, 2}},
		} {
			t.Run(tc.name, func(t *testing.T) {
				got, ok := Buckets(tc.value)
				equal(t, "ok", ok, true)
				equal(t, "Buckets()", got, tc.want)
			})
		}
	})

	t.Run("should refuse any other value", func(t *testing.T) {
		for _, tc := range []struct {
			name  string
			value any
		}{
			{"string", "1,2"},
			{"nil", nil},
			{"empty floats", []float64{}},
			{"empty list", []any{}},
			{"non-numeric bucket", []any{1, "2"}},
			{"decreasing", []any{2, 1}},
			{"repeated", []float64{1, 1}},
			{"NaN", []float64{math.NaN()}},
		} {
			t.Run(tc.name, func(t *testing.T) {
				_, ok := Buckets(tc.value)
				equal(t, "ok", ok, false)
			})
		}
	})

	t.Run("should return a copy of the floats", func(t *testing.T) {
		floats := []float64{1, 2}
		got, _ := Buckets(floats)
		floats[0] = 0
		equal(t, "Buckets()", got, []float64{1, 2})
	})
}

func Test_Number(t *testing.T) {
	t.Run("should convert the numbers of any kind", func(t *testing.T) {
		for _, tc := range []struct {
			name  string
			value any
			want  float64
			ok    bool
		}{
			{"int", -2, -2, true},
			{"uint", uintptr(3), 3, true},
			{"float", float32(0.5), 0.5, true},
			{"string", "1", 0, false},
		} {
			t.Run(tc.name, func(t *testing.T) {
				got, ok := Number(tc.value)
				equal(t, "ok", ok, tc.ok)
				equal(t, "Number()", got, tc.want)
			})
		}
	})
}
