// Package base holds what the outbox relay drivers share: the validation
// and encoding of the messages added, of [Prepare] and [Encode], the
// broker of a relay, of [Broker], the publication of a message, of
// [Publish], and the errors wrapping the sentinels of
// [github.com/cjdias/flam-in-go/pkg/flam/outbox].
package base
