package database

import (
	"gorm.io/gorm"
	"gorm.io/plugin/dbresolver"

	"github.com/cjdias/flam-in-go/pkg/flam"
)

// openedDialector is the gorm dialector of a replica or an extra source,
// recording the gorm database it opens the pool of, for the connection to
// close it.
type openedDialector struct {
	gorm.Dialector

	pools *[]*gorm.DB
}

func (d *openedDialector) Initialize(
	db *gorm.DB,
) error {
	*d.pools = append(*d.pools, db)
	return d.Dialector.Initialize(db)
}

// pooledDialector is the gorm dialector of the dialect of a connection
// among its sources, giving the pool the connection already opened rather
// than opening another.
type pooledDialector struct {
	gorm.Dialector

	pool gorm.ConnPool
}

func (d *pooledDialector) Initialize(
	db *gorm.DB,
) error {
	db.ConnPool = d.pool
	return nil
}

// connectionCreatorOpened returns the gorm dialectors of the dialects,
// recording in pools the gorm databases they open.
func connectionCreatorOpened(
	dialects []flam.IDatabaseDialect,
	pools *[]*gorm.DB,
) []gorm.Dialector {
	dialectors := make([]gorm.Dialector, 0, len(dialects))
	for _, dialect := range dialects {
		dialectors = append(dialectors, &openedDialector{Dialector: dialect.Gorm(), pools: pools})
	}
	return dialectors
}

// connectionCreatorPolicy returns the dbresolver policy of the name, a
// valid one. The round robin one is the strict one, safe for concurrent
// use.
func connectionCreatorPolicy(
	name string,
) dbresolver.Policy {
	if name == PolicyRoundRobin {
		return dbresolver.StrictRoundRobinPolicy()
	}
	return dbresolver.RandomPolicy{}
}

// resolverCallback is the name of the callbacks of the dbresolver plugin.
const resolverCallback = "gorm:db_resolver"

// resolvedKey is the setting of a statement holding the pool its resolver
// callback chose.
const resolvedKey = "flam:database:resolved"

// connectionCreatorResolveOnce wraps the callbacks of the dbresolver
// plugin so that a statement is resolved once: the dbresolver.Write and
// dbresolver.Read clauses resolve the statement as they are added, and the
// callbacks of the statement would resolve it again, which, with the
// round robin policy, moves its counter twice per statement, choosing the
// same pool each time. A statement already resolved to its pool keeps it.
func connectionCreatorResolveOnce(
	db *gorm.DB,
) {
	// the replacements are registered before every other callback, as
	// the callbacks they replace, as gorm runs, among the callbacks of a
	// name, the last registered of those sorted last
	callbacks := db.Callback()
	type processor interface {
		Get(name string) func(*gorm.DB)
	}
	type replacer interface {
		Replace(name string, fn func(*gorm.DB)) error
	}
	for _, p := range []struct {
		processor processor
		replacer  replacer
	}{
		{callbacks.Create(), callbacks.Create().Before("*")},
		{callbacks.Query(), callbacks.Query().Before("*")},
		{callbacks.Update(), callbacks.Update().Before("*")},
		{callbacks.Delete(), callbacks.Delete().Before("*")},
		{callbacks.Row(), callbacks.Row().Before("*")},
		{callbacks.Raw(), callbacks.Raw().Before("*")},
	} {
		_ = p.replacer.Replace(resolverCallback, resolveOnce(p.processor.Get(resolverCallback))) // registered by the plugin
	}
}

// resolveOnce returns the callback calling resolve, unless the statement
// was resolved to its current pool already, recording the pool chosen.
func resolveOnce(
	resolve func(*gorm.DB),
) func(*gorm.DB) {
	return func(db *gorm.DB) {
		stmt := db.Statement
		if pool, ok := stmt.Settings.Load(resolvedKey); ok && pool == stmt.ConnPool {
			return
		}
		resolve(db)
		stmt.Settings.Store(resolvedKey, stmt.ConnPool)
	}
}
