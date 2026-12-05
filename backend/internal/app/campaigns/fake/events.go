package fake

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"sync"
	"time"

	appcampaigns "github.com/bergsantana/encomendo/backend/internal/app/campaigns"
	appshared "github.com/bergsantana/encomendo/backend/internal/app/shared"
	sharedfake "github.com/bergsantana/encomendo/backend/internal/app/shared/fake"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

type storedEvent struct {
	tenant  shared.TenantID
	key     string
	event   appcampaigns.Event
	outcome appcampaigns.EventOutcome
}

// Events is the WhatsApp side of Meta's webhook inbox in memory: the
// webhook's appcampaigns.WebhookInbox (empty scope only, the store found
// from Accounts by its WhatsApp account) and the worker's
// appcampaigns.Events (staff or system scope). A change is stored once per
// store, kind and the key meta_whatsapp_event makes of it.
type Events struct {
	mu       sync.Mutex
	accounts *Accounts
	events   []*storedEvent
	ids      appshared.IDGenerator
	clock    appshared.Clock
}

var (
	_ appcampaigns.Events       = (*Events)(nil)
	_ appcampaigns.WebhookInbox = (*Events)(nil)
)

// NewEvents returns an empty inbox over the stores' accounts.
func NewEvents(a *Accounts, ids appshared.IDGenerator, clock appshared.Clock) *Events {
	return &Events{accounts: a, ids: ids, clock: clock}
}

// DedupeKey is the key a change is stored once under, by kind, as
// meta_whatsapp_event (0039) makes it.
func DedupeKey(c appcampaigns.Change) string {
	at := strconv.FormatInt(c.OccurredAt.UTC().UnixMicro(), 10)
	switch c.Kind {
	case appcampaigns.EventMessageStatus:
		return c.RefID + ":" + c.Status
	case appcampaigns.EventTemplateStatus:
		return c.RefID + ":" + c.Status + ":" + at
	case appcampaigns.EventQuality:
		return c.RefID + ":" + at
	}
	return c.RefID
}

// Store implements appcampaigns.WebhookInbox.
func (e *Events) Store(ctx context.Context, c appcampaigns.Change) (appcampaigns.WebhookOutcome, error) {
	if appshared.ScopeFrom(ctx) != (appshared.Scope{}) {
		return "", errors.New("fake inbox: the webhook runs in an empty scope")
	}
	if err := checkChange(c); err != nil {
		return "", err
	}
	t, ok := e.accounts.StoreOf(c.WABAID)
	if !ok {
		return appcampaigns.WebhookUnknown, nil
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	key := DedupeKey(c)
	for _, s := range e.events {
		if s.tenant == t && s.event.Change.Kind == c.Kind && s.key == key {
			return appcampaigns.WebhookDuplicate, nil
		}
	}
	if c.Kind != appcampaigns.EventStop {
		c.From = ""
	}
	c.WABAID = "" // the store is the event's; the adapter reads no account back
	e.events = append(e.events, &storedEvent{tenant: t, key: key, event: appcampaigns.Event{
		ID: e.ids.NewID(), Change: c, ReceivedAt: e.clock.Now(),
	}})
	return appcampaigns.WebhookStored, nil
}

// checkChange refuses what meta_whatsapp_event refuses (22023): an unknown
// kind, a missing account or reference, a stop without its sender.
func checkChange(c appcampaigns.Change) error {
	switch c.Kind {
	case appcampaigns.EventMessageStatus, appcampaigns.EventTemplateStatus, appcampaigns.EventQuality:
	case appcampaigns.EventStop:
		if c.From == "" {
			return fmt.Errorf("fake inbox: a stop without its sender: %w", shared.ErrInvalid)
		}
	default:
		return fmt.Errorf("fake inbox: kind %q: %w", c.Kind, shared.ErrInvalid)
	}
	if c.WABAID == "" || c.RefID == "" {
		return fmt.Errorf("fake inbox: a change without ids: %w", shared.ErrInvalid)
	}
	return nil
}

// Pending implements appcampaigns.Events: oldest first.
func (e *Events) Pending(ctx context.Context, limit int) ([]appcampaigns.Event, error) {
	t, err := tenant(ctx)
	if err != nil {
		return nil, err
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	var out []appcampaigns.Event
	for _, s := range e.events {
		if s.tenant == t && s.outcome == "" && len(out) < limit {
			out = append(out, s.event)
		}
	}
	return out, nil
}

// Done implements appcampaigns.Events: a pending event only, and a stop's
// number is erased.
func (e *Events) Done(ctx context.Context, id shared.ID, outcome appcampaigns.EventOutcome, _ time.Time) error {
	t, err := tenant(ctx)
	if err != nil {
		return err
	}
	if outcome != appcampaigns.EventApplied && outcome != appcampaigns.EventFailed {
		return fmt.Errorf("fake inbox: outcome %q: %w", outcome, shared.ErrInvalid)
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	for _, s := range e.events {
		if s.tenant == t && s.event.ID == id && s.outcome == "" {
			prev, from := s.outcome, s.event.Change.From
			sharedfake.OnRollback(ctx, func() {
				e.mu.Lock()
				s.outcome, s.event.Change.From = prev, from
				e.mu.Unlock()
			})
			s.outcome, s.event.Change.From = outcome, ""
			return nil
		}
	}
	return nil
}

// Outcome returns the stored event's outcome ("" pending) and whether it
// still holds a sender's number, for tests.
func (e *Events) Outcome(id shared.ID) (appcampaigns.EventOutcome, bool) {
	e.mu.Lock()
	defer e.mu.Unlock()
	for _, s := range e.events {
		if s.event.ID == id {
			return s.outcome, s.event.Change.From != ""
		}
	}
	return "", false
}
