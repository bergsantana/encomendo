package billing

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// The inbox's limits, as the charge context's (ADR 0039 section 5).
const (
	// InboxBatch is how many events one ApplyEvents reads.
	InboxBatch = 50
	// InboxMaxAttempts is how many failed tries give an event up.
	InboxMaxAttempts = 10
	// InboxFirstBackoff is the wait after the first failed try, doubled
	// after each one up to InboxMaxBackoff.
	InboxFirstBackoff = time.Minute
	InboxMaxBackoff   = time.Hour
	// InboxOutageWait is how long the store's inbox waits after Asaas was
	// unavailable, and InboxOutageBudget how long an event may wait out
	// outages before they count as failed tries.
	InboxOutageWait   = 2 * time.Minute
	InboxOutageBudget = 7 * 24 * time.Hour
	// inboxMarkTimeout bounds one mark, which outlives the caller's
	// cancellation, so an event done is still closed at shutdown.
	inboxMarkTimeout = 10 * time.Second
)

// InboxRun is what one ApplyEvents did.
type InboxRun struct {
	Processed int // read back and applied
	Ignored   int // closed unread: nothing to do
	Retried   int
	GaveUp    int
	// Postponed is 1 when Asaas was unavailable: that event waits,
	// uncounted, and the rest of the batch is left for later.
	Postponed int
	// Errors are the failures, for the worker's log: the event's id and
	// type, never its body.
	Errors []InboxError
}

// InboxError is one event's failure.
type InboxError struct {
	Event shared.ID
	Type  string
	Err   error
}

// ApplyEvents handles up to InboxBatch of the store's due webhook events,
// oldest first (ADR 0049 sections 10 and 11): a payment event reads the
// payment back with the parent key (ApplyPayment), never trusting the
// body; any other event is closed unread. An event done is closed with its
// body dropped. Asaas unavailable stops the batch: the event waits
// InboxOutageWait, uncounted, until InboxOutageBudget. Another failure
// waits with backoff, and one a retry cannot cure (a body that is no event,
// a payment that is not its row's, a refusal), or the InboxMaxAttempts-th,
// gives the event up. Delivery is at least once; ApplyPayment allows it.
//
// An event's failure is recorded on it and returned in InboxRun; ApplyEvents
// fails only when the inbox itself cannot be read or marked.
func (s *System) ApplyEvents(ctx context.Context, tenant shared.TenantID) (InboxRun, error) {
	if err := requireStore(ctx, tenant); err != nil {
		return InboxRun{}, err
	}
	if !s.d.Enabled {
		return InboxRun{}, nil
	}
	var events []InboxEvent
	err := s.d.Tx.WithinTx(ctx, func(ctx context.Context) error {
		var err error
		events, err = s.d.Inbox.Pending(ctx, tenant, s.d.Clock.Now(), InboxBatch)
		return err
	})
	if err != nil {
		return InboxRun{}, fmt.Errorf("read the billing webhook inbox: %w", err)
	}
	var run InboxRun
	for _, ev := range events {
		if err := ctx.Err(); err != nil {
			return run, err
		}
		stop, err := s.one(ctx, tenant, ev, &run)
		if err != nil || stop {
			return run, err
		}
	}
	return run, nil
}

// errUnreadable is a stored body that is no event.
var errUnreadable = errors.New("billing inbox: the stored body is no webhook event")

func (s *System) one(ctx context.Context, tenant shared.TenantID, ev InboxEvent, run *InboxRun) (bool, error) {
	acted, err := s.work(ctx, tenant, ev)
	if err == nil {
		if acted {
			run.Processed++
		} else {
			run.Ignored++
		}
		return false, s.mark(ctx, func(ctx context.Context, now time.Time) error {
			return s.d.Inbox.Processed(ctx, tenant, ev.ID, now)
		})
	}
	run.Errors = append(run.Errors, InboxError{Event: ev.ID, Type: ev.Type, Err: err})
	if errors.Is(err, ErrProviderUnavailable) && s.d.Clock.Now().Sub(ev.ReceivedAt) < InboxOutageBudget {
		run.Postponed++
		return true, s.mark(ctx, func(ctx context.Context, now time.Time) error {
			return s.d.Inbox.Postpone(ctx, tenant, ev.ID, now.Add(InboxOutageWait))
		})
	}
	tries := ev.Attempts + 1
	if permanent(err) || tries >= InboxMaxAttempts {
		run.GaveUp++
		return false, s.mark(ctx, func(ctx context.Context, now time.Time) error {
			return s.d.Inbox.GaveUp(ctx, tenant, ev.ID, FailureKind(err), now)
		})
	}
	run.Retried++
	return false, s.mark(ctx, func(ctx context.Context, now time.Time) error {
		return s.d.Inbox.Failed(ctx, tenant, ev.ID, FailureKind(err), now.Add(InboxBackoff(tries)))
	})
}

// work does what the event asks and reports whether it asked anything.
func (s *System) work(ctx context.Context, tenant shared.TenantID, ev InboxEvent) (bool, error) {
	parsed, err := s.d.Parse(ev.Body)
	if err != nil {
		return false, errUnreadable
	}
	if parsed.Kind != WebhookPayment || parsed.PaymentID == "" {
		return false, nil
	}
	_, err = s.ApplyPayment(ctx, tenant, parsed.PaymentID)
	return true, err
}

// mark runs one mark in its own short transaction, within inboxMarkTimeout
// even after ctx is cancelled. An event closed meanwhile is fine.
func (s *System) mark(ctx context.Context, fn func(ctx context.Context, now time.Time) error) error {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), inboxMarkTimeout)
	defer cancel()
	err := s.d.Tx.WithinTx(ctx, func(ctx context.Context) error { return fn(ctx, s.d.Clock.Now()) })
	if errors.Is(err, shared.ErrNotFound) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("mark the billing webhook event: %w", err)
	}
	return nil
}

// permanent reports whether a retry cannot cure err.
func permanent(err error) bool {
	for _, target := range []error{ErrPaymentMismatch, ErrProviderRefused, ErrProviderNotFound, errUnreadable} {
		if errors.Is(err, target) {
			return true
		}
	}
	return false
}

// FailureKind is what the inbox keeps and the worker logs of a failure:
// its kind in English, never the error's text, which could carry Asaas's
// words.
func FailureKind(err error) string {
	for _, k := range []struct {
		target error
		text   string
	}{
		{ErrPaymentMismatch, "the provider's payment does not match its row"},
		{ErrProviderRefused, "the provider refused the request"},
		{ErrProviderNotFound, "the provider has no such payment"},
		{ErrProviderUnavailable, "the provider was unavailable"},
		{errUnreadable, "the stored body is no webhook event"},
		{shared.ErrConflict, "a conflict with another write"},
		{context.DeadlineExceeded, "it ran out of time"},
		{context.Canceled, "it was cancelled"},
	} {
		if errors.Is(err, k.target) {
			return k.text
		}
	}
	return "processing failed"
}

// InboxBackoff is the wait after the tries-th failed try.
func InboxBackoff(tries int) time.Duration {
	wait := InboxFirstBackoff
	for i := 1; i < tries && wait < InboxMaxBackoff; i++ {
		wait *= 2
	}
	return min(wait, InboxMaxBackoff)
}
