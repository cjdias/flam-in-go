// Package queues provides the bundle registering every job queue driver
// bundle, to be registered along with the
// [github.com/cjdias/flam-in-go/pkg/flam/jobs] bundle, while its sub
// packages hold the queue drivers: database, storing the jobs in a table
// of a database connection, and broker, carrying them as the messages of
// a broker, trading the guarantees of the database for the throughput of
// the broker.
package queues
