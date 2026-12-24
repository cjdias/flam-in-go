# jobs examples

The jobs feature provides the job queue factory: the application enqueues
jobs by kind, with a JSON payload, and provides one handler per kind in
the `jobs.HandlerGroup` container group; the worker of each queue, a
process of the kennel, runs them, retrying the failed ones after a backoff
until they run out of attempts. Each queue names its driver: `database`
stores the jobs in a table, with delays, deduplication keys, transactional
enqueuing and dead jobs kept for inspection, while `broker` carries them as
the messages of a broker, refusing the options it cannot honour.

| Folder | What it shows | Needs |
|---|---|---|
| [database](database) | database queue on SQLite: handlers, Enqueue, the worker as a kennel process, WithMaxAttempts, WithKey deduplication, WithDelay, WithTx with Notify and a rolled back transaction, the job table | nothing |
| [retries](retries) | retries with a doubling backoff, dead jobs out of attempts, panicking handlers, unknown kinds, inspecting and deleting the dead jobs | nothing |
| [broker](broker) | broker queue over redis Streams on a mini connection: ErrBroadcast for a Pub/Sub broker, ErrUnsupportedOption for WithDelay, WithRunAt and WithKey, retries, the dead topic, running the worker without the kennel | nothing |
| [drivers](drivers) | a database queue and a broker queue in one application, served by the same handler, defaults per driver, the job table created by `NewMigration` at boot, a wakeup broker for the database queue | nothing |

Run them from the root of the repository:

```
go run ./examples/jobs/database
go run ./examples/jobs/retries
go run ./examples/jobs/broker
go run ./examples/jobs/drivers
```
