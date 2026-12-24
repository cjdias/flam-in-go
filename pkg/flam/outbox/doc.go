// Package outbox is the transactional outbox feature: a message is stored
// with the transaction of the caller, so that it is published if, and
// only if, the changes of the transaction commit, and the relays publish
// the stored messages with a broker of
// [github.com/cjdias/flam-in-go/pkg/flam/broker].
//
// The bundle returned from [NewBundle] provides the
// [github.com/cjdias/flam-in-go/pkg/flam.IOutboxRelayFactory] of an
// application, which creates the relays described by the configuration at
// [RelayConfigPath], and the processes of the relays, run by the kennel of
// [github.com/cjdias/flam-in-go/pkg/flam/watchdog]:
//
//	flam:
//	  outbox:
//	    relays:
//	      main: {driver: flam.outbox.relays.driver.database, connection: main, broker: events, batch: 50}
//
// The relay drivers are the sub packages of
// [github.com/cjdias/flam-in-go/pkg/flam/outbox/relays], each with the
// Add functions storing the messages in its store with the transaction of
// the caller: database, storing them in a table of a database connection,
// with a gorm transaction:
//
//	err := connection.Transaction(func(tx *gorm.DB) error {
//		if err := tx.Create(&order).Error; err != nil {
//			return err
//		}
//		return database.AddJSON(tx, "orders.created", order, nil)
//	})
//
// The delivery is at least once, the consumers having to be idempotent,
// such as by the id of the message, and the messages of a topic are
// published in the order they were added in, as the drivers tell. The
// failures of the relays are logged on [LogChannel] when the container
// provides a [github.com/cjdias/flam-in-go/pkg/flam.ILogger].
package outbox
