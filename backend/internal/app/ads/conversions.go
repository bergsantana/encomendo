package ads

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/bergsantana/encomendo/backend/internal/app/shared/authz"
	"github.com/bergsantana/encomendo/backend/internal/domain/ads"
	"github.com/bergsantana/encomendo/backend/internal/domain/billing"
	"github.com/bergsantana/encomendo/backend/internal/domain/order"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// sendMargin is how much earlier than Meta's 7 days SendConversions drops
// an event, so the adapter's own check never meets one on the edge.
const sendMargin = time.Minute

// SendResult is what one SendConversions did, in counts only: the worker's
// log never holds a hash, an IP or a click id.
type SendResult struct {
	Sent, Dropped int
	// Waiting are the conversions kept for a new login (needs_reconnect, or
	// a login still choosing).
	Waiting int
}

// SendConversions sends the store's queued conversions to Meta's
// Conversions API, in the store's system scope, one batch of at most
// MaxConversionBatch a call (ADR 0043, phase 4):
//   - those older than Meta's 7 days are dropped first;
//   - with no connection (Desconectar), or when the store's plan no longer
//     includes Anúncios (ADR 0049 section 9), every pending one is dropped:
//     the Conversions API sends nothing then, and an upgrade resumes
//     nothing;
//   - while the connection needs a new login, or is still choosing, they
//     wait (until their 7 days end);
//   - connected, they go with the store's dataset and token. A batch Meta
//     refuses as invalid is dropped; a refused token marks the connection
//     needs_reconnect and the batch waits; Meta unavailable or busy is the
//     error, and the batch is sent on a later call.
//
// Sent or dropped, a Purchase loses its user agent and IP. A "Parar a
// medição" committed while a batch is in flight does not recall it: what
// Meta has stays with Meta (ADR 0043), and Meta deduplicates by event_id.
// It returns ErrMetaOff with META_ENABLED off.
func (s *Service) SendConversions(ctx context.Context) (SendResult, error) {
	sys, err := authz.RequireSystem(ctx)
	if err != nil {
		return SendResult{}, err
	}
	if s.d.Conversions == nil || s.d.Queue == nil {
		return SendResult{}, ErrMetaOff
	}
	now := s.d.Clock.Now()
	var (
		c       *ads.Connection
		found   bool
		inPlan  bool
		pending []PendingConversion
		out     SendResult
	)
	err = s.d.Tx.WithinTx(ctx, func(ctx context.Context) error {
		// A minute early: the adapter checks Meta's 7 days again with its
		// own clock, and one event past them would drop the whole batch.
		dropped, err := s.d.Queue.DropBefore(ctx, now.Add(-order.MeasurementWindow+sendMargin), now)
		if err != nil {
			return err
		}
		out.Dropped = int(dropped)
		if c, found, err = s.d.Connections.Get(ctx); err != nil {
			return err
		}
		if inPlan, err = s.d.Plan.Includes(ctx, sys.TenantID(), billing.FeatureAds); err != nil {
			return err
		}
		pending, err = s.d.Queue.Pending(ctx, MaxConversionBatch)
		return err
	})
	if err != nil {
		return out, fmt.Errorf("read the queued conversions: %w", err)
	}
	if len(pending) == 0 {
		return out, nil
	}
	if !found || !inPlan {
		return out, s.dropAll(ctx, pending, &out)
	}
	if c.StateAt(now) != ads.ConnectionConnected || c.Choice().Dataset.ID == "" {
		out.Waiting = len(pending)
		return out, nil
	}
	return out, s.sendBatch(ctx, c, pending, &out)
}

// sendBatch hands one batch to Meta and marks it.
func (s *Service) sendBatch(ctx context.Context, c *ads.Connection, pending []PendingConversion, out *SendResult) error {
	access, err := s.open(c.Tenant(), c.Token())
	if err != nil {
		return err
	}
	events := make([]ConversionEvent, 0, len(pending))
	for _, p := range pending {
		events = append(events, conversionEvent(p))
	}
	err = s.d.Conversions.SendEvents(ctx, access, c.Choice().Dataset.ID, events, s.d.TestEventCode)
	var refused *RefusedError
	switch {
	case errors.Is(err, ErrMetaUnauthorized):
		s.markRefused(ctx, c.Version()) // which drops the page's cache too
		out.Waiting = len(pending)
		return nil
	case errors.As(err, &refused), errors.Is(err, shared.ErrInvalid):
		// Meta, or the adapter's own check, will never take this batch: it
		// would block the queue forever.
		return s.dropAll(ctx, pending, out)
	case err != nil:
		return fmt.Errorf("send the conversions: %w", err)
	}
	ids := idsOf(pending)
	if err := s.d.Tx.WithinTx(ctx, func(ctx context.Context) error {
		return s.d.Queue.MarkSent(ctx, ids, s.d.Clock.Now())
	}); err != nil {
		return fmt.Errorf("mark the conversions sent: %w", err)
	}
	out.Sent = len(ids)
	return nil
}

// dropAll drops pending.
func (s *Service) dropAll(ctx context.Context, pending []PendingConversion, out *SendResult) error {
	ids := idsOf(pending)
	if err := s.d.Tx.WithinTx(ctx, func(ctx context.Context) error {
		return s.d.Queue.Drop(ctx, ids, s.d.Clock.Now())
	}); err != nil {
		return fmt.Errorf("drop the conversions: %w", err)
	}
	out.Dropped += len(ids)
	return nil
}

func idsOf(pending []PendingConversion) []shared.ID {
	ids := make([]shared.ID, 0, len(pending))
	for _, p := range pending {
		ids = append(ids, p.ID)
	}
	return ids
}

// conversionEvent is the event Meta is sent for p: a Purchase from the
// store page, with its browser, or the system's "Pagamento" with none. The
// order's click id goes with both while it is kept.
func conversionEvent(p PendingConversion) ConversionEvent {
	e := ConversionEvent{
		Name: p.Kind.MetaName(), At: p.At, EventID: p.EventID(), Email: p.Email, Phone: p.Phone, FBC: p.FBC, Value: p.Value,
	}
	if p.Kind == order.ConversionPayment {
		e.Source = ActionSystem
		return e
	}
	e.Source, e.SourceURL, e.UserAgent, e.IP = ActionWebsite, p.SourceURL, p.UserAgent, p.IP
	return e
}

// connectionChanged drops the store page's cached page and its "measures?"
// answer after a connection change committed: StorePage.measuresAds follows
// the connection. A cache that is down must not fail a change that
// committed; the entries expire within MeasuresTTL anyway.
func (s *Service) connectionChanged(ctx context.Context, tenant shared.TenantID) {
	key, err := pageKey(tenant)
	if err != nil {
		return // the tenant comes from a verified principal or a stored row
	}
	_ = s.d.Cache.DeleteByPrefix(ctx, key)
}
