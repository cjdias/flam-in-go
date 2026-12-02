package database

import (
	"context"
	"maps"

	"github.com/cjdias/flam-in-go/pkg/flam"
)

// WithContext returns the context carrying the connection, under its id,
// along with the connections of the other ids the context carries, nil
// leaving the context as it is. A unit of work, such as the transaction
// opened by [flam.IDatabaseStore] Transaction, so reaches every service it
// calls with the context, on the connections of their ids alone.
func WithContext(
	ctx context.Context,
	connection flam.IDatabaseConnection,
) context.Context {
	if connection == nil {
		return ctx
	}
	connections := maps.Clone(contextConnections(ctx))
	if connections == nil {
		connections = map[string]flam.IDatabaseConnection{}
	}
	connections[connection.Id()] = connection
	return context.WithValue(ctx, contextKey{}, connections)
}

// FromContext returns the connection of the id the context carries, if
// any.
func FromContext(
	ctx context.Context,
	id string,
) (flam.IDatabaseConnection, bool) {
	connection, ok := contextConnections(ctx)[id]
	return connection, ok
}

// DetachContext returns the context carrying no connection: the work run with it
// leaves the unit of work of its caller, running on the connection of the
// service, such as the processing of an inbound event committed whatever
// the caller's transaction does.
func DetachContext(
	ctx context.Context,
) context.Context {
	return context.WithValue(ctx, contextKey{}, map[string]flam.IDatabaseConnection(nil))
}

// contextKey is the key of the connections a context carries, by id.
type contextKey struct{}

// contextConnections returns the connections the context carries, by id.
func contextConnections(
	ctx context.Context,
) map[string]flam.IDatabaseConnection {
	connections, _ := ctx.Value(contextKey{}).(map[string]flam.IDatabaseConnection)
	return connections
}
