package memory

import (
	"container/list"
	"context"
	"sync"
	"time"

	"github.com/cjdias/flam-in-go/pkg/flam/ratelimit/stores/internal/base"
)

// backend holds the buckets of a memory store, from the most recently
// taken to the least, up to its maximum number of buckets. A done context
// fails its Take method with its error, as a connection would.
type backend struct {
	maxKeys int

	mu      sync.Mutex               // guards the fields below
	buckets map[string]*list.Element // of *bucket, by key
	recent  *list.List               // of *bucket, the most recent first
}

// bucket is the bucket of a key, as the time it is full again.
type bucket struct {
	key  string
	full time.Time
}

// Take takes a token at now from the bucket of the key, made full when
// missing. It drops beforehand the least recently taken buckets full
// again, and the least recently taken one when the maximum number of
// buckets is reached.
func (b *backend) Take(
	ctx context.Context,
	key string,
	now time.Time,
	limit base.Bucket,
) (bool, time.Duration, error) {
	if err := ctx.Err(); err != nil {
		return false, 0, err
	}
	b.mu.Lock()
	defer b.mu.Unlock()

	for oldest := b.recent.Back(); oldest != nil && !now.Before(oldest.Value.(*bucket).full); oldest = b.recent.Back() {
		b.drop(oldest)
	}

	element, ok := b.buckets[key]
	if ok {
		b.recent.MoveToFront(element)
	} else {
		if b.recent.Len() >= b.maxKeys {
			b.drop(b.recent.Back())
		}
		element = b.recent.PushFront(&bucket{key: key})
		b.buckets[key] = element
	}
	held := element.Value.(*bucket)

	full, allowed, wait := limit.Take(held.full, now)
	held.full = full
	return allowed, wait, nil
}

// drop drops the bucket of the element.
func (b *backend) drop(
	element *list.Element,
) {
	b.recent.Remove(element)
	delete(b.buckets, element.Value.(*bucket).key)
}
