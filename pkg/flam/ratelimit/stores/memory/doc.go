// Package memory is the in-process rate limit store driver, for the tests
// and the applications running a single instance: each store holds its
// buckets in a map of the process, lost when it exits, and not shared with
// the other stores, nor with the other instances of the application, each
// limiting its clients on its own.
//
// The memory is bounded: a bucket full again is dropped, which loses
// nothing as a missing bucket is a full one, the least recently taken
// buckets being checked first, and the least recently taken bucket is
// dropped when [ConfigFieldMaxKeys] buckets are held, which its key may
// then see as a refill. The time is read from the
// [github.com/cjdias/flam-in-go/pkg/flam.IClock] of the container, no
// goroutine running in the background.
package memory
