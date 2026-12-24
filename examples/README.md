# flam examples

Runnable programs showing every feature of flam, one folder per feature and
one program per scenario. Each program is self-contained (copy a single
`main.go` into your project and it builds), heavily commented, and prints
what it does as it runs, so reading the source next to its output explains
the feature.

Run any example from the root of the repository:

```
go run ./examples/app/lifecycle
```

Run all of them, as the CI does, with:

```
task examples
```

## Conventions

- **No external service by default.** The examples use SQLite files in a
  temporary directory, an in-process Redis
  ([miniredis](https://github.com/alicebob/miniredis), through the `mini`
  redis driver), memory disks and caches, and servers on free local ports.
- **Drivers that need a real service** (Kafka, NATS, MySQL, PostgreSQL,
  MongoDB, S3, GCS, Vault, AWS and GCP secret managers, Consul, etcd, OTLP
  collectors, syslog) are shown in examples that read the address of the
  service from an environment variable named in their header comment. Without
  it they print how to run them and exit successfully, so `task examples`
  never needs them.
- **Every example ends on its own**, within seconds: servers are started,
  called by the example itself, then shut down.
- **Configuration is given inline** as a `container.Bag` to `app.New`, so
  each example shows every field it relies on; the comments name the
  equivalent YAML. Real programs usually read it from files and environment
  variables, as the `config` examples show.

## Index

The index below lists the features; each feature folder has a README
describing its examples.

| Folder | Feature | Examples |
|---|---|---|
| [app](app) | application lifecycle, bundles and the container; the full application; writing your own feature with a factory and drivers | lifecycle, full, custom-bundle-with-driver |
| [container](container) | the `Bag` configuration tree and the `IBag` contract | bag, ibag |
| [config](config) | configuration values and defaults, sources, parsers, observers and reloads | values, files, env, dir, observers, rest, consul\*, etcd\* |
| [log](log) | logger, levels and channels, serializers, streams, context fields, `log/slog` bridge | console, serializers, files, context, slog, syslog, otlp |
| [clock](clock) | clock, pulse/recurring/cron triggers, scheduled jobs, dynamic rescheduling | clock, triggers, cron, scheduler, scheduler_dynamic |
| [pubsub](pubsub) | in-process publish/subscribe | basics, typed |
| [disk](disk) | disks (`afero.Fs`) and their factory | basics, factory, s3, gcs\* |
| [envelope](envelope) | response envelopes, pagination, RFC 9457 problems | responses, errors |
| [database](database) | gorm connections, the record store, transactions, replicas, retries, record events | sqlite, store, transactions, replicas, retry, events, postgres\*, mysql\* |
| [migration](migration) | Go and SQL file migrations, dependencies, migrating at boot | basics, files, dependencies, boot |
| [mongo](mongo) | MongoDB connections | lazy, crud\* |
| [redis](redis) | redis connections | mini, standard\* |
| [cache](cache) | cache adaptors, key generators, serializers, cache-aside loader, invalidation across instances | memory, redis, key_generators, serializers, loader, invalidating |
| [lock](lock) | distributed locks, fencing tokens, refresh, leader election | memory, redis, fencing, refresh, leader |
| [ratelimit](ratelimit) | token bucket rate limit stores | memory, throttle, redis, database |
| [broker](broker) | message brokers: redis pub/sub and streams, NATS, Kafka; broker processes | pubsub, streams, process, nats\*, kafka\* |
| [jobs](jobs) | background job queues: database and broker drivers, retries and dead jobs | database, retries, broker, drivers |
| [outbox](outbox) | transactional outbox relayed to a broker | database, migrations, retries |
| [rest](rest) | REST servers, endpoints, every middleware, OpenAPI, Server-Sent Events, HTTPS, graceful shutdown | hello, validation, servers, headers, etagcompress, log, recovery, jwt, apikey, authz, ratelimit, idempotency, limits, stack, openapi, sse, https, shutdown |
| [grpc](grpc) | gRPC servers, health and reflection, interceptors | server, interceptors |
| [watchdog](watchdog) | the kennel of long running processes, restarts, graceful drain | kennel, restart, shutdown |
| [health](health) | health checks and probes, endpoints, draining | registry, checks, endpoints, draining |
| [metrics](metrics) | Prometheus registry, REST middleware and endpoint, collectors | registry, endpoints, collectors |
| [tracing](tracing) | OpenTelemetry provider, REST, gorm and redis spans, log correlation | provider, logs, middleware, database, redis, otlphttp\* |
| [client](client) | HTTP client, retries, circuit breaker, telemetry | requests, retries, breaker, telemetry |
| [command](command) | command line commands, `help`, `migrate` | custom, migrate |
| [translator](translator) | translations, plurals, formatting | languages |
| [validator](validator) | struct validation, translated messages, envelope converters | structs, converters |
| [secrets](secrets) | secret stores and the secrets configuration source | stores, source, vault\*, aws\*, gcp\* |

\* needs a real service, whose address is read from the `FLAM_EXAMPLE_*`
environment variable named in the header comment of the example; without it
the example prints how to run it and exits successfully.
