# mongo examples

The mongo feature provides the factory of the MongoDB connections of an
application, created from the configuration at `flam.mongo.connections`:
a connection is a client of the official
[MongoDB driver](https://github.com/mongodb/mongo-go-driver) along with
its default database. A connection reaches its deployment in the
background, failing its operations rather than its creation when the
deployment cannot be reached, unless it asks to be pinged when created.

| Folder | What it shows | Needs |
|---|---|---|
| [lazy](lazy) | connections created without their deployment, Ping and the server selection timeout, a connection pinging at creation, an invalid field | nothing |
| [crud](crud) | a connection to a real deployment, its default database, inserting, finding, updating and deleting documents with the driver | `FLAM_EXAMPLE_MONGO_URI` (such as `mongodb://127.0.0.1:27017`) |
