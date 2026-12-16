package redis

import (
	"context"
	"time"

	goredis "github.com/redis/go-redis/v9"

	"github.com/cjdias/flam-in-go/pkg/flam"
	"github.com/cjdias/flam-in-go/pkg/flam/ratelimit/stores/internal/base"
)

// backend holds the buckets of a redis store in the server of its
// connection, under the keys of its prefix, each as the time in
// microseconds since the Unix epoch it is full again.
type backend struct {
	conn   flam.IRedisConnection
	prefix string
}

// Take takes a token at now from the bucket of the key, in one script.
func (b *backend) Take(
	ctx context.Context,
	key string,
	now time.Time,
	bucket base.Bucket,
) (bool, time.Duration, error) {
	reply, err := takeScript.Run(ctx, b.conn, []string{b.prefix + key},
		now.UnixMicro(), bucket.Interval.Microseconds(), bucket.Tolerance.Microseconds()).Int64Slice()
	if err != nil {
		return false, 0, err
	}
	if len(reply) != 2 {
		return false, 0, errReply
	}
	return reply[0] == 1, time.Duration(reply[1]) * time.Microsecond, nil
}

// takeScript takes a token at the time ARGV[1] from the bucket KEYS[1],
// full again at the time it holds, or full when missing, under the
// interval ARGV[2] and the tolerance ARGV[3], every value being whole
// microseconds, the times since the Unix epoch. It returns 1 and 0 when
// there was a token, setting KEYS[1] to the time the bucket is full again,
// expiring then, or else 0 and the microseconds until there is one. The
// times are written with "%d", as Lua writes the numbers of more than 14
// digits in exponent notation, losing their precision, and are exact as
// Lua numbers, being below 2^53 within a century of now.
var takeScript = goredis.NewScript(`
local now = tonumber(ARGV[1])
local full = tonumber(redis.call('GET', KEYS[1]) or ARGV[1])
local ahead = math.max(full - now, 0)
local tolerance = tonumber(ARGV[3])
if ahead > tolerance then
	return {0, ahead - tolerance}
end
local ttl = ahead + tonumber(ARGV[2])
redis.call('SET', KEYS[1], string.format('%d', now + ttl), 'PX', string.format('%d', math.ceil(ttl / 1000)))
return {1, 0}`)
