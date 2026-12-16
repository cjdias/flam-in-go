// Package full is the opt-in to every feature of flam: [New] returns the
// application of [github.com/cjdias/flam-in-go/pkg/flam/app.New], which
// registers the core bundles only, with the bundle of [NewBundle]
// registering the database, migration, mongo, redis, lock, ratelimit,
// cache, translator, validator, secrets, client, broker, jobs, outbox,
// scheduler, tracing, metrics, rest, grpc, health and watchdog features
// and their drivers, along with the slog bridge of the log feature, as
// listed by [NewBundle]. The command feature of
// [github.com/cjdias/flam-in-go/pkg/flam/command] is left out, as it reads
// the arguments of the program: register its bundles to run commands.
//
// It lives apart from the app package so that a program not importing it
// does not link the feature packages and their drivers, such as the sql
// drivers of the database dialects, miniredis, the clients of the brokers
// and of the secret stores, or the OTLP trace exporter: the Go linker
// drops the unused functions of an imported package, but keeps its init
// functions and what they reach, such as the sql drivers registering
// themselves. To link some of the features only, register their bundles
// on the application of app.New instead. It does not spare the libraries
// the contracts of the root package
// [github.com/cjdias/flam-in-go/pkg/flam] are written with, such as gorm,
// go-redis and the mongo driver: every program importing flam imports
// them, and so links their init functions and what they reach, whether it
// imports this package or not.
//
//	a := full.New(nil)
//	defer a.Close()
//	return a.Run()
package full
