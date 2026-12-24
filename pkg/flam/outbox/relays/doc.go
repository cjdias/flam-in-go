// Package relays provides the bundle registering every outbox relay
// driver bundle, to be registered along with the
// [github.com/cjdias/flam-in-go/pkg/flam/outbox] bundle, while its sub
// packages hold the relay drivers: database, storing the messages in a
// table of a database connection with the gorm transaction of the caller.
package relays
