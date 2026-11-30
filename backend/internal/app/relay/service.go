package relay

import (
	"context"
	"errors"
	"time"

	appshared "github.com/bergsantana/encomendo/backend/internal/app/shared"
	"github.com/bergsantana/encomendo/backend/internal/app/shared/authz"
)

// The relay's limits (ADR 0034).
const (
	// BatchSize is how many events one transaction claims.
	BatchSize = 50
	// MaxBatches is how many batches one store drains per round, so a busy
	// store never starves the others.
	MaxBatches = 5
	// MaxAttempts is how many failed hand-overs mark an event failed.
	MaxAttempts = 10
	// FirstBackoff is the wait after the first failure; it doubles after
	// each one, up to MaxBackoff.
	FirstBackoff = time.Minute
	MaxBackoff   = time.Hour
	// Retention is how long a published event is kept.
	Retention = 30 * 24 * time.Hour
)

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
// only (authz.RequireSystem). A handler's failure is recorded on its event
// and returned in Drained, never as Drain's error; Drain fails only when
// the outbox itself cannot be read or marked, and then that batch rolls
// back whole, to be handed over again.
func (s *Service) Drain(ctx context.Context) (Drained, error) {
	if _, err := authz.RequireSystem(ctx); err != nil {
		return Drained{}, err
	}
	var d Drained
	for range MaxBatches {
		claimed, err := s.batch(ctx, &d)
		if err != nil || claimed < BatchSize {
			return d, err
		}
	}
	return d, nil
}

// batch claims one batch and hands each event over, in one transaction.
func (s *Service) batch(ctx context.Context, d *Drained) (int, error) {
	var claimed int
	var tally Drained
	err := s.tx.WithinTx(ctx, func(ctx context.Context) error {
		now := s.clock.Now()
		events, err := s.store.ClaimDue(ctx, now, BatchSize)
		if err != nil {
			return err
		}
		claimed = len(events)
		for _, e := range events {
			if err := s.handOver(ctx, e, now, &tally); err != nil {
				return err
			}
		}
		return nil
	})
	if err == nil {
		d.add(tally)
	}
	return claimed, err
}

// handOver runs e's handler in a transaction of its own, nested in the
// batch's, so a failed handler rolls back alone, then marks the event.
func (s *Service) handOver(ctx context.Context, e Event, now time.Time, d *Drained) error {
	h, ok := s.handlers[e.Name]
	if !ok {
		d.Skipped++
		return s.store.MarkPublished(ctx, e.ID, now)
	}
	err := s.tx.WithinTx(ctx, func(ctx context.Context) error { return h(ctx, e.Payload) })
	if err == nil {
		d.Published++
		return s.store.MarkPublished(ctx, e.ID, now)
	}
	d.Errors = append(d.Errors, HandlerError{Event: e.ID, Name: e.Name, Err: err})
	attempts := e.Attempts + 1
	if attempts >= MaxAttempts {
		d.Failed++
		return s.store.MarkFailed(ctx, e.ID, attempts, now, failedText)
	}
	d.Retried++
	return s.store.MarkRetry(ctx, e.ID, attempts, now.Add(Backoff(attempts)), failedText)
}

func (d *Drained) add(o Drained) {
	d.Published += o.Published
	d.Skipped += o.Skipped
	d.Retried += o.Retried
	d.Failed += o.Failed
	d.Errors = append(d.Errors, o.Errors...)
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
