package charge

import (
	"context"
	"errors"
	"fmt"
	"time"

	appshared "github.com/bergsantana/encomendo/backend/internal/app/shared"
	"github.com/bergsantana/encomendo/backend/internal/app/shared/authz"
	"github.com/bergsantana/encomendo/backend/internal/domain/charge"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// The inbox processor's limits (ADR 0039 section 5, decided in step 10.6).
const (
	// InboxBatch is how many events one Process reads, so a busy store never
	// starves the others in a round.
	InboxBatch = 50
	// InboxMaxAttempts is how many failed tries give an event up.
	InboxMaxAttempts = 10
	// InboxFirstBackoff is the wait after the first failed try; it doubles
	// after each one, up to InboxMaxBackoff.
	InboxFirstBackoff = time.Minute
	InboxMaxBackoff   = time.Hour
	// InboxOutageWait is how long a store's inbox waits after Asaas was
	// unavailable, and InboxOutageBudget how long an event may wait out
	// outages before they count as its failed tries: an outage says nothing
	// about the event, and a refund or a chargeback must not be given up
	// because Asaas was down for a few hours (security review of step 10.6,
	// M2).
	InboxOutageWait   = 2 * time.Minute
	InboxOutageBudget = 7 * 24 * time.Hour
	// inboxMarkTimeout bounds one mark, which outlives the caller's
	// cancellation: at shutdown an event processed is still closed.
	inboxMarkTimeout = 10 * time.Second
)

// WebhookParser reads the stored body of a webhook event: what it asks of
// the worker and the provider ids to read back (adapter/asaas.ParseWebhook).
// It returns an error for a body that is no event.
type WebhookParser func(body []byte) (WebhookEvent, error)

// InboxDeps are the InboxProcessor's ports, all required.
type InboxDeps struct {
	Inbox  Inbox
	Parse  WebhookParser
	System ForSystem
	Tx     appshared.TxManager
	Clock  appshared.Clock
}

// InboxProcessor turns a store's stored webhook events into what they ask
// for (ADR 0039 section 5), for cmd/worker, in the store's system scope:
//   - a payment event reads the payment back (ForSystem.ApplyPayment),
//     never trusting the body, which says only which payment to read;
//   - an account event reads the account's state (ForSystem.RefreshStore);
//   - any other event (one the webhook was not registered for, or without
//     the id it needs) is closed unread: stored and ignored.
//
// An event done is closed with its body dropped. Asaas unavailable stops the
// store's batch: the event waits InboxOutageWait with no try counted, and
// the events after it are not tried, since they would meet the same outage;
// only past InboxOutageBudget does an outage count as a failed try. Another
// failure that a retry may cure (a conflict, the database) leaves it pending
// with backoff; one that cannot be cured (a payment that is not its attempt's, a
// key Asaas refuses, a body that is no event), or the InboxMaxAttempts-th
// failure, gives it up: closed, its body dropped, its failure's kind kept.
// The read-back of lost webhooks still settles a payment whose event was
// given up on while its attempt is pending.
//
// Delivery is at least once: an event is closed after its work, so a crash
// in between, or two workers on one store, run it twice, which ApplyPayment
// and RefreshStore allow.
type InboxProcessor struct{ d InboxDeps }

// NewInboxProcessor returns the processor over d, or an error naming the
// first dependency that is missing.
func NewInboxProcessor(d InboxDeps) (*InboxProcessor, error) {
	for _, dep := range []struct {
		name    string
		missing bool
	}{
		{"Inbox", d.Inbox == nil}, {"Parse", d.Parse == nil}, {"System", d.System == nil},
		{"Tx", d.Tx == nil}, {"Clock", d.Clock == nil},
	} {
		if dep.missing {
			return nil, fmt.Errorf("charge inbox: %s is required", dep.name)
		}
	}
	return &InboxProcessor{d: d}, nil
}

// InboxRun is what one Process did.
type InboxRun struct {
	Processed int // the work was done
	Ignored   int // closed unread: nothing to do
	Retried   int
	GaveUp    int
	// Postponed is 1 when Asaas was unavailable: that event waits, uncounted,
	// and the rest of the batch was left for later.
	Postponed int
	// Errors are the failures, for the worker's log: the event's id and
	// type and the error, never the body.
	Errors []InboxError
}

// InboxError is one event's failure.
type InboxError struct {
	Event shared.ID
	Type  string
	Err   error
}

// Process handles up to InboxBatch of the store's due events, oldest first.
// It needs the store's system principal (authz.RequireSystem) and refuses
// another tenant. An event's failure is recorded on the event and returned
// in InboxRun, never as Process's error; Process fails only when the inbox
// itself cannot be read or marked, and the event is then tried again.
func (p *InboxProcessor) Process(ctx context.Context, tenant shared.TenantID) (InboxRun, error) {
	if err := requireStoreSystem(ctx, tenant); err != nil {
		return InboxRun{}, err
	}
	var events []InboxEvent
	err := p.d.Tx.WithinTx(ctx, func(ctx context.Context) error {
		var err error
		events, err = p.d.Inbox.Pending(ctx, tenant, p.d.Clock.Now(), InboxBatch)
		return err
	})
	if err != nil {
		return InboxRun{}, fmt.Errorf("read the webhook inbox: %w", err)
	}
	var run InboxRun
	for _, ev := range events {
		if err := ctx.Err(); err != nil {
			return run, err // shutting down: the rest stay pending
		}
		stop, err := p.one(ctx, tenant, ev, &run)
		if err != nil || stop {
			return run, err
		}
	}
	return run, nil
}

// one runs one event's work and marks it, and says whether the batch stops
// there (Asaas was unavailable).
func (p *InboxProcessor) one(ctx context.Context, tenant shared.TenantID, ev InboxEvent, run *InboxRun) (bool, error) {
	acted, parsed, err := p.work(ctx, tenant, ev)
	if err == nil {
		if acted {
			run.Processed++
		} else {
			run.Ignored++
		}
		return false, p.mark(ctx, func(ctx context.Context, now time.Time) error {
			return p.d.Inbox.Processed(ctx, tenant, ev.ID, now)
		})
	}
	run.Errors = append(run.Errors, InboxError{Event: ev.ID, Type: ev.Type, Err: err})
	if errors.Is(err, ErrProviderUnavailable) && p.d.Clock.Now().Sub(ev.ReceivedAt) < InboxOutageBudget {
		run.Postponed++
		return true, p.mark(ctx, func(ctx context.Context, now time.Time) error {
			return p.d.Inbox.Postpone(ctx, tenant, ev.ID, now.Add(InboxOutageWait))
		})
	}
	tries := ev.Attempts + 1
	if permanent(err) || tries >= InboxMaxAttempts {
		run.GaveUp++
		p.giveUpPayment(ctx, tenant, ev, parsed, run)
		return false, p.mark(ctx, func(ctx context.Context, now time.Time) error {
			return p.d.Inbox.GaveUp(ctx, tenant, ev.ID, FailureKind(err), now)
		})
	}
	run.Retried++
	return false, p.mark(ctx, func(ctx context.Context, now time.Time) error {
		return p.d.Inbox.Failed(ctx, tenant, ev.ID, FailureKind(err), now.Add(InboxBackoff(tries)))
	})
}

// errUnreadable is a stored body that is no event. The webhook parsed it
// before storing it, so it means the parser changed in between.
var errUnreadable = errors.New("charge inbox: the stored body is no webhook event")

// work does what the event asks and reports whether it asked anything,
// with the event as parsed.
func (p *InboxProcessor) work(ctx context.Context, tenant shared.TenantID, ev InboxEvent) (bool, WebhookEvent, error) {
	parsed, err := p.d.Parse(ev.Body)
	if err != nil {
		return false, WebhookEvent{}, errUnreadable
	}
	switch parsed.Kind {
	case WebhookPayment:
		_, err := p.d.System.ApplyPayment(ctx, tenant, parsed.PaymentID)
		return true, parsed, err
	case WebhookAccount:
		return true, parsed, p.d.System.RefreshStore(ctx, tenant)
	default:
		return false, parsed, nil
	}
}

// giveUpPayment, for a payment event given up on, leaves a late payment the
// system was refunding to the owner (ForSystem.GiveUpLateRefund; ADR 0046).
// Its own failure is recorded in run, never returned: the event is closed
// all the same.
func (p *InboxProcessor) giveUpPayment(ctx context.Context, tenant shared.TenantID, ev InboxEvent, parsed WebhookEvent, run *InboxRun) {
	if parsed.Kind != WebhookPayment {
		return
	}
	if err := p.d.System.GiveUpLateRefund(ctx, tenant, parsed); err != nil {
		run.Errors = append(run.Errors, InboxError{Event: ev.ID, Type: ev.Type, Err: err})
	}
}

// mark runs one mark in its own short transaction, at the clock's now,
// within inboxMarkTimeout even after ctx is cancelled. An event another
// worker closed meanwhile is not found, which is fine: it is closed.
func (p *InboxProcessor) mark(ctx context.Context, fn func(ctx context.Context, now time.Time) error) error {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), inboxMarkTimeout)
	defer cancel()
	err := p.d.Tx.WithinTx(ctx, func(ctx context.Context) error { return fn(ctx, p.d.Clock.Now()) })
	if errors.Is(err, shared.ErrNotFound) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("mark the webhook event: %w", err)
	}
	return nil
}

// permanent reports whether a retry cannot cure err: the payment is not
// its attempt's, Asaas refuses the store's key (the account is marked) or
// the request, the store has no account, or the body is unreadable.
func permanent(err error) bool {
	for _, target := range []error{
		ErrPaymentMismatch, ErrProviderUnauthorized, ErrProviderRefused, ErrAccountNotFound,
		charge.ErrPartialInstallmentRefund, errUnreadable,
	} {
		if errors.Is(err, target) {
			return true
		}
	}
	return false
}

// FailureKind is what the inbox keeps and the worker logs of a failure of a
// charge use case: its kind in English, never the error's text, which could
// carry a provider's words or a value.
func FailureKind(err error) string {
	for _, k := range []struct {
		target error
		text   string
	}{
		{ErrPaymentMismatch, "the provider's payment does not match its attempt"},
		{ErrProviderUnauthorized, "the provider refused the store's key"},
		{ErrProviderRefused, "the provider refused the request"},
		{ErrProviderUnavailable, "the provider was unavailable"},
		{ErrAccountNotFound, "the store has no payment account"},
		{charge.ErrPartialInstallmentRefund, "a partial refund of a card in installments"},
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

// InboxBackoff is the wait after the tries-th failed try: InboxFirstBackoff,
// doubled for each failure before it, at most InboxMaxBackoff.
func InboxBackoff(tries int) time.Duration {
	wait := InboxFirstBackoff
	for i := 1; i < tries && wait < InboxMaxBackoff; i++ {
		wait *= 2
	}
	return min(wait, InboxMaxBackoff)
}

// requireStoreSystem checks that the caller is the system principal of
// tenant, in that store's system scope, as Service.requireSystem does.
func requireStoreSystem(ctx context.Context, tenant shared.TenantID) error {
	p, err := authz.RequireSystem(ctx)
	if err != nil {
		return err
	}
	if p.TenantID() != tenant {
		return fmt.Errorf("charge: call for another store: %w", shared.ErrForbidden)
	}
	return nil
}
