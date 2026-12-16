// Package redis is the rate limit store driver of Redis: its stores hold
// their buckets in the Redis server of a connection of the
// [github.com/cjdias/flam-in-go/pkg/flam.IRedisConnectionFactory], named
// by its id in their connection field, or its default, so that the stores
// of the instances of an application sharing a server share the buckets of
// the keys, limiting a client across them all.
//
// The bucket of a key is the Redis key of the prefix of the store followed
// by the key, holding the time in microseconds since the Unix epoch it is
// full again, read and written by a Lua script, so that a token is never
// taken twice, and expiring once the bucket is full again, so that the
// server holds the buckets of the active keys only.
//
// The time is read from the
// [github.com/cjdias/flam-in-go/pkg/flam.IClock] of the container, rather
// than from the server, so that the tests control it with a fake clock:
// keep the clocks of the instances synchronized, such as with NTP, as a
// skew between them shifts the refill of the buckets they share by as
// much. Closing a store leaves its connection open, as the connection
// factory owns it.
package redis
