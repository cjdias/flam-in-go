package broker

import (
	"encoding/json"
	"time"

	"github.com/cjdias/flam-in-go/pkg/flam"
)

// envelope is the JSON message of a job.
type envelope struct {
	// Id is the id of the job, kept by its retries.
	Id string `json:"id"`

	// Kind is the kind of the job.
	Kind string `json:"kind"`

	// Payload is the JSON encoding of the payload of the job.
	Payload json.RawMessage `json:"payload"`

	// Attempt is the number of the attempt the message is for, from 1.
	Attempt int `json:"attempt"`

	// MaxAttempts is the number of attempts the job is allowed.
	MaxAttempts int `json:"max_attempts"`

	// EnqueuedAt is the time the job was enqueued at.
	EnqueuedAt time.Time `json:"enqueued_at"`

	// LastError is the error of the last failed attempt, or "".
	LastError string `json:"last_error,omitempty"`
}

// job is the [flam.IJob] of an envelope received by a worker.
type job struct {
	queue string
	env   envelope
}

// compile time check that *job implements IJob
var _ flam.IJob = (*job)(nil)

func (j *job) Id() string {
	return j.env.Id
}

func (j *job) Queue() string {
	return j.queue
}

func (j *job) Kind() string {
	return j.env.Kind
}

// Key returns "", as the queues refuse the deduplication keys.
func (j *job) Key() string {
	return ""
}

func (j *job) Payload() []byte {
	return j.env.Payload
}

func (j *job) Decode(
	target any,
) error {
	return json.Unmarshal(j.env.Payload, target)
}

func (j *job) Attempt() int {
	return j.env.Attempt
}

func (j *job) MaxAttempts() int {
	return j.env.MaxAttempts
}

func (j *job) EnqueuedAt() time.Time {
	return j.env.EnqueuedAt
}

// encode returns the JSON encoding of the envelope, which cannot fail, as
// its payload is the valid JSON encoding made by Enqueue.
func (e envelope) encode() []byte {
	encoded, _ := json.Marshal(e)
	return encoded
}
