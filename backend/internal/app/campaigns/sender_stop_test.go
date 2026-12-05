package campaigns_test

import (
	"context"
	"testing"

	appcampaigns "github.com/bergsantana/encomendo/backend/internal/app/campaigns"
	"github.com/bergsantana/encomendo/backend/internal/app/campaigns/fake"
	"github.com/bergsantana/encomendo/backend/internal/domain/campaigns"
)

// hookedWhatsApp runs after once, after the first send Meta accepts.
type hookedWhatsApp struct {
	*fake.WhatsApp
	after func(ctx context.Context)
}

func (h *hookedWhatsApp) SendMarketing(ctx context.Context, access appcampaigns.Secret, phoneNumberID string, m appcampaigns.MarketingMessage) (string, error) {
	id, err := h.WhatsApp.SendMarketing(ctx, access, phoneNumberID, m)
	if h.after != nil {
		h.after(ctx)
		h.after = nil
	}
	return id, err
}

// states returns the campaign's recipients by state.
func (w *world) recipientStates(v appcampaigns.CampaignView) map[campaigns.RecipientState]int {
	out := map[campaigns.RecipientState]int{}
	for _, r := range w.recipients.All(storeA, v.ID) {
		out[r.State]++
	}
	return out
}

// A template Meta disabled mid-round cancels the campaign, and the people
// the round had claimed are not sent, never left waiting.
func TestSendDue_DisabledMidRoundLeavesNobodyWaiting(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.connect(fake.SignupCloud)
	v := w.sending("Oi {{1}}, chegou.", phoneMaria, phoneJoao)
	w.wa.Fail("SendMarketing", &appcampaigns.SendRefusal{Kind: appcampaigns.RefusedTemplateDisabled}, false)
	w.sendAll()
	if got := w.recipientStates(v); got[campaigns.RecipientNotSent] != 2 || len(got) != 1 {
		t.Errorf("states = %v, want everyone not sent", got)
	}
}

// "Cancelar envio" during a round stops it: the people not reached are not
// sent (ADR 0043, phase 5).
func TestSendDue_CancelDuringTheRound(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.connect(fake.SignupCloud)
	v := w.sending("Oi {{1}}, chegou.", phoneMaria, phoneJoao)
	hooked := &hookedWhatsApp{WhatsApp: w.wa}
	hooked.after = func(context.Context) {
		c, err := w.svc.Campaign(w.viewer(), v.ID)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.svc.CancelCampaign(w.owner(), appcampaigns.CancelInput{ID: v.ID, Version: c.Version}); err != nil {
			t.Fatal(err)
		}
	}
	res, err := w.build(hooked).SendDue(w.system(storeA))
	if err != nil || res.Sent != 1 || res.Held != "cancelled" {
		t.Fatalf("res = %+v, %v", res, err)
	}
	if got := w.recipientStates(v); got[campaigns.RecipientSent] != 1 || got[campaigns.RecipientNotSent] != 1 || len(got) != 2 {
		t.Errorf("states = %v", got)
	}
	if len(w.wa.Sends()) != 1 {
		t.Errorf("sent after the cancel: %d sends", len(w.wa.Sends()))
	}
}

// The round's deadline puts back the people not reached and still records
// the send Meta accepted: nobody is later failed unsent.
func TestSendDue_DeadlinePutsTheRestBack(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.connect(fake.SignupCloud)
	v := w.sending("Oi {{1}}, chegou.", phoneMaria, phoneJoao)
	ctx, cancel := context.WithCancel(w.system(storeA))
	hooked := &hookedWhatsApp{WhatsApp: w.wa, after: func(context.Context) { cancel() }}
	res, err := w.build(hooked).SendDue(ctx)
	if res.Sent != 1 || err == nil {
		t.Fatalf("res = %+v, %v; want one sent and the deadline", res, err)
	}
	if got := w.recipientStates(v); got[campaigns.RecipientSent] != 1 || got[campaigns.RecipientQueued] != 1 {
		t.Errorf("states = %v, want one sent and one queued again", got)
	}
}
