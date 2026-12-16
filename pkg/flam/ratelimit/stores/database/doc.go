// Package database is the rate limit store driver of the relational
// databases: its stores hold their buckets in the [Table] table of a
// database connection of
// [github.com/cjdias/flam-in-go/pkg/flam.IDatabaseConnectionFactory],
// named by its id in their connection field, or its default, so that the
// stores of the instances of an application sharing a database share the
// buckets of the keys, limiting a client across them all. It fits the
// applications having a database but no Redis server, a take costing a
// read and a write of a row.
//
// The bucket of a key is the row of the key, holding the time in
// microseconds since the Unix epoch it is full again, the interval
// between two tokens being rounded up to the microsecond. A take pushes
// that time by a single update conditioned on a token being left, so that
// the database takes the tokens atomically, on every dialect and without
// locking the row beyond the update. A take updating no row reads it to
// report the wait, or inserts it, ignoring a conflicting row, when
// missing, trying again when the row changed in between, as when another
// take inserted it first. With SQLite, which serializes the writes, set a
// busy timeout on the connection, such as the "_busy_timeout" parameter.
//
// The rows of the buckets full again are deleted by a take, every
// [ConfigFieldCleanup], no goroutine running in the background. The time
// is read from the [github.com/cjdias/flam-in-go/pkg/flam.IClock] of the
// container: keep the clocks of the instances synchronized, such as with
// NTP, as a skew between them shifts the refill of the buckets they share
// by as much.
//
// The table is created or updated by the stores when created, with gorm
// AutoMigrate, unless [ConfigFieldMigrate] is false, in which case the
// application creates it, with [Migrate] or the migration of
// [NewMigration].
package database
