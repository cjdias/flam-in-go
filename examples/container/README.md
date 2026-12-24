# container

`container.Bag` is the tree of loosely typed values flam uses for its
configuration: a `map[string]any` whose values are addressed by dot
separated paths such as `server.port`, read with typed getters taking a
default, and changed with `Set`, `Delete` and `Merge`. `flam.IBag` is its
interface, so that code reading settings does not depend on where they
come from: a literal bag, a section of the configuration, or a fake in a
test.

| Folder | What it shows | Needs |
|---|---|---|
| [bag](bag) | building a bag, paths, typed getters and defaults (no conversion), `Has` vs nil, `Set`/`Delete` and their errors (`ErrPathConflict`, `ErrInvalidPath`, `ErrNil`), `Merge` of dotted keys, `Clone`, `All`, data decoded by `encoding/json` | nothing |
| [ibag](ibag) | a component taking its settings as a `flam.IBag`, fed with a literal bag, a section of the configuration (`IConfig.Bag`) and a fake; how the configuration differs (copies, durations parsed from strings); merging over defaults | nothing |
