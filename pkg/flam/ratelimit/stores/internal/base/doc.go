// Package base holds what the rate limit store drivers share: the
// [Bucket] form of a limit, applying the generic cell rate algorithm, and
// the store of [NewStore], validating the takes and wrapping the errors of
// the [Backend] of a driver.
package base
