package cache

import (
	"context"
	"testing"

	"github.com/cjdias/flam-in-go/pkg/flam/cache"
	"github.com/cjdias/flam-in-go/tests/flam/testutil"
)

func Test_FillContext(t *testing.T) {
	t.Run("should hold no fill unless marked", func(t *testing.T) {
		var nilCtx context.Context
		testutil.Equal(t, "nil context", cache.FillFromContext(nilCtx), (*cache.Fill)(nil))
		testutil.Equal(t, "background", cache.FillFromContext(context.Background()), (*cache.Fill)(nil))
	})

	t.Run("should mark a fill on the context, a nil one being the background one", func(t *testing.T) {
		var nilCtx context.Context
		for _, tc := range []struct {
			name string
			ctx  context.Context
		}{
			{"nil context", nilCtx},
			{"background", context.Background()},
		} {
			t.Run(tc.name, func(t *testing.T) {
				ctx := cache.NewFillContext(tc.ctx)
				fill := cache.FillFromContext(ctx)
				if fill == nil {
					t.Fatal("no fill marked")
				}
				testutil.Equal(t, "same fill", testutil.SamePointer(cache.FillFromContext(ctx), fill), true)
				if cache.FillFromContext(cache.NewFillContext(ctx)) == fill {
					t.Error("a new fill context shares the fill of its parent")
				}
			})
		}
	})

	t.Run("should record the first generation of each key of each owner", func(t *testing.T) {
		fill := cache.FillFromContext(cache.NewFillContext(context.Background()))
		first, second := new(int), new(int)
		fill.Mark(first, "k", 1)
		fill.Mark(first, "k", 2)
		fill.Mark(second, "k", 3)
		for _, tc := range []struct {
			name  string
			owner any
			key   string
			want  uint64
			ok    bool
		}{
			{"first mark of the key", first, "k", 1, true},
			{"key of another owner", second, "k", 3, true},
			{"key not marked", first, "other", 0, false},
		} {
			t.Run(tc.name, func(t *testing.T) {
				generation, ok := fill.Generation(tc.owner, tc.key)
				testutil.Equal(t, "generation", generation, tc.want)
				testutil.Equal(t, "ok", ok, tc.ok)
			})
		}
	})
}
