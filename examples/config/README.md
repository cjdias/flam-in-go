# config examples

The configuration of a flam application is a tree of values addressed by
dotted paths, such as `server.port`, shared by every bundle as the
`flam.IConfig` of the container. It merges layers, from the lowest to the
highest: the defaults (the values given to `app.New`, then those of the
bundles), the sources, ordered by priority (files, directories, the
environment, REST endpoints, Consul, etcd), and the values stored with
`Set`. The sources configured at `flam.config.sources` are added when the
application boots, and reloaded at the period of
`flam.config.reloader.period`; observers are called when the value of a
path changes.

| Folder | What it shows | Needs |
|---|---|---|
| [values](values) | inline values and bundle defaults, typed getters and their defaults, `Has`, `Duration` parsing, `Set`, `Populate`/`PopulatePath`, errors | nothing |
| [files](files) | YAML and JSON file sources, parser by extension or named, priorities, `Set` over the sources, `reload: false`, a file on the memory disk, `RemoveSource` | a temporary directory |
| [env](env) | environment source: mappings, dotenv files, value conversion, process environment over dotenv, priority over a file | a temporary directory |
| [dir](dir) | directory source: layered files in name order, recursion, skipped hidden and unknown files | a temporary directory |
| [observers](observers) | observers on `Set`, on a custom source added and removed, and on a file reloaded by the reloader | a temporary directory |
| [rest](rest) | REST source: headers, response path, timestamp path deciding the reloads, failing status | a local httptest server |
| [consul](consul) | Consul source: a JSON document key and a recursive tree of keys | a Consul agent, `FLAM_EXAMPLE_CONSUL_ADDR` |
| [etcd](etcd) | etcd source: a YAML document key and a recursive tree of keys | an etcd server, `FLAM_EXAMPLE_ETCD_ENDPOINTS` |
