// Package base holds what the job queue drivers share: the validation and
// encoding of the jobs enqueued, of [Prepare], the handlers of a queue by
// kind, of [HandlersByKind], the call of the handler of a job, of
// [Handle], and the errors wrapping the sentinels of
// [github.com/cjdias/flam-in-go/pkg/flam/jobs].
package base
