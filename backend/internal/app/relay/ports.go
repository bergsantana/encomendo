package relay

import (
	"context"
	"encoding/json"
	"time"
)

// Event is one outbox row as the relay reads it.
type Event struct {
	ID      int64
	Name    string
	Payload json.RawMessage
	// Attempts counts the hand-overs started, the claimed one included: the
	// claim counts it, so an event that kills the worker still runs out.
	Attempts int
}

// Store reads and marks the outbox of the scope's store. Every method runs
// inside TxManager.WithinTx in a store's system scope, and refuses any
// other scope with an error matching shared.ErrForbidden.
type Store interface {
	// ClaimDue returns up to limit of the store's events that are neither
	// published nor failed and are due by now (no retry time, or one not
	// after now), oldest first, and leases them: their retry time moves to
	// leaseUntil, so no other worker claims them meanwhile, and a worker
	// that dies before marking them leaves them due again once the lease
	// ends. Each claimed event's attempts grow by one, and the events come
	// back with the new count. Rows another transaction holds are skipped,
	// not waited for.
	ClaimDue(ctx context.Context, now time.Time, limit int, leaseUntil time.Time) ([]Event, error)
	// MarkPublished records that the event was handed over at at.
	MarkPublished(ctx context.Context, id int64, at time.Time) error
	// MarkRetry records a failed hand-over: the attempts so far, when to try
	// again, and the failure's kind (at most 500 characters, no payload).
	MarkRetry(ctx context.Context, id int64, attempts int, next time.Time, lastError string) error
	// MarkFailed records that the event gave up at at after attempts.
	MarkFailed(ctx context.Context, id int64, attempts int, at time.Time, lastError string) error
	// Purge deletes the store's events published before before, and
	// returns how many.
	Purge(ctx context.Context, before time.Time) (int64, error)
}

// Handler hands one event's payload to the context that reads it. A nil
// error marks the event published; any error, a panic or running past
// HandlerTimeout retries it. It runs in the store's system scope and
// outside any transaction: it opens its own, so no row lock or pooled
// connection is held while it sends mail.
type Handler func(ctx context.Context, payload json.RawMessage) error
