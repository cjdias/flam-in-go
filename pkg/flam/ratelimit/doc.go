// Package ratelimit is the rate limit feature: the bundle returned from
// [NewBundle] provides the
// [github.com/cjdias/flam-in-go/pkg/flam.IRateLimitStoreFactory] of an
// application, which creates the stores described by the configuration at
// [StoreConfigPath], holding the token buckets of the rate limiters, such
// as the one of the REST middleware of
// [github.com/cjdias/flam-in-go/pkg/flam/rest/middlewares/ratelimit]:
//
//	flam:
//	  ratelimit:
//	    stores:
//	      shared: {driver: flam.ratelimit.stores.driver.redis, connection: main}
//
// The store drivers are the sub packages of
// [github.com/cjdias/flam-in-go/pkg/flam/ratelimit/stores]: memory,
// holding the buckets in the process, redis and database, holding them in
// a backend shared by the instances of an application, so that a client
// is limited across them all.
//
// Every driver applies the generic cell rate algorithm, the token bucket
// of [github.com/cjdias/flam-in-go/pkg/flam.RateLimit] held as the single
// time its bucket is full again: a take at a time before that time minus
// the burst less one token interval finds the bucket empty, and pushes it
// one interval later otherwise. A bucket is thus a single value, read and
// written atomically by the backend, and dropped once full again. Every
// driver holds the times as whole microseconds, the interval between two
// tokens being one over the rate rounded up to the microsecond, so that a
// rate over a million tokens per second is taken as a million, and the
// drivers agree on every take.
package ratelimit
