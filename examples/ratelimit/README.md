# ratelimit examples

The rate limit feature holds token buckets: a `flam.RateLimit` of a burst
and a rate, applied to string keys by a store, whose `Take` tells whether a
token was left, or else the time until there is one. The memory store keeps
the buckets in the process; the redis and database stores keep them in a
backend shared by the instances of an application, limiting a client
across them all.

| Folder | What it shows | Needs |
|---|---|---|
| [memory](memory) | the token bucket semantics on a manual clock: burst, wait, refill, independent keys, the bound on the buckets held, the errors of the stores | nothing |
| [throttle](throttle) | using the answer of a store on the real clock: refusing with Retry-After, waiting for a token before each call, bounding the wait with a deadline | nothing |
| [redis](redis) | redis stores of two instances sharing their buckets (miniredis), how a bucket is stored, prefixes, storage failures | nothing |
| [database](database) | database stores of two instances sharing a SQLite table, the rows of the buckets, their cleanup, a table created by the application with Migrate | nothing |
