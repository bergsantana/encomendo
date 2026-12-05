package campaigns_test

import (
	"context"
	"testing"
	"time"

	"github.com/bergsantana/encomendo/backend/internal/app/campaigns/fake"
	"github.com/bergsantana/encomendo/backend/internal/domain/campaigns"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

const day = 24 * time.Hour

// holdForBilling makes the sending campaign wait on a missing payment method.
func (w *world) holdForBilling(s fake.Signup) {
	w.t.Helper()
	no := false
	w.wa.SetBilling(s.WABAID, &no)
	if res := w.sendAll(); res.Held != string(campaigns.IssueBilling) {
		w.t.Fatalf("not held: %+v", res)
	}
}

func (w *world) cancelStalled() bool {
	w.t.Helper()
	ok, err := w.svc.CancelStalled(w.system(storeA))
	if err != nil {
		w.t.Fatal(err)
	}
	return ok
}

// A campaign held for good is cancelled after 30 days without progress, and
// its people then reach the 30-day erasure (ADR 0043, phase 5).
func TestCancelStalled_HeldCampaign(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	s := w.connect(fake.SignupCloud)
	v := w.sending("Oi {{1}}, chegou.", phoneMaria, phoneJoao)
	w.holdForBilling(s)

	w.clock.Advance(29 * day)
	if w.cancelStalled() || w.campaign(v.ID).Status() != campaigns.CampaignSending {
		t.Fatal("cancelled after 29 days")
	}
	w.clock.Advance(2 * day)
	if !w.cancelStalled() {
		t.Fatal("not cancelled after 31 days")
	}
	c := w.campaign(v.ID)
	if c.Status() != campaigns.CampaignCancelled || c.CancelReason() != campaigns.CancelStalled ||
		!c.CancelledBy().IsZero() || !c.FinishedAt().Equal(w.clock.Now()) || c.Issue() != campaigns.IssueNone {
		t.Errorf("campaign = %+v", c.Record())
	}
	if got := w.recipientStates(v); got[campaigns.RecipientNotSent] != 2 || len(got) != 1 {
		t.Errorf("states = %v, want everyone not sent", got)
	}
	if w.cancelStalled() {
		t.Error("a cancelled campaign was cancelled again")
	}

	if n, err := w.svc.EraseRecipients(w.system(storeA)); err != nil || n != 0 {
		t.Fatalf("erased at once = %d, %v", n, err)
	}
	w.clock.Advance(campaigns.RecipientsKeptFor + time.Hour)
	if n, err := w.svc.EraseRecipients(w.system(storeA)); err != nil || n != 2 {
		t.Errorf("erased after 30 days = %d, %v", n, err)
	}
}

// The last person sent resets the clock; the start counts when nobody was
// sent.
func TestCancelStalled_ProgressResetsTheClock(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.connect(fake.SignupCloud)
	v := w.sending("Oi {{1}}, chegou.", phoneMaria, phoneJoao)
	w.clock.Advance(20 * day)
	sendOne(t, w, v.ID)

	w.clock.Advance(29 * day) // 49 days since the start, 29 since the last send
	if w.cancelStalled() {
		t.Fatal("cancelled 29 days after the last send")
	}
	w.clock.Advance(2 * day)
	if !w.cancelStalled() {
		t.Fatal("not cancelled 31 days after the last send")
	}
	got := w.recipientStates(v)
	if got[campaigns.RecipientSent] != 1 || got[campaigns.RecipientNotSent] != 1 {
		t.Errorf("states = %v, want one sent and one not sent", got)
	}
}

// sendOne records one person of the campaign as sent now, as a round does.
func sendOne(t *testing.T, w *world, id shared.ID) {
	t.Helper()
	w.inTx(w.system(storeA), func(ctx context.Context) error {
		claims, err := w.recipients.Claim(ctx, id, 1, w.clock.Now())
		if err != nil || len(claims) != 1 {
			t.Fatalf("claim = %v, %v", claims, err)
		}
		return w.recipients.Sent(ctx, claims[0].ID, "wamid.one", w.clock.Now())
	})
}

func TestCancelStalled_Guards(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	if w.cancelStalled() {
		t.Error("cancelled with no campaign")
	}
	if _, err := w.svc.CancelStalled(w.owner()); err == nil {
		t.Error("a staff scope cancelled")
	}
	w.connect(fake.SignupCloud)
	v := w.sending("Oi {{1}}, chegou.", phoneMaria)
	w.sendAll() // sent to everyone: the campaign is sent
	w.clock.Advance(60 * day)
	if w.cancelStalled() || w.campaign(v.ID).Status() != campaigns.CampaignSent {
		t.Error("a sent campaign was cancelled")
	}
}
