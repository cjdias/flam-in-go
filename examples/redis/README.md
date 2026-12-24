# redis examples

The redis feature provides the `flam.IRedisConnectionFactory`, creating
[go-redis](https://github.com/redis/go-redis) connections from the
configuration at `flam.redis.connections`. The `mini` driver starts an
in-memory Redis server ([miniredis](https://github.com/alicebob/miniredis))
per connection, for tests and local runs; the `standard` driver reaches a
real server. Both give the same connection interface, the commands of a
go-redis client. The connections are used by the cache, lock, rate limit
and broker features too.

| Folder | What it shows | Needs |
|---|---|---|
| [mini](mini) | mini connections: commands, pipelines, inspecting and fast forwarding the in-memory server, isolated connections, passwords, factory errors | nothing |
| [standard](standard) | standard connections: address, database and go-redis options, transactions, pool stats, lazy connection to an unreachable server | `FLAM_EXAMPLE_REDIS_ADDR` (host:port of a Redis server) |
