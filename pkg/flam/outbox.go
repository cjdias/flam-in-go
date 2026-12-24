package flam

import (
	"io"
)

// IOutboxRelay is a relay of the transactional outbox, publishing with a
// broker the messages its store holds, as its driver tells, by the
// process returned by Process.
//
// A relay is held by an [IOutboxRelayFactory], which closes it when
// removing it. Closing it stops its process. A relay is safe for
// concurrent use.
type IOutboxRelay interface {
	io.Closer
	IResource

	// Process returns the process publishing the messages of the relay,
	// provided in the
	// [github.com/cjdias/flam-in-go/pkg/flam/watchdog.ProcessGroup]
	// group so that the kennel runs it, the same on every call.
	Process() IWatchdogProcess
}

// IOutboxRelayCreator creates the outbox relays of a driver, for the
// [IOutboxRelayFactory].
type IOutboxRelayCreator = IResourceCreator[IOutboxRelay]

// IOutboxRelayFactory creates and holds the outbox relays, one per id.
type IOutboxRelayFactory = IFactory[IOutboxRelay]
