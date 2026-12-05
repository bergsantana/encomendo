package campaignsports

import (
	"context"
	"errors"
	"testing"
	"time"

	appcampaigns "github.com/bergsantana/encomendo/backend/internal/app/campaigns"
	appshared "github.com/bergsantana/encomendo/backend/internal/app/shared"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// EventCases are the contract of the WhatsApp inbox: appcampaigns.WebhookInbox
// and appcampaigns.Events.
var EventCases = []suiteCase{
	{"a change is stored once for the store of its account", eventsInbox},
	{"the worker reads its store's events, marks them and erases a stop's number", eventsWorker},
}

func eventsInbox(t *testing.T, h Harness) {
	s := h.NewStore(t)
	a := h.connect(t, s)
	ctx := context.Background()
	at := h.Now().Add(-time.Minute)
	msg := "wamid." + h.NewMetaID()
	changes := []appcampaigns.Change{
		{WABAID: a.WABAID(), Kind: appcampaigns.EventMessageStatus, RefID: msg, Status: "delivered", OccurredAt: at},
		{WABAID: a.WABAID(), Kind: appcampaigns.EventMessageStatus, RefID: msg, Status: "read", OccurredAt: at},
		{WABAID: a.WABAID(), Kind: appcampaigns.EventStop, RefID: "wamid." + h.NewMetaID(), From: "5519988887777", OccurredAt: at},
		{WABAID: a.WABAID(), Kind: appcampaigns.EventTemplateStatus, RefID: h.NewMetaID(), Status: "APPROVED", OccurredAt: at},
		{WABAID: a.WABAID(), Kind: appcampaigns.EventQuality, RefID: h.NewMetaID(), Status: "UPGRADE", OccurredAt: at},
	}
	for _, c := range changes {
		for _, want := range []appcampaigns.WebhookOutcome{appcampaigns.WebhookStored, appcampaigns.WebhookDuplicate} {
			if got, err := h.Inbox.Store(ctx, c); err != nil || got != want {
				t.Fatalf("Store(%s %s) = %s, %v; want %s", c.Kind, c.Status, got, err, want)
			}
		}
	}
	unknown := changes[0]
	unknown.WABAID = h.NewMetaID()
	if got, err := h.Inbox.Store(ctx, unknown); err != nil || got != appcampaigns.WebhookUnknown {
		t.Errorf("an account of no store: %s, %v", got, err)
	}
	bad := changes[2]
	bad.From = ""
	if _, err := h.Inbox.Store(ctx, bad); !errors.Is(err, shared.ErrInvalid) {
		t.Errorf("a stop without its sender: %v", err)
	}
	if _, err := h.Inbox.Store(appshared.WithScope(ctx, s.staff()), changes[0]); err == nil {
		t.Error("the webhook side ran in a staff scope")
	}
	if got := h.pending(t, s); len(got) != len(changes) {
		t.Errorf("pending = %d, want %d", len(got), len(changes))
	}
}

func (h Harness) pending(t *testing.T, s Store) []appcampaigns.Event {
	t.Helper()
	var out []appcampaigns.Event
	h.must(t, s.system(), func(ctx context.Context) error {
		var err error
		out, err = h.Events.Pending(ctx, 50)
		return err
	})
	return out
}

func eventsWorker(t *testing.T, h Harness) {
	s, other := h.NewStore(t), h.NewStore(t)
	a := h.connect(t, s)
	h.connect(t, other)
	ctx := context.Background()
	at := h.Now().Add(-time.Minute)
	stop := appcampaigns.Change{WABAID: a.WABAID(), Kind: appcampaigns.EventStop, RefID: "wamid." + h.NewMetaID(), From: "5519988887777", OccurredAt: at}
	status := appcampaigns.Change{WABAID: a.WABAID(), Kind: appcampaigns.EventMessageStatus, RefID: "wamid." + h.NewMetaID(), Status: "failed", ErrorCode: 131050, OccurredAt: at}
	for _, c := range []appcampaigns.Change{stop, status} {
		if _, err := h.Inbox.Store(ctx, c); err != nil {
			t.Fatal(err)
		}
	}
	got := h.pending(t, s)
	if len(got) != 2 || got[0].Change.Kind != appcampaigns.EventStop || got[0].Change.From != stop.From ||
		got[0].Change.RefID != stop.RefID || got[1].Change.ErrorCode != 131050 || got[1].Change.Status != "failed" ||
		!got[1].Change.OccurredAt.Equal(at) || got[0].ReceivedAt.IsZero() {
		t.Fatalf("pending = %+v", got)
	}
	if others := h.pending(t, other); len(others) != 0 {
		t.Errorf("another store reads %d events", len(others))
	}
	h.must(t, s.system(), func(ctx context.Context) error {
		if err := h.Events.Done(ctx, got[0].ID, appcampaigns.EventApplied, h.Now()); err != nil {
			return err
		}
		return h.Events.Done(ctx, got[1].ID, appcampaigns.EventFailed, h.Now())
	})
	if left := h.pending(t, s); len(left) != 0 {
		t.Errorf("pending after Done = %d", len(left))
	}
	if err := h.in(s.system(), func(ctx context.Context) error {
		return h.Events.Done(ctx, got[0].ID, "lost", h.Now())
	}); !errors.Is(err, shared.ErrInvalid) {
		t.Errorf("an unknown outcome: %v", err)
	}
	if err := h.in(s.page(), func(ctx context.Context) error { _, err := h.Events.Pending(ctx, 10); return err }); err == nil {
		t.Error("the store page read the inbox")
	}
}
