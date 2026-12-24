# app examples

Programs showing the application of flam: its lifecycle, the bundles
registering the features in the dependency injection container, the full
application registering every feature, and how to write a feature of your
own the way flam writes its features.

None needs an external service.

| Example | Shows |
|---|---|
| [lifecycle](lifecycle) | creating an application, registering a bundle, providing and invoking values through the container, booting, running and closing it, in the order flam calls the bundles |
| [full](full) | `full.New` and the bundles it registers, then a SQLite database, a translator, a validator, the slog bridge and a process of the kennel used together, with configuration only |
| [custom-bundle-with-driver](custom-bundle-with-driver) | a feature of your own: its contract, a feature bundle providing a factory of resources built from the configuration, driver bundles providing their creators in a container group and their defaults, the `driver` field choosing the creator, a bundle registering the drivers, and the boot failing on an unknown driver |

Run them from the root of the repository:

```
go run ./examples/app/lifecycle
go run ./examples/app/full
go run ./examples/app/custom-bundle-with-driver
```
