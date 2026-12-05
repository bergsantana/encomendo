package campaigns

import (
	"errors"
	"fmt"

	"github.com/bergsantana/encomendo/backend/internal/domain/campaigns"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// Errors of the campaigns use cases. Each matches one shared sentinel, so
// the API maps it without knowing the context; the HTTP adapter gives the
// ones with a code of their own their code (docs/api/openapi.yaml,
// CampaignConflict).
var (
	// ErrCampaignsOff means WhatsApp campaigns are not served: META_ENABLED
	// is off or META_WHATSAPP_CONFIG_ID is empty (404).
	ErrCampaignsOff = fmt.Errorf("campaigns: WhatsApp campaigns are off: %w", shared.ErrNotFound)
	// ErrNotConnected means the store has no WhatsApp account (409
	// whatsapp_not_connected).
	ErrNotConnected = fmt.Errorf("campaigns: the store has no WhatsApp account: %w", shared.ErrConflict)
	// ErrNumberTaken means another store has the WhatsApp account or
	// number. It is a ValidationError on phoneNumberId.
	ErrNumberTaken error = shared.NewValidationError(shared.FieldError{
		Field: "phoneNumberId", Message: "Este número de WhatsApp já está conectado a outra loja do Encomendo.",
	})
	// ErrSignupExpired is a state that is unknown, used, older than
	// SignupTTL, or of another store or user. A ValidationError on state.
	ErrSignupExpired error = shared.NewValidationError(shared.FieldError{
		Field: "state", Message: "O tempo para conectar acabou. Tente de novo.",
	})
	// ErrTemplateNotFound means the store has no such template.
	ErrTemplateNotFound = fmt.Errorf("campaigns: template not found: %w", shared.ErrNotFound)
	// ErrCampaignNotFound means the store has no such campaign.
	ErrCampaignNotFound = fmt.Errorf("campaigns: campaign not found: %w", shared.ErrNotFound)
	// ErrPersonNotFound means the store has no such customer or
	// Interessado.
	ErrPersonNotFound = fmt.Errorf("campaigns: customer or lead not found: %w", shared.ErrNotFound)
	// ErrLeadErased means the Interessado's data were erased (409
	// lead_anonymized); app/leads' own sentinel is not imported here.
	ErrLeadErased = fmt.Errorf("campaigns: the lead's data were erased: %w", shared.ErrConflict)
	// ErrConsentOpen means an aceite is already open for the number.
	ErrConsentOpen = fmt.Errorf("campaigns: an aceite is already open for the number: %w", shared.ErrConflict)
	// ErrCampaignSending means another campaign of the store is sending
	// (409 campaign_sending).
	ErrCampaignSending = fmt.Errorf("campaigns: another campaign is sending: %w", shared.ErrConflict)
	// ErrStoreNotPublished means a template with a button while the store
	// page is off the air (409 store_not_published).
	ErrStoreNotPublished = fmt.Errorf("campaigns: the store page is not published: %w", shared.ErrConflict)
	// ErrTargetGone means a button's item or kit is not the store's.
	ErrTargetGone = fmt.Errorf("campaigns: the button's target is not in the catalog: %w", shared.ErrInvalid)
	// ErrIdempotencyKeyRequired means a create or send came without an
	// Idempotency-Key (400 idempotency_key_missing).
	ErrIdempotencyKeyRequired = fmt.Errorf("campaigns: idempotency key required: %w", shared.ErrInvalid)
)

// Errors a Meta port returns. An adapter wraps one of these around its own
// detail, and never puts a token or a number in the text.
var (
	// ErrWhatsAppUnavailable means Meta timed out, refused the connection or
	// answered 5xx: for a send, the answer was lost and the message may have
	// gone. It matches shared.ErrUnavailable.
	ErrWhatsAppUnavailable = fmt.Errorf("meta whatsapp: unavailable: %w", shared.ErrUnavailable)
	// ErrWhatsAppBusy means Meta refused for its rate or throughput limits,
	// before doing anything. It matches shared.ErrUnavailable.
	ErrWhatsAppBusy = fmt.Errorf("meta whatsapp: rate limit reached: %w", shared.ErrUnavailable)
	// ErrWhatsAppUnauthorized means Meta refused the token. It matches no
	// shared sentinel on purpose: the store's token being refused is never
	// the user's own session failing (401).
	ErrWhatsAppUnauthorized = errors.New("meta whatsapp: token refused")
)

// The titles of the refusals (docs/api/openapi.yaml).
const (
	MsgUnavailable     = "Não foi possível falar com a Meta agora. Tente de novo em instantes."
	MsgSignupRefused   = "Não foi possível conectar o WhatsApp. Tente de novo."
	MsgTemplateRefused = "A Meta recusou o modelo. Confira o texto e tente de novo."
	MsgNotConnected    = "Conecte o WhatsApp em Configurações › Anúncios."
	MsgCampaignSending = "Outra campanha está sendo enviada. Espere terminar ou cancele-a."
	MsgAudienceChanged = "O número de pessoas mudou. Confira e envie de novo."
	MsgTemplateInUse   = "Este modelo está em uma campanha em rascunho ou em envio. Troque o modelo da campanha ou cancele-a antes."
	MsgStoreNotOnAir   = "Publique a página da loja antes de criar um modelo com botão."
	MsgCampaignChanged = "Esta campanha mudou. Recarregue e tente de novo."
	MsgAlreadySent     = "Esta campanha já foi enviada."
	MsgOnlyDrafts      = "Só um rascunho pode ser excluído."
	MsgOnlySending     = "Só uma campanha em envio pode ser cancelada."
	MsgNobody          = "Não há ninguém com aceite para receber esta campanha."
	MsgOtherAccount    = "Este modelo é de outra conta do WhatsApp."
	MsgItemNotOnPage   = "Este item não aparece na página da loja."
	MsgKitNotOnPage    = "Este kit não aparece na página da loja."
)

// Refusal is Meta saying no to a request it understood. Message is Meta's
// own text, for the logs only. It matches shared.ErrInvalid.
type Refusal struct {
	Code    int
	Subcode int
	Message string
}

// Error describes the refusal; it holds no token.
func (e *Refusal) Error() string {
	return fmt.Sprintf("meta whatsapp: refused (code %d, subcode %d): %s", e.Code, e.Subcode, e.Message)
}

// Unwrap makes errors.Is(err, shared.ErrInvalid) true.
func (e *Refusal) Unwrap() error { return shared.ErrInvalid }

// SendRefusalKind is a refusal of a marketing message the sender acts on.
type SendRefusalKind string

// The kinds (adapter/meta maps Meta's error codes; checked in phase 6).
const (
	// The person: the message failed for them, and the campaign goes on.
	RefusedNotOnWhatsApp SendRefusalKind = "not_on_whatsapp"
	RefusedStoppedOffers SendRefusalKind = "stopped_offers"
	RefusedPersonLimit   SendRefusalKind = "meta_limit"
	// The account or the template: nothing was sent, and the campaign
	// waits or stops.
	RefusedBilling          SendRefusalKind = "billing"
	RefusedDailyLimit       SendRefusalKind = "daily_limit"
	RefusedTemplatePaused   SendRefusalKind = "template_paused"
	RefusedTemplateDisabled SendRefusalKind = "template_disabled"
)

// SendRefusal is Meta refusing one marketing message for a reason the
// campaign acts on. It matches shared.ErrInvalid.
type SendRefusal struct {
	Kind SendRefusalKind
	Code int
}

// Error describes the refusal.
func (e *SendRefusal) Error() string {
	return fmt.Sprintf("meta whatsapp: send refused (%s, code %d)", e.Kind, e.Code)
}

// Unwrap makes errors.Is(err, shared.ErrInvalid) true.
func (e *SendRefusal) Unwrap() error { return shared.ErrInvalid }

// failure returns the recipient's failure kind of a refusal about the
// person, and false for one about the account or the template.
func (e *SendRefusal) failure() (campaigns.FailureKind, bool) {
	switch e.Kind {
	case RefusedNotOnWhatsApp:
		return campaigns.FailureNotOnWhatsApp, true
	case RefusedStoppedOffers:
		return campaigns.FailureStoppedOffers, true
	case RefusedPersonLimit:
		return campaigns.FailureMetaLimit, true
	}
	return "", false
}

// ProviderRefusedError is Meta refusing a signup or a template (422
// provider_refused), with the title the store reads; Meta's own text stays
// in Err, for the logs.
type ProviderRefusedError struct {
	Title string
	Err   error
}

// Error describes the refusal; it holds no token.
func (e *ProviderRefusedError) Error() string { return "campaigns: " + e.Title + ": " + e.Err.Error() }

// Unwrap returns Meta's refusal.
func (e *ProviderRefusedError) Unwrap() error { return e.Err }

// MoveRefusedError is an action the campaign's status does not allow, with
// the title that names it (409 invalid_transition). It matches
// campaigns.ErrInvalidTransition.
type MoveRefusedError struct{ Title string }

// Error returns the title.
func (e *MoveRefusedError) Error() string { return "campaigns: " + e.Title }

// Unwrap makes errors.Is(err, campaigns.ErrInvalidTransition) true.
func (e *MoveRefusedError) Unwrap() error { return campaigns.ErrInvalidTransition }

// TemplateInUseError is a template a draft or sending campaign uses (409
// template_in_use); Campaigns names them. It matches shared.ErrConflict.
type TemplateInUseError struct{ Campaigns []Ref }

// Error describes the refusal.
func (e *TemplateInUseError) Error() string {
	return fmt.Sprintf("campaigns: the template is used by %d campaigns", len(e.Campaigns))
}

// Unwrap makes errors.Is(err, shared.ErrConflict) true.
func (e *TemplateInUseError) Unwrap() error { return shared.ErrConflict }

// AudienceChangedError is a send whose recount differs from what the Dono
// or Admin confirmed (409 audience_changed); Preview is the new count and
// cost. It matches shared.ErrConflict.
type AudienceChangedError struct{ Preview PreviewView }

// Error describes the refusal.
func (e *AudienceChangedError) Error() string {
	return fmt.Sprintf("campaigns: the audience is now %d people", e.Preview.Count.Recipients())
}

// Unwrap makes errors.Is(err, shared.ErrConflict) true.
func (e *AudienceChangedError) Unwrap() error { return shared.ErrConflict }
