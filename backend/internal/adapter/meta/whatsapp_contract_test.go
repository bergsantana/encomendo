package meta_test

import (
	"testing"

	"github.com/bergsantana/encomendo/backend/internal/adapter/meta"
	"github.com/bergsantana/encomendo/backend/internal/adapter/meta/metafake"
	"github.com/bergsantana/encomendo/backend/test/contract/campaignsports"
)

// The WhatsApp adapter over the fake Meta passes the WhatsApp port's
// contract, the same suite as app/campaigns/fake.
func TestWhatsApp_Contract(t *testing.T) {
	t.Parallel()
	campaignsports.RunWhatsApp(t, func(t *testing.T) campaignsports.WhatsAppHarness {
		c, fake := newClient(t)
		return campaignsports.WhatsAppHarness{
			WhatsApp: meta.NewWhatsApp(c),
			Signup: func(_ *testing.T, kind string) campaignsports.SignupIDs {
				s := fake.IssueSignup(metafake.SignupKind(kind))
				return campaignsports.SignupIDs{Code: s.Code, WABAID: s.WABAID, PhoneNumberID: s.PhoneNumberID, Phone: s.Phone}
			},
			Review: func(t *testing.T, id, event, reason string) {
				if _, err := fake.ReviewTemplate(t.Context(), id, event, reason); err != nil {
					t.Fatal(err)
				}
			},
			Revoke: func(*testing.T) { fake.RevokeAll() },
			Sent: func(*testing.T) []campaignsports.SentMessage {
				var out []campaignsports.SentMessage
				for _, s := range fake.WhatsAppSends() {
					out = append(out, campaignsports.SentMessage{MessageID: s.MessageID, To: s.To, Template: s.Template, FirstName: s.FirstName})
				}
				return out
			},
			NotOnWhatsApp: metafake.PhoneNotOnWhatsApp, StoppedOffers: metafake.PhoneStoppedOffers, PersonLimit: metafake.PhonePersonLimit,
		}
	})
}
