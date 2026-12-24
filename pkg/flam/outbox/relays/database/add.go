package database

import (
	"gorm.io/gorm"

	"github.com/cjdias/flam-in-go/pkg/flam/outbox/relays/internal/base"
)

// Add stores the message of the topic, payload and headers, which may be
// nil, in the [Table] table with the transaction, so that the message is
// published by a relay only once the transaction commits, and never when
// it rolls back. The message takes its id, which orders the messages of
// its topic, when stored rather than when the transaction commits, so that
// the messages of transactions overlapping in time may be published in
// another order than they were added in. It fails with the error wrapping
// [github.com/cjdias/flam-in-go/pkg/flam/outbox.ErrNilTx] when the
// transaction is nil,
// [github.com/cjdias/flam-in-go/pkg/flam/outbox.ErrInvalidTopic], holding
// the topic, when the topic is empty, or
// [github.com/cjdias/flam-in-go/pkg/flam/outbox.ErrAdd], holding the
// topic, when the message cannot be stored, as when the table does not
// exist.
func Add(
	tx *gorm.DB,
	topic string,
	payload []byte,
	headers map[string]string,
) error {
	payload, encoded, perr := base.Prepare(tx == nil, topic, payload, headers)
	if perr != nil {
		return perr
	}
	row := Row{Topic: topic, Payload: payload, Headers: encoded}
	if err := tx.Create(&row).Error; err != nil {
		return base.NewErrAdd(base.AddMessage, topic, err)
	}
	return nil
}

// AddJSON stores the message of the JSON encoding of the value, as [Add]
// does, failing with the error wrapping
// [github.com/cjdias/flam-in-go/pkg/flam/outbox.ErrEncode], holding the
// topic, when the value cannot be encoded, or the error of Add.
func AddJSON(
	tx *gorm.DB,
	topic string,
	value any,
	headers map[string]string,
) error {
	payload, err := base.Encode(topic, value)
	if err != nil {
		return err
	}
	return Add(tx, topic, payload, headers)
}
