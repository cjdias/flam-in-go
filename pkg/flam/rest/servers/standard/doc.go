// Package standard is the REST server driver serving HTTP, or HTTPS when
// given a certificate, with the [net/http] server: each server listens on
// its address when run by the kennel, serving the endpoints of its group
// through its middlewares, and reporting its lifecycle to its logger
// adaptor, until the kennel closes it, letting the requests under way end
// within its shutdown timeout. The shutdown first cancels the shutdown
// context the requests hold, read by
// [github.com/cjdias/flam-in-go/pkg/flam/rest.ShutdownOf], ending the
// long lived responses, such as the event streams of
// [github.com/cjdias/flam-in-go/pkg/flam/rest.NewEventStream], so that
// they do not hold it until its timeout.
package standard
