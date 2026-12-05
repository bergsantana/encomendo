package campaignsports

import (
	"testing"

	"github.com/bergsantana/encomendo/backend/internal/app/campaigns/fake"
	"github.com/bergsantana/encomendo/backend/internal/domain/campaigns"
)

// The WhatsApp fake the use case tests rely on passes the same suite as
// adapter/meta over metafake.
func TestFakeWhatsApp_Contract(t *testing.T) {
	t.Parallel()
	RunWhatsApp(t, func(*testing.T) WhatsAppHarness {
		wa := fake.NewWhatsApp()
		events := map[string]campaigns.TemplateStatus{
			"APPROVED": campaigns.TemplateApproved, "REJECTED": campaigns.TemplateRejected,
			"PAUSED": campaigns.TemplatePaused, "DISABLED": campaigns.TemplateDisabled,
		}
		return WhatsAppHarness{
			WhatsApp: wa,
			Signup: func(_ *testing.T, kind string) SignupIDs {
				s := wa.IssueSignup(fake.SignupKind(kind))
				return SignupIDs{Code: s.Code, WABAID: s.WABAID, PhoneNumberID: s.PhoneNumberID, Phone: s.Phone}
			},
			Review: func(t *testing.T, id, event, reason string) {
				if err := wa.Review(id, events[event], reason); err != nil {
					t.Fatal(err)
				}
			},
			Revoke: func(*testing.T) { wa.Revoke() },
			Sent: func(*testing.T) []SentMessage {
				var out []SentMessage
				for _, s := range wa.Sends() {
					out = append(out, SentMessage{MessageID: s.MessageID, To: s.Message.To, Template: s.Message.TemplateName,
						FirstName: s.Message.FirstName})
				}
				return out
			},
			NotOnWhatsApp: fake.PhoneNotOnWhatsApp, StoppedOffers: fake.PhoneStoppedOffers, PersonLimit: fake.PhonePersonLimit,
		}
	})
}
