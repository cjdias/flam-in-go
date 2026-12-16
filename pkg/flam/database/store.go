package database

import (
	"context"
	"database/sql"
	"time"

	"gorm.io/gorm"

	"github.com/cjdias/flam-in-go/pkg/flam"
	"github.com/cjdias/flam-in-go/pkg/flam/internal/value"
)

// NewStore returns the [flam.IDatabaseStore] on the connection, timed by
// the clock and publishing the events of the records on the publisher,
// unless the connection the context of a statement carries publishes them
// already. A nil publisher publishes no event. NewStore fails with
// ErrNilConnection when the connection is nil, and with ErrNilClock when
// the clock is.
//
// The store runs the statements of a context on the connection of its id
// the context carries, put there by [WithContext], as Transaction does,
// or else on its own.
//
// Its Transaction and Snapshot methods, and the writes of [Create],
// [Update], [Remove] and [RemoveWhere], run in a savepoint of the
// transaction the context carries, so that a failing one leaves that
// transaction usable, unless the gorm configuration of the connection
// sets DisableNestedTransaction, as the "disable_nested_transaction" field
// of [github.com/cjdias/flam-in-go/pkg/flam/database/configs/standard]
// does: gorm then opens no savepoint, the nested function running in the
// transaction as it is, so that its failure rolls back none of its
// statements on its own and, on PostgreSQL, aborts the whole transaction.
// Leave that field false for the stores relying on the savepoints.
func NewStore(
	connection flam.IDatabaseConnection,
	clock flam.IClock,
	publisher flam.IPubSub[string, flam.RecordEvent],
) (flam.IDatabaseStore, error) {
	if value.IsNil(connection) {
		return nil, newErrNilConnection(storeNewMessage, "")
	}
	if value.IsNil(clock) {
		return nil, newErrNilClock(storeNewMessage, connection.Id())
	}
	if value.IsNil(publisher) {
		publisher = nil
	}
	return &store{connection: connection, clock: clock, publisher: publisher}, nil
}

// store is the [flam.IDatabaseStore] returned by [NewStore].
type store struct {
	connection flam.IDatabaseConnection
	clock      flam.IClock
	publisher  flam.IPubSub[string, flam.RecordEvent]
}

// compile time check that *store implements IDatabaseStore
var _ flam.IDatabaseStore = (*store)(nil)

func (s *store) Connection() flam.IDatabaseConnection {
	return s.connection
}

func (s *store) Now() time.Time {
	return s.clock.Now()
}

func (s *store) DB(
	ctx context.Context,
) *gorm.DB {
	conn := s.connectionOf(ctx)

	publisher := conn.GetPublisher()
	if publisher == nil {
		publisher = s.publisher
	}
	if publisher != nil {
		ctx = context.WithValue(ctx, flam.ContextPublisherKey, publisher)
	}

	return conn.Gorm().Session(&gorm.Session{
		Context: ctx,
		NowFunc: s.clock.Now,
	})
}

func (s *store) Transaction(
	ctx context.Context,
	run func(ctx context.Context) error,
) error {
	return s.transaction(ctx, run)
}

func (s *store) Snapshot(
	ctx context.Context,
	run func(ctx context.Context) error,
) error {
	switch dialectName(s.connection.Gorm()) {
	case "postgres", "mysql":
		return s.transaction(ctx, run, &sql.TxOptions{Isolation: sql.LevelRepeatableRead, ReadOnly: true})
	default:
		return s.transaction(ctx, run)
	}
}

func (s *store) IsTransaction(
	ctx context.Context,
) bool {
	conn, ok := FromContext(ctx, s.connection.Id())
	if !ok {
		return false
	}
	_, inTransaction := conn.Gorm().Statement.ConnPool.(gorm.TxCommitter)
	return inTransaction
}

// connectionOf returns the connection of the id of the store the context
// carries, or else the one of the store.
func (s *store) connectionOf(
	ctx context.Context,
) flam.IDatabaseConnection {
	if conn, ok := FromContext(ctx, s.connection.Id()); ok {
		return conn
	}
	return s.connection
}

// transaction runs the function in a transaction of the options, or in a
// savepoint of the transaction the context carries, given the context
// carrying it. Without the nested transactions of gorm, disabled by its
// DisableNestedTransaction configuration, a nested one runs in the
// transaction carried as it is, without savepoint.
func (s *store) transaction(
	ctx context.Context,
	run func(ctx context.Context) error,
	options ...*sql.TxOptions,
) error {
	conn := s.connectionOf(ctx)
	return s.DB(ctx).Transaction(func(tx *gorm.DB) error {
		return run(WithContext(ctx, conn.WithConnection(tx)))
	}, options...)
}

// storeNewMessage is the message of the errors returned by NewStore.
const storeNewMessage = "unable to create database store"
