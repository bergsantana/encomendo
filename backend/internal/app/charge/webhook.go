package charge

import "regexp"

// The webhook's intake (ADR 0039 section 5): POST
// /api/v1/webhooks/asaas/{accountRef} stores each event in the inbox of the
// store whose URL carries the reference, through the webhook functions of
// migration 0029, in an empty scope; the worker processes it later
// (InboxProcessor). These are the types the HTTP adapter and the Postgres
// adapter share for it; no use case sits between them, because the intake
// decides nothing: the database function checks the token's hash again and
// stores the event once.

// webhookRef is the shape of an account reference: what the
// SecretGenerator writes (256 bits in URL-safe base64, 43 characters), in
// the bounds the table and the webhook functions accept.
var webhookRef = regexp.MustCompile(`^[A-Za-z0-9_-]{22,64}$`)

// ValidWebhookRef reports whether ref has the shape of an account
// reference. A reference of another shape names no store, so the webhook
// refuses it without asking the database.
func ValidWebhookRef(ref string) bool { return webhookRef.MatchString(ref) }

// The bounds of what the inbox stores of an event (charge_events, 0029).
const (
	// MaxWebhookEventID is the longest provider event id stored.
	MaxWebhookEventID = 200
	// MaxWebhookEventType is the longest event type stored.
	MaxWebhookEventType = 100
	// MaxWebhookToken is the longest token the webhook function compares.
	MaxWebhookToken = 255
)

// WebhookDelivery is one webhook call as the HTTP adapter received it: the
// reference in its URL, the token in its asaas-access-token header, the
// event its body names and the body itself, stored as it came.
type WebhookDelivery struct {
	Ref   string
	Token Secret
	Event WebhookEvent
	Body  []byte
}

// WebhookOutcome is what became of a delivery.
type WebhookOutcome string

// The outcomes of a delivery.
const (
	// WebhookStored: the event is in the store's inbox.
	WebhookStored WebhookOutcome = "stored"
	// WebhookDuplicate: the store already had that event id; nothing changed.
	WebhookDuplicate WebhookOutcome = "duplicate"
	// WebhookRefused: no store's URL carries the reference, or the token is
	// not that store's. The caller learns no more.
	WebhookRefused WebhookOutcome = "refused"
)
