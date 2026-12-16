package flam

import (
	"context"
	"time"
)

// RateLimit is the token bucket an [IRateLimitStore] applies to a key: a
// bucket of Burst tokens, refilled at Rate tokens per second, each take
// removing one.
type RateLimit struct {
	// Rate is the number of tokens put back in the bucket per second, a
	// finite number over 0.
	Rate float64

	// Burst is the number of tokens of a full bucket, 1 or more.
	Burst int
}

// IRateLimitStore holds the token buckets of the keys of a backend, such
// as the memory of the process or a Redis server, so that the rate
// limiters sharing a backend, such as those of the instances of an
// application, share the buckets of the keys. It is held by an
// [IRateLimitStoreFactory].
//
// A store reads the time from the [IClock] of the container, and forgets
// the bucket of a key once full again, as a missing bucket is a full one.
//
// The errors are [*Error] values wrapping the sentinels of
// [github.com/cjdias/flam-in-go/pkg/flam/ratelimit], holding the store id
// and the key, so that the callers can tell them apart whatever the
// driver. A nil context is taken as [context.Background]. A store is safe
// for concurrent use.
type IRateLimitStore interface {
	IResource

	// Take takes a token from the bucket of the key, non-empty, under the
	// limit, the bucket being full when the store holds none, reporting
	// whether there was one, or else the time until there is, saturating
	// at the maximum [time.Duration]. A key must always be taken under
	// the same limit, as the store holds the state of its bucket only.
	Take(ctx context.Context, key string, limit RateLimit) (bool, time.Duration, error)
}

// IRateLimitStoreCreator creates the rate limit stores of a driver, for
// the [IRateLimitStoreFactory].
type IRateLimitStoreCreator = IResourceCreator[IRateLimitStore]

// IRateLimitStoreFactory creates and holds the rate limit stores, one per
// id.
type IRateLimitStoreFactory = IFactory[IRateLimitStore]
