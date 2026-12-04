package leadsports

import (
	"context"
	"testing"
	"time"

	appleads "github.com/bergsantana/encomendo/backend/internal/app/leads"
	appshared "github.com/bergsantana/encomendo/backend/internal/app/shared"
)

// EventsHarness is the Meta webhook's inbox, both sides, with what the
// suite needs around it.
type EventsHarness struct {
	Inbox  appleads.WebhookInbox
	Events appleads.Events
	Tx     appshared.TxManager
	// NewStore returns a new store with a staff user.
	NewStore func(t *testing.T) Store
	// Connect connects the store to a new Page and returns its id.
	Connect func(t *testing.T, s Store) string
	// NewMetaID returns a new id at Meta (digits).
	NewMetaID func() string
	Now       func() time.Time
}

// RunEvents runs the contract of the inbox: a change is stored once for the
// store of its Page and dropped for a Page of no store; the webhook side
// runs only in an empty scope; the store's system scope reads its own
// pending events, oldest first, and marks them; another store reads none.
func RunEvents(t *testing.T, fresh func(t *testing.T) EventsHarness) {
	t.Helper()
	t.Run("the inbox's contract", func(t *testing.T) {
		t.Parallel()
		h := fresh(t)
		s, other := h.NewStore(t), h.NewStore(t)
		page := h.Connect(t, s)
		h.Connect(t, other)
		ctx := context.Background()
		c := appleads.Change{PageID: page, LeadgenID: h.NewMetaID(), FormID: h.NewMetaID(), CreatedAt: h.Now()}
		for _, want := range []appleads.WebhookOutcome{appleads.WebhookStored, appleads.WebhookDuplicate} {
			if got, err := h.Inbox.Store(ctx, c); err != nil || got != want {
				t.Fatalf("Store = %s, %v; want %s", got, err, want)
			}
		}
		if got, err := h.Inbox.Store(ctx, appleads.Change{PageID: h.NewMetaID(), LeadgenID: h.NewMetaID()}); err != nil || got != appleads.WebhookUnknown {
			t.Errorf("a Page of no store: %s, %v", got, err)
		}
		if _, err := h.Inbox.Store(appshared.WithScope(ctx, s.staff()), c); err == nil {
			t.Error("the webhook side ran in a staff scope")
		}
		pending := func(st Store) []appleads.Event {
			var out []appleads.Event
			err := h.Tx.WithinTx(appshared.WithScope(ctx, st.system()), func(ctx context.Context) error {
				var err error
				out, err = h.Events.Pending(ctx, 10)
				return err
			})
			if err != nil {
				t.Fatal(err)
			}
			return out
		}
		got := pending(s)
		if len(got) != 1 || got[0].LeadgenID != c.LeadgenID || got[0].FormID != c.FormID || len(pending(other)) != 0 {
			t.Fatalf("pending = %+v, another store's %d", got, len(pending(other)))
		}
		err := h.Tx.WithinTx(appshared.WithScope(ctx, s.system()), func(ctx context.Context) error {
			return h.Events.Done(ctx, got[0].ID, appleads.EventFailed, h.Now())
		})
		if err != nil || len(pending(s)) != 0 {
			t.Errorf("after Done: %v, %d pending", err, len(pending(s)))
		}
	})
}
