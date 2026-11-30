package relay

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	appshared "github.com/bergsantana/encomendo/backend/internal/app/shared"
	"github.com/bergsantana/encomendo/backend/internal/app/shared/authz"
)

// The relay's limits (ADR 0034).
const (
	// BatchSize is how many events one claim leases. It is small, because
	// the Lease must outlast the whole batch's hand-overs.
	BatchSize = 10
	// MaxBatches is how many batches one store drains per round, so a busy
	// store never starves the others. A batch with a failed hand-over also
	// ends the store's round: a mail server that is down costs each round
	// one batch per store, not MaxBatches.
	MaxBatches = 25
	// MaxAttempts is how many failed hand-overs mark an event failed.
	MaxAttempts = 10
	// FirstBackoff is the wait after the first failure; it doubles after
	// each one, up to MaxBackoff.
	FirstBackoff = time.Minute
	MaxBackoff   = time.Hour
	// Retention is how long a published event is kept.
	Retention = 30 * 24 * time.Hour
	// HandlerTimeout bounds one hand-over (the SMTP adapter honours the
	// deadline), and MarkTimeout one mark.
	HandlerTimeout = time.Minute
	MarkTimeout    = 10 * time.Second
	// Lease is how long a claimed event stays out of other workers' reach:
	// longer than a whole batch's hand-overs and marks in the worst case,
	// so no second worker claims an event the first is still handing over,
	// and a worker that dies mid-batch hands its events back once it ends.
	Lease = BatchSize*(HandlerTimeout+MarkTimeout) + 5*time.Minute
)

// errHandlerPanicked is what a panicking handler counts as: an ordinary
// failure, retried and in time given up. The panic value is never kept: it
// could hold an event's data.
var errHandlerPanicked = errors.New("relay: the handler panicked")

// failedText is what the outbox keeps about a failure: never the error's
// text, which could carry a payload value or an address.
const failedText = "the handler failed"

// Service drains a store's outbox to its handlers.
type Service struct {
	store    Store
	tx       appshared.TxManager
	clock    appshared.Clock
	handlers map[string]Handler
}

// NewService returns a relay over store with handlers keyed by event name.
// Every dependency is required.
func NewService(store Store, tx appshared.TxManager, clock appshared.Clock, handlers map[string]Handler) (*Service, error) {
	switch {
	case store == nil:
		return nil, errors.New("relay: Store is required")
	case tx == nil:
		return nil, errors.New("relay: TxManager is required")
	case clock == nil:
		return nil, errors.New("relay: Clock is required")
	}
	for name, h := range handlers {
		if name == "" || h == nil {
			return nil, errors.New("relay: every handler needs an event name and a function")
		}
	}
	return &Service{store: store, tx: tx, clock: clock, handlers: handlers}, nil
}

// Drained is what one Drain did.
type Drained struct {
	Published int // handed over
	Skipped   int // no handler: marked published unread
	Retried   int
	Failed    int // gave up after MaxAttempts
	// Errors are the handlers' errors, for the worker's log.
	Errors []HandlerError
}

// HandlerError is one failed hand-over.
type HandlerError struct {
	Event int64
	Name  string
	Err   error
}

// Drain hands the scope's due events to their handlers, in batches of
// BatchSize, at most MaxBatches a call. It runs in a store's system scope
// only (authz.RequireSystem). Each batch is claimed with a Lease in a short
// transaction; each handler then runs on its own, outside any transaction,
// within HandlerTimeout, and each event is marked in a transaction of its
// own, so a slow mail server holds no lock and a later failure never sends
// an earlier event again. A handler's failure or panic is recorded on its
// event and returned in Drained, never as Drain's error; Drain fails only
// when the outbox itself cannot be read or marked, and the leased events
// are then handed over again after the lease.
func (s *Service) Drain(ctx context.Context) (Drained, error) {
	if _, err := authz.RequireSystem(ctx); err != nil {
		return Drained{}, err
	}
	var d Drained
	for range MaxBatches {
		events, err := s.claim(ctx)
		if err != nil {
			return d, err
		}
		for _, e := range events {
			if err := ctx.Err(); err != nil {
				return d, err // shutting down: the rest come back after the lease
			}
			if err := s.handOver(ctx, e, &d); err != nil {
				return d, err
			}
		}
		// The whole batch is handed over even after a failure: its events
		// are leased, and would wait out the lease otherwise.
		if len(events) < BatchSize || len(d.Errors) > 0 {
			return d, nil
		}
	}
	return d, nil
}

// claim leases one batch of the scope's due events.
func (s *Service) claim(ctx context.Context) ([]Event, error) {
	var events []Event
	err := s.tx.WithinTx(ctx, func(ctx context.Context) error {
		now := s.clock.Now()
		var err error
		events, err = s.store.ClaimDue(ctx, now, BatchSize, now.Add(Lease))
		return err
	})
	return events, err
}

// handOver runs e's handler, then marks the event in a transaction of its
// own.
func (s *Service) handOver(ctx context.Context, e Event, d *Drained) error {
	if e.Attempts > MaxAttempts {
		// Its earlier attempts were never marked: each one ended the worker
		// before it could. It is given up unrun, so it cannot crash-loop.
		d.Failed++
		return s.mark(ctx, func(ctx context.Context, now time.Time) error {
			return s.store.MarkFailed(ctx, e.ID, e.Attempts, now, failedText)
		})
	}
	h, ok := s.handlers[e.Name]
	if !ok {
		d.Skipped++
		return s.mark(ctx, func(ctx context.Context, now time.Time) error { return s.store.MarkPublished(ctx, e.ID, now) })
	}
	if err := run(ctx, h, e.Payload); err != nil {
		return s.failed(ctx, e, err, d)
	}
	d.Published++
	return s.mark(ctx, func(ctx context.Context, now time.Time) error { return s.store.MarkPublished(ctx, e.ID, now) })
}

// failed records a failed hand-over: a retry with backoff, or a failed
// event after MaxAttempts.
func (s *Service) failed(ctx context.Context, e Event, err error, d *Drained) error {
	d.Errors = append(d.Errors, HandlerError{Event: e.ID, Name: e.Name, Err: err})
	attempts := e.Attempts // the claim counted this one
	if attempts >= MaxAttempts {
		d.Failed++
		return s.mark(ctx, func(ctx context.Context, now time.Time) error {
			return s.store.MarkFailed(ctx, e.ID, attempts, now, failedText)
		})
	}
	d.Retried++
	return s.mark(ctx, func(ctx context.Context, now time.Time) error {
		return s.store.MarkRetry(ctx, e.ID, attempts, now.Add(Backoff(attempts)), failedText)
	})
}

// mark runs one mark in its own short transaction, at the clock's now. It
// outlives ctx's cancellation, within MarkTimeout: at shutdown, an email
// that went out is still marked, and not sent again after the lease.
func (s *Service) mark(ctx context.Context, fn func(ctx context.Context, now time.Time) error) error {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), MarkTimeout)
	defer cancel()
	return s.tx.WithinTx(ctx, func(ctx context.Context) error { return fn(ctx, s.clock.Now()) })
}

// run calls h within HandlerTimeout and turns a panic into
// errHandlerPanicked, so one bad event never stops the rest of the outbox.
func run(ctx context.Context, h Handler, payload json.RawMessage) (err error) {
	ctx, cancel := context.WithTimeout(ctx, HandlerTimeout)
	defer cancel()
	defer func() {
		if recover() != nil {
			err = errHandlerPanicked
		}
	}()
	return h(ctx, payload)
}

// Backoff is the wait after the attempts-th failure: FirstBackoff, doubled
// for each failure before it, at most MaxBackoff.
func Backoff(attempts int) time.Duration {
	wait := FirstBackoff
	for i := 1; i < attempts && wait < MaxBackoff; i++ {
		wait *= 2
	}
	return min(wait, MaxBackoff)
}

// Purge deletes the scope's events published more than Retention ago. It
// runs in a store's system scope only.
func (s *Service) Purge(ctx context.Context) (int64, error) {
	if _, err := authz.RequireSystem(ctx); err != nil {
		return 0, err
	}
	var n int64
	err := s.tx.WithinTx(ctx, func(ctx context.Context) error {
		var err error
		n, err = s.store.Purge(ctx, s.clock.Now().Add(-Retention))
		return err
	})
	return n, err
}
