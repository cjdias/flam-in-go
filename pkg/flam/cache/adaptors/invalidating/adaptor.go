package invalidating

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"hash/maphash"
	"sync"
	"sync/atomic"
	"time"

	"github.com/cjdias/flam-in-go/pkg/flam"
	"github.com/cjdias/flam-in-go/pkg/flam/cache"
	"github.com/cjdias/flam-in-go/pkg/flam/internal/value"
)

// NewAdaptor returns the [flam.ICacheKeyedAdaptor] of the id wrapping the
// wrapped adaptor, a [flam.ICacheKeyedAdaptor]: it reads and writes the
// values in the wrapped adaptor, then publishes the keys it removes, and
// those it stores unless publishSet is false or the store is a cache
// fill, marked by [cache.NewFillContext], on the topic of the broker,
// while removing from the wrapped adaptor the keys the other adaptors
// publish there, ignoring its own messages.
//
// It subscribes to the topic before returning, the subscription lasting
// until the adaptor is closed, and fails with ErrSubscribe, joined with
// the error of the broker, when it cannot. It fails with ErrNilAdaptor or
// ErrNilBroker when the wrapped adaptor or the broker is nil, with
// ErrNotKeyed when the wrapped adaptor is not a
// [flam.ICacheKeyedAdaptor], with ErrNotBroadcast when the broker is not
// a [flam.IBrokerBroadcaster] broadcasting its messages, as every process
// must receive the keys, and with ErrInvalidField when the topic is
// empty.
//
// Closing the adaptor closes its subscription, but neither the wrapped
// adaptor nor the broker, owned by their factories.
func NewAdaptor(
	id string,
	wrapped flam.ICacheAdaptor,
	broker flam.IBroker,
	topic string,
	publishSet bool,
) (flam.ICacheKeyedAdaptor, error) {
	if value.IsNil(wrapped) {
		return nil, newErrNilAdaptor(adaptorNewMessage, id)
	}
	keyed, ok := wrapped.(flam.ICacheKeyedAdaptor)
	switch {
	case !ok:
		return nil, newErrNotKeyed(adaptorNewMessage, id, wrapped.Id())
	case value.IsNil(broker):
		return nil, newErrNilBroker(adaptorNewMessage, id)
	case !broadcasts(broker):
		return nil, newErrNotBroadcast(adaptorNewMessage, id, broker.Id())
	case topic == "":
		return nil, newErrInvalidField(adaptorNewMessage, id, ConfigFieldTopic)
	}

	a := &adaptor{
		id:         id,
		wrapped:    keyed,
		broker:     broker,
		topic:      topic,
		publishSet: publishSet,
		instance:   rand.Text(),
		seed:       maphash.MakeSeed(),
	}
	sub, err := broker.Subscribe(context.Background(), topic, a.handle)
	if err != nil {
		return nil, newErrSubscribe(adaptorNewMessage, id, topic, err)
	}
	a.subscription = sub
	return a, nil
}

// adaptor is the [flam.ICacheKeyedAdaptor] returned by
// [NewAdaptor].
type adaptor struct {
	id           string
	wrapped      flam.ICacheKeyedAdaptor
	broker       flam.IBroker
	topic        string
	publishSet   bool
	instance     string // the random id of the adaptor, in HeaderInstance
	subscription flam.IBrokerSubscription
	seed         maphash.Seed
	generations  [generationBuckets]atomic.Uint64 // of the invalidations, per bucket of keys

	closeOnce sync.Once
	closeErr  error
}

func (a *adaptor) Id() string {
	return a.id
}

// Close closes the subscription, once, returning its error.
func (a *adaptor) Close() error {
	a.closeOnce.Do(func() {
		a.closeErr = a.subscription.Close()
	})
	return a.closeErr
}

// Has calls the Has method of the adaptor wrapped.
func (a *adaptor) Has(
	ctx context.Context,
	objects ...any,
) ([]bool, error) {
	return a.wrapped.Has(ctx, objects...)
}

// Get calls the Get method of the adaptor wrapped. Called by a cache
// fill, as marked by [cache.NewFillContext], it first records on the fill
// the generation of the invalidations of the keys of the objects.
func (a *adaptor) Get(
	ctx context.Context,
	objects ...any,
) ([]any, error) {
	if fill := cache.FillFromContext(ctx); fill != nil {
		if keys, err := a.wrapped.Keys(objects...); err == nil { // else the Get below fails
			for _, key := range keys {
				fill.Mark(a, key, a.generation(key))
			}
		}
	}
	return a.wrapped.Get(ctx, objects...)
}

// Set stores the objects in the adaptor wrapped, then publishes their
// keys, unless publishSet is false. Called by a cache fill, it skips the
// objects whose keys were invalidated since the fill read them, and
// publishes nothing, so that the processes filling the same keys do not
// evict the values of one another.
func (a *adaptor) Set(
	ctx context.Context,
	objects ...any,
) error {
	return a.set(ctx, objects, func(objects []any) error {
		return a.wrapped.Set(ctx, objects...)
	})
}

// SetEphemeral stores the objects in the adaptor wrapped, then publishes
// their keys, unless publishSet is false. Called by a cache fill, it
// skips the objects whose keys were invalidated since the fill read them,
// and publishes nothing, as Set does.
func (a *adaptor) SetEphemeral(
	ctx context.Context,
	ttl time.Duration,
	objects ...any,
) error {
	return a.set(ctx, objects, func(objects []any) error {
		return a.wrapped.SetEphemeral(ctx, ttl, objects...)
	})
}

// Del removes the values of the objects from the adaptor wrapped, then
// publishes their keys.
func (a *adaptor) Del(
	ctx context.Context,
	objects ...any,
) error {
	keys, err := a.wrapped.Keys(objects...)
	if err != nil {
		return err
	}
	return a.DelKeys(ctx, keys...)
}

// Keys calls the Keys method of the adaptor wrapped.
func (a *adaptor) Keys(
	objects ...any,
) ([]string, error) {
	return a.wrapped.Keys(objects...)
}

// DelKeys removes the values of the keys from the adaptor wrapped, then
// publishes them.
func (a *adaptor) DelKeys(
	ctx context.Context,
	keys ...string,
) error {
	a.invalidate(keys)
	if err := a.wrapped.DelKeys(ctx, keys...); err != nil {
		return err
	}
	return a.publish(ctx, adaptorDelMessage, keys)
}

// Messages of the errors returned by NewAdaptor, the adaptor methods and
// the handler of the subscription.
const (
	adaptorNewMessage    = "unable to create invalidating cache adaptor"
	adaptorSetMessage    = "unable to set in invalidating cache"
	adaptorDelMessage    = "unable to delete from invalidating cache"
	adaptorHandleMessage = "unable to handle invalidating cache keys"
)

// generationBuckets is the number of buckets the keys are hashed into to
// count their invalidations, bounding the memory taken by the counters:
// the keys sharing a bucket share their count, a fill of one being
// skipped when another is invalidated, which only costs a later load.
const generationBuckets = 1024

// set takes the keys of the objects, then stores the objects with the
// store function and publishes their keys, unless publishSet is false.
// Other than for a cache fill, it first counts the keys as invalidated,
// so that a fill under way does not store a value read before. A cache
// fill publishes nothing, as its value is no change to the source.
func (a *adaptor) set(
	ctx context.Context,
	objects []any,
	store func(objects []any) error,
) error {
	keys, err := a.wrapped.Keys(objects...)
	if err != nil {
		return err
	}
	if fill := cache.FillFromContext(ctx); fill != nil {
		objects, keys = a.fresh(fill, objects, keys)
		if len(objects) == 0 {
			return nil
		}
		if err := store(objects); err != nil {
			return err
		}
		// a fill stores the value of the source of truth, which the other
		// processes hold or load as well: publishing it would evict their
		// own copies, each fill then evicting those of the others
		return a.undo(ctx, fill, keys)
	}
	a.invalidate(keys)
	if err := store(objects); err != nil {
		return err
	}
	if !a.publishSet {
		return nil
	}
	return a.publish(ctx, adaptorSetMessage, keys)
}

// fresh returns the objects, and their keys, not invalidated since the
// fill read them, those the fill did not read being taken as fresh.
func (a *adaptor) fresh(
	fill *cache.Fill,
	objects []any,
	keys []string,
) ([]any, []string) {
	freshObjects, freshKeys := make([]any, 0, len(objects)), make([]string, 0, len(keys))
	for i, key := range keys {
		if !a.stale(fill, key) {
			freshObjects, freshKeys = append(freshObjects, objects[i]), append(freshKeys, key)
		}
	}
	return freshObjects, freshKeys
}

// undo removes from the adaptor wrapped the values of the keys stored by
// the fill but invalidated while they were, the invalidation having
// possibly removed them before they were stored.
func (a *adaptor) undo(
	ctx context.Context,
	fill *cache.Fill,
	keys []string,
) error {
	stale := make([]string, 0, len(keys))
	for _, key := range keys {
		if a.stale(fill, key) {
			stale = append(stale, key)
		}
	}
	if len(stale) == 0 {
		return nil
	}
	return a.wrapped.DelKeys(ctx, stale...)
}

// stale reports whether the key was invalidated since the fill read it.
func (a *adaptor) stale(
	fill *cache.Fill,
	key string,
) bool {
	generation, ok := fill.Generation(a, key)
	return ok && generation != a.generation(key)
}

// invalidate counts the keys as invalidated, before their values are
// removed or replaced.
func (a *adaptor) invalidate(
	keys []string,
) {
	for _, key := range keys {
		a.bucket(key).Add(1)
	}
}

// generation returns the count of the invalidations of the key.
func (a *adaptor) generation(
	key string,
) uint64 {
	return a.bucket(key).Load()
}

// bucket returns the counter of the invalidations of the key.
func (a *adaptor) bucket(
	key string,
) *atomic.Uint64 {
	return &a.generations[maphash.String(a.seed, key)%generationBuckets]
}

// publish publishes the keys, if any, as a JSON array, with the instance
// of the adaptor in the HeaderInstance header.
func (a *adaptor) publish(
	ctx context.Context,
	message string,
	keys []string,
) error {
	if len(keys) == 0 {
		return nil
	}
	if ctx == nil {
		ctx = context.Background()
	}
	payload, _ := json.Marshal(keys) // a []string always encodes
	headers := map[string]string{HeaderInstance: a.instance}
	if err := a.broker.Publish(ctx, a.topic, payload, headers); err != nil {
		return newErrPublish(message, a.id, a.topic, err)
	}
	return nil
}

// handle removes from the adaptor wrapped the keys of a message published
// by another adaptor, ignoring the messages of this one.
func (a *adaptor) handle(
	ctx context.Context,
	msg flam.IBrokerMessage,
) error {
	if msg.Headers()[HeaderInstance] == a.instance {
		return nil
	}
	var keys []string
	if err := json.Unmarshal(msg.Payload(), &keys); err != nil {
		return newErrDecode(adaptorHandleMessage, a.id, msg.Topic(), err)
	}
	a.invalidate(keys)
	return a.wrapped.DelKeys(ctx, keys...)
}

// broadcasts reports whether the broker delivers every message to every
// subscription, false when it cannot tell.
func broadcasts(
	broker flam.IBroker,
) bool {
	b, ok := broker.(flam.IBrokerBroadcaster)
	return ok && b.Broadcasts()
}
