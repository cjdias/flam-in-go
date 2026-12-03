package cache

import (
	"context"
	"sync"
)

// NewFillContext returns a child of the context marking the calls of the
// adaptor methods given it as those of a cache fill: the reading of an
// object missing from the cache, the loading of its value from its
// source, then the storing of that value, as a [Loader] does, a nil
// context being the background one.
//
// An adaptor whose values may be invalidated while a fill loads them,
// such as the adaptors of
// [github.com/cjdias/flam-in-go/pkg/flam/cache/adaptors/invalidating],
// records with [Fill.Mark], when the fill reads a key, the generation of
// its invalidations, and skips the storing of a value whose key was
// invalidated since, as the value may have been loaded before the
// invalidation, and so be stale. The other adaptors ignore the mark.
func NewFillContext(
	ctx context.Context,
) context.Context {
	if ctx == nil {
		ctx = context.Background()
	}
	return context.WithValue(ctx, fillContextKey{}, &Fill{marks: map[fillMark]uint64{}})
}

// FillFromContext returns the fill marked on the context by
// [NewFillContext], or nil when none, as for a nil context.
func FillFromContext(
	ctx context.Context,
) *Fill {
	if ctx == nil {
		return nil
	}
	fill, _ := ctx.Value(fillContextKey{}).(*Fill)
	return fill
}

// Fill is a cache fill, marked on its context by [NewFillContext],
// holding the generations of the invalidations of the keys it read, as
// recorded by the adaptors, each under the owner it gives, such as
// itself, so that the adaptors wrapping each other keep their own. It is
// safe for concurrent use.
type Fill struct {
	mu    sync.Mutex
	marks map[fillMark]uint64
}

// Mark records the generation of the invalidations of the key of the
// owner, a comparable value, when the fill reads it, unless recorded
// already, the first reading being the one before the loading.
func (f *Fill) Mark(
	owner any,
	key string,
	generation uint64,
) {
	f.mu.Lock()
	defer f.mu.Unlock()
	mark := fillMark{owner: owner, key: key}
	if _, ok := f.marks[mark]; !ok {
		f.marks[mark] = generation
	}
}

// Generation returns the generation recorded by [Fill.Mark] for the key
// of the owner, and false when none was.
func (f *Fill) Generation(
	owner any,
	key string,
) (uint64, bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	generation, ok := f.marks[fillMark{owner: owner, key: key}]
	return generation, ok
}

// fillContextKey is the key of the fill of a context.
type fillContextKey struct{}

// fillMark is the key of a generation recorded by a fill.
type fillMark struct {
	owner any
	key   string
}
