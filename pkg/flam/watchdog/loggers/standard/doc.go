// Package standard is the watchdog logger adaptor driver writing the
// lifecycle of the processes to the
// [github.com/cjdias/flam-in-go/pkg/flam.ILogger] of the container: each
// report is an entry signaled on the channel of the adaptor, at the level
// of its kind, a start, an error or a done, with the process id and, for
// an error, the error in its context, at [ContextFieldProcess] and
// [ContextFieldError], and, for a panic, its value and stack, at
// [ContextFieldPanic] and [ContextFieldStack]. As the log streams keep
// only the entries of the channels they list, list the channel of the
// adaptor, "flam.watchdog" unless set at [ConfigFieldChannel], or "*", in
// the channels of the streams that are to write the reports.
package standard
