# cache examples

The cache feature provides the serializer, key generator and adaptor
factories: an adaptor caches objects under the keys of its key generator
(by default the `field` one, keying by type and `Id`), as the strings of
its serializer (by default `json`). The adaptor drivers are `memory`, in
the process, `redis`, in a Redis server, and `invalidating`, keeping the
memory caches of several processes consistent through a broker. The
`Loader` reads objects through an adaptor with the cache-aside pattern.

| Folder | What it shows | Needs |
|---|---|---|
| [memory](memory) | memory adaptor: Set, Has, Get, Del, keys, LRU eviction, ephemeral values on the application clock, errors | nothing |
| [redis](redis) | redis adaptor over a mini connection: keys and values in the server, Redis TTLs, adaptors kept apart by key prefixes, decoding and connection errors | nothing |
| [key_generators](key_generators) | field key generator and its field, prefix and type options, Stringer fields, a key generator driver of the program, errors | nothing |
| [serializers](serializers) | JSON serializer, a gob serializer driver of the program, adaptors choosing their serializer, encoding and decoding errors | nothing |
| [loader](loader) | cache-aside Loader: hits and misses, single flight, ttl and jitter, negative cache, load timeout, panics, fail open and fail closed | nothing |
| [invalidating](invalidating) | invalidating adaptors over memory ones and a Redis Pub/Sub broker: Del and Set propagation, silent Loader fills, non-broadcasting broker error | nothing |
