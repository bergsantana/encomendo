package shipping

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/bergsantana/encomendo/backend/internal/app/shared/authz"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
	"github.com/bergsantana/encomendo/backend/internal/domain/shipping"
)

// requireStoreSystem checks that the caller is the system principal of
// tenant, in that store's system scope.
func requireStoreSystem(ctx context.Context, tenant shared.TenantID) error {
	p, err := authz.RequireSystem(ctx)
	if err != nil {
		return err
	}
	if p.TenantID() != tenant {
		return fmt.Errorf("shipping: call for another store: %w", shared.ErrForbidden)
	}
	return nil
}

// trackAccess is the store's access token for a system job, when the
// connection can be asked: absent when there is no link, it needs
// reconnecting or the token expired.
type trackAccess struct {
	token Secret
	ok    bool
}

// systemAccess reads the connection and opens its token, when usable.
func (s *Service) systemAccess(ctx context.Context, tenant shared.TenantID) (trackAccess, error) {
	var sealed shipping.Sealed
	usable := false
	err := s.d.Tx.WithinTx(ctx, func(ctx context.Context) error {
		c, found, err := s.d.Connections.Get(ctx)
		if err != nil {
			return fmt.Errorf("read the connection: %w", err)
		}
		if found && c.Usable(s.d.Clock.Now()) {
			sealed, usable = c.Access(), true
		}
		return nil
	})
	if err != nil || !usable || s.d.Provider == nil {
		return trackAccess{}, err
	}
	tok, err := s.openToken(tenant, sealed, SlotAccess)
	if err != nil {
		return trackAccess{}, err
	}
	return trackAccess{token: tok, ok: true}, nil
}

// confirms reports whether Melhor Envio's own status agrees with a webhook
// event: it says at least what the event claims. A posted label may have
// moved on to delivered, but a delivered event for a label that is still
// pending is a lie (security review of the design, M4).
func confirms(kind shipping.EventKind, status string) bool {
	switch kind {
	case shipping.EventPosted, shipping.EventOutForDelivery:
		return status == statusPosted || status == statusDelivered || status == statusUndelivered
	case shipping.EventDelivered:
		return status == statusDelivered
	case shipping.EventUndelivered:
		return status == statusUndelivered
	case shipping.EventCancelled:
		return goneStatus(status)
	}
	return false
}

// verdict is what confirming an event found.
type verdict int

const (
	verdictConfirmed verdict = iota
	// verdictUnconfirmed: the store could not be asked. The event is
	// recorded, and the order is not handed over.
	verdictUnconfirmed
	// verdictContradicted: Melhor Envio says otherwise, or has no such
	// label. The event is dropped.
	verdictContradicted
)

// ApplyEvents applies the store's pending tracking events, oldest first. It
// needs the store's system principal. A webhook event is a hint: before it
// acts it is read back with Provider.OrderStatus, and one Melhor Envio does
// not confirm is dropped, closed without touching the shipment. When the
// store cannot be asked (no connection, needs reconnecting, a refused token)
// the event is recorded on the shipment and ShipmentPosted carries
// Confirmed false, so the order is never handed over on an unconfirmed word
// (M4). A polled event came from Melhor Envio itself and needs no read-back.
// A later confirmed event on a shipment whose post was only noted clears the
// mark and publishes a confirmed ShipmentPosted (amendment A19). It returns
// how many events it applied. An outage stops the batch with
// ErrProviderUnavailable, the events left pending. Runs for one store never
// overlap: the worker's apply loop and the poll both call it.
func (s *Service) ApplyEvents(ctx context.Context, tenant shared.TenantID) (int, error) {
	if err := requireStoreSystem(ctx, tenant); err != nil {
		return 0, err
	}
	mu := s.applyLock(tenant)
	mu.Lock()
	defer mu.Unlock()
	access, err := s.systemAccess(ctx, tenant)
	if err != nil {
		return 0, err
	}
	var pending []PendingEvent
	err = s.d.Tx.WithinTx(ctx, func(ctx context.Context) error {
		var err error
		pending, err = s.d.Events.Pending(ctx, ApplyBatch)
		return err
	})
	if err != nil {
		return 0, fmt.Errorf("read the pending tracking events: %w", err)
	}
	applied := 0
	for _, pe := range pending {
		ok, err := s.applyOne(ctx, pe, &access)
		if ok {
			applied++
		}
		if err != nil {
			return applied, err
		}
	}
	return applied, nil
}

// applyOne confirms and applies one event, and reports whether it was
// applied to its shipment.
func (s *Service) applyOne(ctx context.Context, pe PendingEvent, access *trackAccess) (bool, error) {
	var sh *shipping.Shipment
	err := s.d.Tx.WithinTx(ctx, func(ctx context.Context) error {
		var err error
		sh, err = s.d.Shipments.ByID(ctx, pe.Shipment)
		return err
	})
	if errors.Is(err, shared.ErrNotFound) {
		return false, s.markApplied(ctx, pe.ID) // the shipment was removed: nothing to apply to
	}
	if err != nil {
		return false, fmt.Errorf("read shipment %s: %w", pe.Shipment, err)
	}
	v, err := s.confirm(ctx, pe, sh, access)
	if err != nil {
		return false, err
	}
	// A delivery hands the order over (ADR 0041), so one Melhor Envio could
	// not be asked about is not applied either: the poll reads it from
	// Melhor Envio itself once the store can be asked again, and the label
	// stays open for it meanwhile (M4).
	if v == verdictContradicted || (v == verdictUnconfirmed && pe.Event.Kind == shipping.EventDelivered) {
		return false, s.dropEvent(ctx, pe.ID)
	}
	var recorded bool
	err = s.d.Tx.WithinTx(ctx, func(ctx context.Context) error {
		// First in the transaction, so record reads the shipment, and the
		// order's other labels, as another run for the store left them: two
		// labels of one order posted at once would otherwise each see the
		// other unposted, and the order would never be handed over.
		if err := s.d.Events.LockApply(ctx); err != nil {
			return fmt.Errorf("lock the store's tracking events: %w", err)
		}
		var err error
		recorded, err = s.record(ctx, pe, v == verdictConfirmed)
		return err
	})
	return recorded, err
}

// confirm reads the event's label back from Melhor Envio when it came from a
// webhook.
func (s *Service) confirm(ctx context.Context, pe PendingEvent, sh *shipping.Shipment, access *trackAccess) (verdict, error) {
	if pe.Event.Source != shipping.SourceWebhook {
		return verdictConfirmed, nil
	}
	if !access.ok || sh.ProviderOrderID() == "" {
		return verdictUnconfirmed, nil
	}
	po, err := s.d.Provider.OrderStatus(ctx, access.token, sh.ProviderOrderID())
	switch {
	case err == nil && confirms(pe.Event.Kind, po.Status):
		return verdictConfirmed, nil
	case err == nil, errors.Is(err, ErrProviderNotFound):
		return verdictContradicted, nil
	case errors.Is(err, ErrProviderUnauthorized):
		s.markRefused(ctx)
		*access = trackAccess{}
		return verdictUnconfirmed, nil
	}
	return 0, fmt.Errorf("confirm the event of shipment %s: %w", sh.ID(), err)
}

// record applies the event to the shipment and closes it, in the caller's
// transaction. It publishes ShipmentPosted when the label first became
// posted (published by postedOrder only once every live label of the order
// is, amendment A18) and when a post that was only noted is confirmed by this
// event (A19), and ShipmentDelivered when the label became delivered and
// every live label of the order is (deliveredOrder; ADR 0041).
func (s *Service) record(ctx context.Context, pe PendingEvent, confirmed bool) (bool, error) {
	sh, err := s.d.Shipments.ByID(ctx, pe.Shipment)
	if err != nil {
		return false, fmt.Errorf("read shipment %s: %w", pe.Shipment, err)
	}
	applied, err := sh.ApplyEvent(pe.Event)
	if errors.Is(err, shipping.ErrNotLabel) {
		return false, s.d.Events.MarkApplied(ctx, []shared.ID{pe.ID}, s.d.Clock.Now())
	}
	if err != nil {
		return false, err
	}
	promoted, err := notePost(sh, pe.Event.Kind, applied, confirmed)
	if err != nil {
		return false, err
	}
	if applied.Recorded || promoted {
		if err := s.d.Shipments.Update(ctx, sh); err != nil {
			return false, fmt.Errorf("save shipment %s: %w", sh.ID(), err)
		}
	}
	if err := s.d.Events.MarkApplied(ctx, []shared.ID{pe.ID}, s.d.Clock.Now()); err != nil {
		return false, fmt.Errorf("close the tracking event: %w", err)
	}
	if applied.BecamePosted || promoted {
		if err := s.postedOrder(ctx, sh); err != nil {
			return true, err
		}
	}
	if applied.BecameDelivered {
		return true, s.deliveredOrder(ctx, sh)
	}
	return applied.Recorded || promoted, nil
}

// notePost keeps the shipment's memory of an unconfirmed post in step with
// the event just applied: a label that became posted on an event Melhor Envio
// did not confirm is marked, and a confirmed event that is not a cancellation
// proves the post, so a mark is cleared (promoted). The shipment is saved by
// the caller.
func notePost(sh *shipping.Shipment, kind shipping.EventKind, applied shipping.Applied, confirmed bool) (promoted bool, err error) {
	switch {
	case applied.BecamePosted && !confirmed:
		return false, sh.NoteUnconfirmedPost()
	case confirmed && kind != shipping.EventCancelled:
		return sh.ConfirmPost(), nil
	}
	return false, nil
}

// postedOrder publishes ShipmentPosted for sh once every live label of its
// order is posted (or later): the carrier has the whole order, so the order
// is handed over, not when its first box is (amendment A18). It is
// unconfirmed while any live label's post is only noted, so the order is then
// noted and not moved; the promotion of the last one publishes again. It runs
// in the caller's transaction, after sh was saved.
func (s *Service) postedOrder(ctx context.Context, sh *shipping.Shipment) error {
	live, err := s.d.Shipments.LiveLabels(ctx, sh.Order())
	if err != nil {
		return fmt.Errorf("read the live labels of order %s: %w", sh.Order(), err)
	}
	confirmed := true
	for _, l := range live {
		if !l.PostedOrLater() {
			return nil
		}
		confirmed = confirmed && !l.PostUnconfirmed()
	}
	ref := sh.Ref()
	return s.d.Publisher.Publish(ctx, ShipmentPosted{
		Order: sh.Order(), Shipment: sh.ID(), Carrier: ref.Carrier(), CarrierName: ref.CarrierName(),
		Code: ref.Code(), PostedAt: sh.PostedAt(), Confirmed: confirmed,
	})
}

// deliveredOrder publishes ShipmentDelivered for sh once every live label of
// its order is delivered: the carrier delivered the whole order (ADR 0041).
// Only a confirmed delivery reaches a label (applyOne), so the event is
// always Melhor Envio's own word. It runs in the caller's transaction, after
// sh was saved.
func (s *Service) deliveredOrder(ctx context.Context, sh *shipping.Shipment) error {
	live, err := s.d.Shipments.LiveLabels(ctx, sh.Order())
	if err != nil {
		return fmt.Errorf("read the live labels of order %s: %w", sh.Order(), err)
	}
	for _, l := range live {
		if l.State() != shipping.StateDelivered {
			return nil
		}
	}
	ref := sh.Ref()
	return s.d.Publisher.Publish(ctx, ShipmentDelivered{
		Order: sh.Order(), Shipment: sh.ID(), Carrier: ref.Carrier(), CarrierName: ref.CarrierName(),
		Code: ref.Code(), DeliveredAt: sh.DeliveredAt(),
	})
}

// dropEvent deletes an event Melhor Envio contradicted, or a delivery it
// could not be asked about: closing it as applied would put a false
// "Entregue" in the shipment's history.
func (s *Service) dropEvent(ctx context.Context, id shared.ID) error {
	err := s.d.Tx.WithinTx(ctx, func(ctx context.Context) error {
		return s.d.Events.Drop(ctx, []shared.ID{id})
	})
	if err != nil {
		return fmt.Errorf("drop the contradicted tracking event: %w", err)
	}
	return nil
}

func (s *Service) markApplied(ctx context.Context, id shared.ID) error {
	err := s.d.Tx.WithinTx(ctx, func(ctx context.Context) error {
		return s.d.Events.MarkApplied(ctx, []shared.ID{id}, s.d.Clock.Now())
	})
	if err != nil {
		return fmt.Errorf("close the tracking event: %w", err)
	}
	return nil
}

// Poll reads the store's open labels (generated or posted) from Melhor Envio,
// 50 at a time, and stores one event for each step it reports that the store
// does not have yet (posted, delivered, undelivered, cancelled), then applies
// the pending events. It covers a webhook that was lost (ADR 0038). It needs
// the store's system principal and does nothing for a store that is not
// connected. A refused token marks needs_reconnect and returns ErrReconnect.
// It returns how many events were new.
func (s *Service) Poll(ctx context.Context, tenant shared.TenantID) (int, error) {
	if err := requireStoreSystem(ctx, tenant); err != nil {
		return 0, err
	}
	access, err := s.systemAccess(ctx, tenant)
	if err != nil || !access.ok {
		return 0, err
	}
	var open []*shipping.Shipment
	err = s.d.Tx.WithinTx(ctx, func(ctx context.Context) error {
		var err error
		open, err = s.d.Shipments.Open(ctx)
		return err
	})
	if err != nil {
		return 0, fmt.Errorf("read the open labels: %w", err)
	}
	added := 0
	for group := range slices.Chunk(open, PollGroup) {
		n, err := s.pollGroup(ctx, access.token, group)
		added += n
		if err != nil {
			return added, err
		}
	}
	if _, err := s.ApplyEvents(ctx, tenant); err != nil {
		return added, err
	}
	return added, nil
}

// pollGroup tracks one group of labels and stores their new events.
func (s *Service) pollGroup(ctx context.Context, token Secret, group []*shipping.Shipment) (int, error) {
	ids := make([]string, 0, len(group))
	for _, sh := range group {
		ids = append(ids, sh.ProviderOrderID())
	}
	found, err := s.d.Provider.Track(ctx, token, ids)
	if err != nil {
		return 0, s.providerErr(ctx, "track the open labels", err)
	}
	added, proven, err := s.storePolled(ctx, group, found)
	if err != nil {
		return added, err
	}
	for _, id := range proven {
		if err := s.confirmPost(ctx, id); err != nil {
			return added, err
		}
	}
	return added, nil
}

// storePolled stores the new events Melhor Envio reported for the group, and
// returns how many were new and which shipments it proved posted that were
// only noted as posted (to be promoted, amendment A19).
func (s *Service) storePolled(ctx context.Context, group []*shipping.Shipment, found map[string]ProviderOrder) (int, []shared.ShipmentID, error) {
	added := 0
	var proven []shared.ShipmentID
	err := s.d.Tx.WithinTx(ctx, func(ctx context.Context) error {
		for _, sh := range group {
			po, ok := found[sh.ProviderOrderID()]
			if !ok {
				continue
			}
			if sh.PostUnconfirmed() && confirms(shipping.EventPosted, po.Status) {
				proven = append(proven, sh.ID())
			}
			n, err := s.addPolled(ctx, sh.ID(), po)
			if err != nil {
				return err
			}
			added += n
		}
		return nil
	})
	return added, proven, err
}

// addPolled stores the events po implies for the shipment and counts the new
// ones.
func (s *Service) addPolled(ctx context.Context, id shared.ShipmentID, po ProviderOrder) (int, error) {
	added := 0
	for _, e := range polledEvents(po) {
		isNew, err := s.d.Events.Add(ctx, id, e)
		if err != nil {
			return added, fmt.Errorf("store a polled event of shipment %s: %w", id, err)
		}
		if isNew {
			added++
		}
	}
	return added, nil
}

// confirmPost promotes a post that was only noted, after the poll read Melhor
// Envio itself and found the label posted or later: the mark is cleared and
// ShipmentPosted is published again, confirmed, so the order is handed over
// now (amendment A19). A shipment another round already promoted is left as
// it is.
func (s *Service) confirmPost(ctx context.Context, id shared.ShipmentID) error {
	err := s.d.Tx.WithinTx(ctx, func(ctx context.Context) error {
		sh, err := s.d.Shipments.ByID(ctx, id)
		if errors.Is(err, shared.ErrNotFound) {
			return nil
		}
		if err != nil {
			return err
		}
		if !sh.ConfirmPost() {
			return nil
		}
		if err := s.d.Shipments.Update(ctx, sh); err != nil {
			return fmt.Errorf("save shipment %s: %w", id, err)
		}
		return s.postedOrder(ctx, sh)
	})
	if err != nil {
		return fmt.Errorf("confirm the post of shipment %s: %w", id, err)
	}
	return nil
}

// polledEvents turns what Melhor Envio reports of a label into the events it
// implies, one per step that has a time. Undelivered has no time of its own
// in the answer, so it takes the posting time: stable across polls, which is
// what keeps it from repeating.
func polledEvents(po ProviderOrder) []shipping.TrackingEvent {
	var out []shipping.TrackingEvent
	add := func(kind shipping.EventKind, at time.Time) {
		if at.IsZero() {
			return
		}
		if e, err := shipping.NewTrackingEvent(kind, at, shipping.SourcePoll, po.Tracking); err == nil {
			out = append(out, e)
		}
	}
	add(shipping.EventPosted, po.PostedAt)
	add(shipping.EventDelivered, po.DeliveredAt)
	if po.Status == statusUndelivered {
		add(shipping.EventUndelivered, po.PostedAt)
	}
	add(shipping.EventCancelled, po.CanceledAt)
	return out
}

// RefreshDue renews the store's tokens when they are due: connected and
// expiring within shipping.RefreshWindow, with a refresh token still valid.
// It needs the store's system principal. A refusal (the refresh token is no
// good) marks needs_reconnect, which Hoje shows the owner; an outage returns
// ErrProviderUnavailable and the next daily run tries again, six tries
// inside the window. The new tokens are sealed under the vault's current key,
// which is also how a key rotation reaches stored tokens.
func (s *Service) RefreshDue(ctx context.Context, tenant shared.TenantID) error {
	if err := requireStoreSystem(ctx, tenant); err != nil {
		return err
	}
	if s.d.Provider == nil {
		return nil
	}
	var sealed shipping.Sealed
	due := false
	err := s.d.Tx.WithinTx(ctx, func(ctx context.Context) error {
		c, found, err := s.d.Connections.Get(ctx)
		if err != nil {
			return fmt.Errorf("read the connection: %w", err)
		}
		if found && c.DueForRefresh(s.d.Clock.Now()) {
			sealed, due = c.Refresh(), true
		}
		return nil
	})
	if err != nil || !due {
		return err
	}
	refresh, err := s.openToken(tenant, sealed, SlotRefresh)
	if err != nil {
		return err
	}
	tokens, err := s.d.Provider.Refresh(ctx, refresh)
	switch {
	case err == nil:
		return s.saveRefreshed(ctx, tenant, tokens)
	case errors.Is(err, ErrProviderUnauthorized), errors.Is(err, ErrProviderRefused):
		s.markRefused(ctx)
		return nil
	}
	return fmt.Errorf("refresh the Melhor Envio tokens: %w", err)
}

// saveRefreshed seals the renewed tokens and stores them.
func (s *Service) saveRefreshed(ctx context.Context, tenant shared.TenantID, tokens Tokens) error {
	access, err := s.seal(tenant, tokens.Access, SlotAccess)
	if err != nil {
		return err
	}
	refresh, err := s.seal(tenant, tokens.Refresh, SlotRefresh)
	if err != nil {
		return err
	}
	now := s.d.Clock.Now()
	return s.d.Tx.WithinTx(ctx, func(ctx context.Context) error {
		c, found, err := s.d.Connections.Get(ctx)
		if err != nil || !found {
			return err
		}
		if err := c.Refreshed(access, refresh, now.Add(tokens.AccessExpiresIn), now); err != nil {
			return err
		}
		return s.d.Connections.Save(ctx, c)
	})
}
