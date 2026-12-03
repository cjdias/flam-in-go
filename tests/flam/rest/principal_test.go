package rest

import (
	"context"
	"testing"

	"github.com/cjdias/flam-in-go/pkg/flam/rest"
	"github.com/cjdias/flam-in-go/tests/flam/testutil"
)

func Test_Principal(t *testing.T) {
	t.Run("should hold no principal in a nil or bare context", func(t *testing.T) {
		var nilCtx context.Context
		principal, ok := rest.PrincipalOf(nilCtx)
		testutil.Equal(t, "nil principal", principal, "")
		testutil.Equal(t, "nil ok", ok, false)

		principal, ok = rest.PrincipalOf(context.Background())
		testutil.Equal(t, "bare principal", principal, "")
		testutil.Equal(t, "bare ok", ok, false)
	})

	t.Run("should return the principal set", func(t *testing.T) {
		ctx := rest.WithPrincipal(context.Background(), "alice")
		principal, ok := rest.PrincipalOf(ctx)
		testutil.Equal(t, "principal", principal, "alice")
		testutil.Equal(t, "ok", ok, true)

		principal, ok = rest.PrincipalOf(rest.WithPrincipal(ctx, "bob"))
		testutil.Equal(t, "replaced principal", principal, "bob")
		testutil.Equal(t, "replaced ok", ok, true)
	})

	t.Run("should take an empty principal for none", func(t *testing.T) {
		ctx := rest.WithPrincipal(rest.WithPrincipal(context.Background(), "alice"), "")
		principal, ok := rest.PrincipalOf(ctx)
		testutil.Equal(t, "principal", principal, "")
		testutil.Equal(t, "ok", ok, false)
	})
}

func Test_PrincipalSource(t *testing.T) {
	t.Run("should hold no source in a nil or bare context", func(t *testing.T) {
		var nilCtx context.Context
		source, ok := rest.PrincipalSourceOf(nilCtx)
		testutil.Equal(t, "nil source", source, "")
		testutil.Equal(t, "nil ok", ok, false)

		source, ok = rest.PrincipalSourceOf(context.Background())
		testutil.Equal(t, "bare source", source, "")
		testutil.Equal(t, "bare ok", ok, false)
	})

	t.Run("should return the principal and the source set", func(t *testing.T) {
		ctx := rest.WithPrincipalFrom(context.Background(), "ci", "apikey")
		principal, ok := rest.PrincipalOf(ctx)
		testutil.Equal(t, "principal", principal, "ci")
		testutil.Equal(t, "principal ok", ok, true)
		source, ok := rest.PrincipalSourceOf(ctx)
		testutil.Equal(t, "source", source, "apikey")
		testutil.Equal(t, "source ok", ok, true)
	})

	t.Run("should hold no source for a principal set without one", func(t *testing.T) {
		ctx := rest.WithPrincipal(rest.WithPrincipalFrom(context.Background(), "ci", "apikey"), "ci")
		source, ok := rest.PrincipalSourceOf(ctx)
		testutil.Equal(t, "source", source, "")
		testutil.Equal(t, "ok", ok, true)
	})

	t.Run("should hold no source for an empty principal", func(t *testing.T) {
		source, ok := rest.PrincipalSourceOf(rest.WithPrincipalFrom(context.Background(), "", "apikey"))
		testutil.Equal(t, "source", source, "")
		testutil.Equal(t, "ok", ok, false)
	})
}
