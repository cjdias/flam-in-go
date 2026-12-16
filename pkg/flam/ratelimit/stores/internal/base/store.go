package base

import (
	"context"
	"time"

	"github.com/cjdias/flam-in-go/pkg/flam"
)

// Backend holds the buckets of a driver, each as the time it is full
// again. Its Take method takes the token atomically, as [Bucket] Take
// does, and fails with the errors of the backend only.
type Backend interface {
	// Take takes a token at now from the bucket of the key, reporting
	// whether there was one, or else the time until there is.
	Take(ctx context.Context, key string, now time.Time, bucket Bucket) (bool, time.Duration, error)
}

// NewStore returns the [flam.IRateLimitStore] of the id over the backend,
// reading the time from the clock.
func NewStore(
	id string,
	backend Backend,
	clock flam.IClock,
) flam.IRateLimitStore {
	return &store{
		id:      id,
		backend: backend,
		clock:   clock,
	}
}

// store is the [flam.IRateLimitStore] returned by [NewStore].
type store struct {
	id      string
	backend Backend
	clock   flam.IClock
}

func (s *store) Id() string {
	return s.id
}

// Take takes a token from the bucket of the key under the limit, failing
// with ratelimit.ErrInvalidKey for an empty key, ratelimit.ErrInvalidLimit
// for an invalid limit and ratelimit.ErrStorage when the backend fails.
func (s *store) Take(
	ctx context.Context,
	key string,
	limit flam.RateLimit,
) (bool, time.Duration, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if key == "" {
		return false, 0, newErrInvalidKey(storeTakeMessage, s.id, key)
	}
	bucket, ok := NewBucket(limit)
	if !ok {
		return false, 0, newErrInvalidLimit(storeTakeMessage, s.id, key)
	}
	allowed, wait, err := s.backend.Take(ctx, key, s.clock.Now(), bucket)
	if err != nil {
		return false, 0, newErrStorage(storeTakeMessage, s.id, key, err)
	}
	return allowed, wait, nil
}

// storeTakeMessage is the message of the errors returned by Take.
const storeTakeMessage = "unable to take rate limit token"
