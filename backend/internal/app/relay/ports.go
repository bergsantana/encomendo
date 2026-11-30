package relay

import (
	"context"
	"encoding/json"
	"time"
)

// Event is one outbox row as the relay reads it.
type Event struct {
	ID       int64
	Name     string
	Payload  json.RawMessage
	Attempts int // failed hand-overs so far
}

// Store reads and marks the outbox of the scope's store. Every method runs
// inside TxManager.WithinTx in a store's system scope, and refuses any
// other scope with an error matching shared.ErrForbidden.
type Store interface {
	// ClaimDue locks and returns up to limit of the store's events that are
	// neither published nor failed and are due by now (no retry time, or
	// one not after now), oldest first. Rows another transaction holds are
	// skipped, not waited for.
	ClaimDue(ctx context.Context, now time.Time, limit int) ([]Event, error)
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
// error marks the event published; any error retries it. It runs in the
// store's system scope, inside the batch's transaction: a transaction it
// opens nests there and rolls back alone on failure.
type Handler func(ctx context.Context, payload json.RawMessage) error
