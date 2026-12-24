# database examples

The database feature provides the factories of the gorm configurations,
dialects and connections of an application, created from the
configuration at `flam.database`: a connection opens a dialect, the
location and driver of a database (SQLite, MySQL or PostgreSQL), with a
gorm configuration, and may add read replicas and write sources. On top of
the connections, `database.NewStore` runs the units of work of the
application, a transaction travelling in the context, and the record
helpers (`Find`, `Get`, `Create`, `Update`, `Remove`...) read and write
records with `database.Request` queries.

| Folder | What it shows | Needs |
|---|---|---|
| [sqlite](sqlite) | SQLite dialects and parameters, gorm configurations (a statement logger), connections, gorm CRUD, the factory errors | nothing |
| [store](store) | stores and record helpers: requests with filters, sorts, pages, relations and text search, Exists, Update, soft delete, Recover, RemoveWhere, nullable fields | nothing |
| [transactions](transactions) | store transactions joined through the context, savepoints of nested transactions, rollbacks, DetachContext, snapshots, plain gorm transactions | nothing |
| [replicas](replicas) | read replicas and write sources with the dbresolver plugin, the round robin policy, reading one's own writes, transactions on the primary | nothing |
| [retry](retry) | database.Retry on real SQLite contention, IsTransient, exhausted attempts, custom classification, cancellation, connect retries of a connection | nothing |
| [events](events) | the events of the records embedding flam.Record, published on each gorm hook through a pub/sub, custom channel prefixes, failing hooks | nothing |
| [postgres](postgres) | the PostgreSQL dialect from a server address, connect retries, a store, a retried transaction and a snapshot | `FLAM_EXAMPLE_POSTGRES_URL` (such as `postgres://postgres:secret@127.0.0.1:5432/flam?sslmode=disable`) |
| [mysql](mysql) | the MySQL dialect from a server address, its parameters, connect retries, a store, a retried transaction and a snapshot | `FLAM_EXAMPLE_MYSQL_URL` (such as `mysql://root:secret@127.0.0.1:3306/flam`) |
