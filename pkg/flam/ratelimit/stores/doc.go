// Package stores provides the bundle registering every rate limit store
// driver bundle, to be registered along with the
// [github.com/cjdias/flam-in-go/pkg/flam/ratelimit] bundle, while its sub
// packages hold the store drivers: memory, holding the buckets in the
// process, and redis and database, holding them in a backend shared by
// the instances of an application.
package stores
