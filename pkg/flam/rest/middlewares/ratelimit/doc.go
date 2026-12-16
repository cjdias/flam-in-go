// Package ratelimit is the REST middleware driver limiting the rate of the
// requests of each client with a token bucket: a bucket of
// [ConfigFieldBurst] tokens, refilled at [ConfigFieldRate] tokens per
// second, each request taking one. A request finding the bucket of its
// client empty is answered with a 429 envelope of [ErrRateLimited], along
// with a Retry-After header holding the seconds until a token is back. The
// buckets are shared by all the endpoints of the servers the middleware
// wraps, the requests matching none included.
//
// The buckets are held by the store of the middleware, [ConfigFieldStore],
// an id in the
// [github.com/cjdias/flam-in-go/pkg/flam.IRateLimitStoreFactory] of
// [github.com/cjdias/flam-in-go/pkg/flam/ratelimit], "memory" by default,
// the store the memory driver of
// [github.com/cjdias/flam-in-go/pkg/flam/ratelimit/stores/memory]
// configures, holding them in the process. Configure a store of the redis
// or database driver to share the buckets between the instances of an
// application, so that a client is limited across them all:
//
//	flam:
//	  ratelimit:
//	    stores:
//	      shared: {driver: flam.ratelimit.stores.driver.redis, connection: main}
//	  rest:
//	    defaults:
//	      middlewares:
//	        ratelimit: {store: shared}
//
// The keys of the buckets start with the id of the middleware, so that
// two middlewares sharing a store never share a bucket. A request the
// store fails to take a token for, as when its backend is down, is
// answered with a 503 envelope of [ErrStore], unless the middleware fails
// open, by [ConfigFieldFailOpen], in which case it is served.
//
// A client is told by its principal, read by
// [github.com/cjdias/flam-in-go/pkg/flam/rest.PrincipalOf], when an
// authentication middleware set one before this one, or else by the IP of
// the remote address of the request, an IPv6 address being reduced to its
// prefix of [ConfigFieldIPv6Prefix] bits, as a single client is commonly
// given a whole /64. Behind a proxy, set [ConfigFieldTrustedProxyHeader],
// such as to "X-Forwarded-For": the IP is then the last one of the header,
// the one added by the proxy, as the ones before it are sent by the client
// and may be forged, and the remote address is used when the header holds
// no valid IP. Leave it unset otherwise, the default, as any client can
// send the header to pose as many.
package ratelimit
