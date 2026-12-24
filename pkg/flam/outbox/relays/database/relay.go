package database

import (
	"github.com/cjdias/flam-in-go/pkg/flam"
)

// relay is the [flam.IOutboxRelay] of the database driver, holding the
// process publishing the messages of its table.
type relay struct {
	id      string
	process *process
}

// compile time check that *relay implements IOutboxRelay
var _ flam.IOutboxRelay = (*relay)(nil)

func (r *relay) Id() string {
	return r.id
}

// Close stops the process of the relay. It returns nil, and calling it
// again is a no-op. The connection and the broker of the relay stay open,
// as their factories own them.
func (r *relay) Close() error {
	return r.process.Close()
}

func (r *relay) Process() flam.IWatchdogProcess {
	return r.process
}
