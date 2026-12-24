// Package database is the outbox relay driver of the databases: [Add] and
// [AddJSON] store a message in the [Table] table with the gorm transaction
// of the caller, and its relays publish the messages of the table of a
// connection of the
// [github.com/cjdias/flam-in-go/pkg/flam.IDatabaseConnectionFactory],
// named by its id in their connection field, or its default, with a
// broker of the [github.com/cjdias/flam-in-go/pkg/flam.IBrokerFactory],
// named by its id in their broker field, or its default:
//
//	flam:
//	  outbox:
//	    relays:
//	      main: {driver: flam.outbox.relays.driver.database, connection: main, broker: events, batch: 50}
//
//	err := connection.Transaction(func(tx *gorm.DB) error {
//		if err := tx.Create(&order).Error; err != nil {
//			return err
//		}
//		return database.AddJSON(tx, "orders.created", order, nil)
//	})
//
// Each relay is a process of the kennel of
// [github.com/cjdias/flam-in-go/pkg/flam/watchdog], under the id "outbox-"
// followed by the relay id, unless set at [ConfigFieldProcess]. While it
// runs, it claims a batch of up to [ConfigFieldBatch] unsent messages, in
// id order, setting a claim token of the batch and a lease of
// [ConfigFieldLease] on them with a single conditional update, which
// leaves out the messages another relay claimed first, publishes them in
// that order, then marks them sent, or deletes them when
// [ConfigFieldDelete] is set. It claims the next batch at once
// when the batch was full and at least one of its messages was published,
// and polls every [ConfigFieldPoll] otherwise, so that a database or a
// broker that keeps failing is not queried again at once.
// The sent messages are deleted once [ConfigFieldRetention] elapsed, every
// [ConfigFieldCleanup]. When the relay stops, it completes the batch under
// way for [ConfigFieldStopTimeout] at most, after which the publish under
// way is cancelled and the messages of the batch left unpublished are
// released, for a relay to claim them at once.
//
// The delivery is at least once: a relay crashing after the broker
// accepted a message, but before marking it sent, leaves it claimed until
// its lease expires, after which a relay publishes it again, so that the
// consumers must be idempotent, such as by the id of the message. A
// message the broker refuses is published again after a backoff of
// [ConfigFieldBackoff], doubled at each attempt up to
// [ConfigFieldMaxBackoff], forever, its last error kept in the table.
//
// The messages of a topic are published in id order, as a message is not
// claimed while an earlier message of its topic is unsent and claimed by a
// relay, or waiting for its retry. The ids are assigned when the messages
// are added, not when their transactions commit, so that the id order is
// the order the messages were added in for the messages whose transactions
// do not overlap: of two transactions adding messages of a topic at once,
// the one committing last may hold the smaller ids, which a relay may find
// only once it published the others. A message failing holds the later
// messages of its topic back, while the other topics go on. This order holds across the relays sharing the table, as
// long as the leases do not expire while their relays run, but the
// broker, and the redeliveries of the at least once delivery, may change
// it further, as its driver documents. Several relays of the table only
// add availability.
//
// The table is created or updated by the relays when created, with gorm
// AutoMigrate, unless [ConfigFieldMigrate] is false, in which case the
// application creates it, with [Migrate] or the migration of
// [NewMigration], as it must when it adds messages without running a
// relay. Closing a relay leaves its connection and its broker open, as
// their factories own them. The failures of the relays are logged on
// [github.com/cjdias/flam-in-go/pkg/flam/outbox.LogChannel] when the
// container provides a [github.com/cjdias/flam-in-go/pkg/flam.ILogger].
package database
