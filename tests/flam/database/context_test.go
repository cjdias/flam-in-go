package database

import (
	"context"
	"testing"

	"github.com/cjdias/flam-in-go/pkg/flam"
	"github.com/cjdias/flam-in-go/pkg/flam/database"
	"github.com/cjdias/flam-in-go/tests/flam/testutil"
)

// newConnectionOf returns the connection of the id over a new SQLite
// database.
func newConnectionOf(t *testing.T, id string) flam.IDatabaseConnection {
	t.Helper()
	conn, err := database.NewConnection(id, openDB(t))
	testutil.NoError(t, err)
	return conn
}

func Test_WithContext(t *testing.T) {
	t.Run("should carry the connection under its id", func(t *testing.T) {
		conn := newConnectionOf(t, "main")
		ctx := database.WithContext(context.Background(), conn)

		got, ok := database.FromContext(ctx, "main")
		testutil.Equal(t, "ok", ok, true)
		testutil.Equal(t, "connection", got == conn, true)

		got, ok = database.FromContext(ctx, "audit")
		testutil.Equal(t, "other ok", ok, false)
		testutil.Equal(t, "other connection", got, flam.IDatabaseConnection(nil))
	})

	t.Run("should leave the context as it is with a nil connection", func(t *testing.T) {
		ctx := context.Background()

		testutil.Equal(t, "WithContext()", database.WithContext(ctx, nil), ctx)
	})

	t.Run("should keep the connection carried with a nil connection", func(t *testing.T) {
		conn := newConnectionOf(t, "main")
		ctx := database.WithContext(context.Background(), conn)

		got, ok := database.FromContext(database.WithContext(ctx, nil), "main")
		testutil.Equal(t, "ok", ok, true)
		testutil.Equal(t, "connection", got == conn, true)
	})

	t.Run("should replace the connection of the same id", func(t *testing.T) {
		outer := newConnectionOf(t, "main")
		inner := newConnectionOf(t, "main")
		ctx := database.WithContext(database.WithContext(context.Background(), outer), inner)

		got, ok := database.FromContext(ctx, "main")
		testutil.Equal(t, "ok", ok, true)
		testutil.Equal(t, "connection", got == inner, true)
	})

	t.Run("should keep the connections of the other ids", func(t *testing.T) {
		main := newConnectionOf(t, "main")
		audit := newConnectionOf(t, "audit")
		ctx := database.WithContext(database.WithContext(context.Background(), main), audit)

		got, ok := database.FromContext(ctx, "main")
		testutil.Equal(t, "main ok", ok, true)
		testutil.Equal(t, "main", got == main, true)
		got, ok = database.FromContext(ctx, "audit")
		testutil.Equal(t, "audit ok", ok, true)
		testutil.Equal(t, "audit", got == audit, true)
	})

	t.Run("should leave the parent context as it is", func(t *testing.T) {
		main := newConnectionOf(t, "main")
		parent := database.WithContext(context.Background(), main)
		database.WithContext(parent, newConnectionOf(t, "main"))
		database.WithContext(parent, newConnectionOf(t, "audit"))

		got, ok := database.FromContext(parent, "main")
		testutil.Equal(t, "main ok", ok, true)
		testutil.Equal(t, "main", got == main, true)
		_, ok = database.FromContext(parent, "audit")
		testutil.Equal(t, "audit ok", ok, false)
	})

	t.Run("should keep the values of the parent context", func(t *testing.T) {
		type key struct{}
		ctx := database.WithContext(context.WithValue(context.Background(), key{}, "value"), newConnectionOf(t, "main"))

		testutil.Equal(t, "Value()", ctx.Value(key{}), any("value"))
	})
}

func Test_FromContext(t *testing.T) {
	t.Run("should answer no connection when the context carries none", func(t *testing.T) {
		got, ok := database.FromContext(context.Background(), "main")
		testutil.Equal(t, "ok", ok, false)
		testutil.Equal(t, "connection", got, flam.IDatabaseConnection(nil))
	})
}

func Test_DetachContext(t *testing.T) {
	t.Run("should drop every connection carried", func(t *testing.T) {
		ctx := database.WithContext(context.Background(), newConnectionOf(t, "main"))
		ctx = database.DetachContext(database.WithContext(ctx, newConnectionOf(t, "audit")))

		for _, id := range []string{"main", "audit"} {
			got, ok := database.FromContext(ctx, id)
			testutil.Equal(t, id+" ok", ok, false)
			testutil.Equal(t, id, got, flam.IDatabaseConnection(nil))
		}
	})

	t.Run("should answer no connection when the context carries none", func(t *testing.T) {
		got, ok := database.FromContext(database.DetachContext(context.Background()), "main")
		testutil.Equal(t, "ok", ok, false)
		testutil.Equal(t, "connection", got, flam.IDatabaseConnection(nil))
	})

	t.Run("should let a connection be carried again, alone", func(t *testing.T) {
		ctx := database.WithContext(context.Background(), newConnectionOf(t, "main"))
		inner := newConnectionOf(t, "audit")
		ctx = database.WithContext(database.DetachContext(ctx), inner)

		got, ok := database.FromContext(ctx, "audit")
		testutil.Equal(t, "ok", ok, true)
		testutil.Equal(t, "connection", got == inner, true)
		_, ok = database.FromContext(ctx, "main")
		testutil.Equal(t, "main ok", ok, false)
	})

	t.Run("should keep the values and the cancellation of the parent context", func(t *testing.T) {
		type key struct{}
		parent, cancel := context.WithCancel(context.WithValue(context.Background(), key{}, "value"))
		ctx := database.DetachContext(parent)

		testutil.Equal(t, "Value()", ctx.Value(key{}), any("value"))
		cancel()
		testutil.Equal(t, "Err()", ctx.Err(), context.Canceled)
	})
}
