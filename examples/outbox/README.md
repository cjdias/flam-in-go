# outbox examples

The outbox feature is the transactional outbox: a message is stored with
the transaction changing the data of the application, so that it is
published if, and only if, the transaction commits, and the relays, each a
process of the kennel, publish the stored messages with a broker, at least
once, in order per topic. The `database` relay driver stores the messages
in a table, added with `database.Add` and `database.AddJSON`.

| Folder | What it shows | Needs |
|---|---|---|
| [database](database) | database relay on SQLite publishing to a redis Streams broker: AddJSON with headers in a transaction, a rolled back transaction publishing nothing, order per topic, Add with raw bytes, ErrInvalidTopic, the sent messages in the table | nothing |
| [migrations](migrations) | the outbox table created by `NewMigration` at boot with `migrate: false`, messages added before any relay runs, defaults per driver, a relay deleting what it published | nothing |
| [retries](retries) | a broker refusing messages: retries with a doubling backoff, a failing message holding back its topic while the others go on, attempts and last error in the table | nothing |

Run them from the root of the repository:

```
go run ./examples/outbox/database
go run ./examples/outbox/migrations
go run ./examples/outbox/retries
```
