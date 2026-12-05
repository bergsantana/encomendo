// Package ratelimit holds what the HTTP adapter needs to limit requests
// (ADR 0021): the rules and their numbers, the Redis keys, the pseudonyms
// of emails and addresses, and how to find the client's IP behind the
// proxies. The count
// itself is adapter/redis.RateLimiter.
package ratelimit

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net/http"
	"time"

	"github.com/bergsantana/encomendo/backend/internal/domain/identity"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// Limiter counts one attempt under key and reports whether it is allowed,
// and if not, how long until it would be (adapter/redis.RateLimiter). It
// never fails the caller: a count it cannot make is allowed and logged
// (ADR 0021).
type Limiter interface {
	Allow(ctx context.Context, key string, limit int, window time.Duration) (ok bool, wait time.Duration)
}

// Rule is one limit: at most Limit attempts per Kind of key in any Window.
type Rule struct {
	Name   string
	Kind   string
	Limit  int
	Window time.Duration
}

// The kinds of key a rule counts on.
const (
	KindIP         = "ip"
	KindEmail      = "email"
	KindUser       = "user"
	KindStore      = "store"
	KindStoreEmail = "store-email"
	// KindPhone is a WhatsApp number typed at the store page's checkout.
	KindPhone = "phone"
	// KindClient is a client account (ADR 0033), never a staff user.
	KindClient = "client"
	// KindWebhookRef is the account reference of an Asaas webhook URL
	// (ADR 0039).
	KindWebhookRef = "webhook-ref"
	// KindAttempt is one online payment attempt (ADR 0039): the store page's
	// read-back of it asks Asaas, so it is counted per attempt.
	KindAttempt = "attempt"
)

// The staff rules of ADR 0021. Per-IP rules run in middleware.RateLimits;
// the others run in the handlers, after decoding or after authn. They are
// read only: nothing assigns them, and a test pins every number to the ADR.
var (
	SignUpByIP                  = Rule{Name: "signup", Kind: KindIP, Limit: 10, Window: time.Hour}
	SignUpByEmail               = Rule{Name: "signup", Kind: KindEmail, Limit: 5, Window: time.Hour}
	LogInByIP                   = Rule{Name: "login", Kind: KindIP, Limit: 60, Window: 10 * time.Minute}
	LogInByEmail                = Rule{Name: "login", Kind: KindEmail, Limit: 10, Window: 10 * time.Minute}
	RefreshByIP                 = Rule{Name: "refresh", Kind: KindIP, Limit: 300, Window: 10 * time.Minute}
	PasswordResetByIP           = Rule{Name: "password-reset", Kind: KindIP, Limit: 10, Window: time.Hour}
	PasswordResetByEmail        = Rule{Name: "password-reset", Kind: KindEmail, Limit: 5, Window: time.Hour}
	PasswordResetConfirmByIP    = Rule{Name: "password-reset-confirm", Kind: KindIP, Limit: 30, Window: 10 * time.Minute}
	PasswordResetConfirmByEmail = Rule{Name: "password-reset-confirm", Kind: KindEmail, Limit: 10, Window: 10 * time.Minute}
	InvitationPreviewByIP       = Rule{Name: "invitation-preview", Kind: KindIP, Limit: 60, Window: 10 * time.Minute}
	InvitationAcceptByIP        = Rule{Name: "invitation-accept", Kind: KindIP, Limit: 20, Window: 10 * time.Minute}
	CreateTenantByUser          = Rule{Name: "create-tenant", Kind: KindUser, Limit: 10, Window: 24 * time.Hour}
	InviteByStore               = Rule{Name: "invite", Kind: KindStore, Limit: 20, Window: 24 * time.Hour}
	InviteByUser                = Rule{Name: "invite", Kind: KindUser, Limit: 50, Window: 24 * time.Hour}
	InviteByStoreEmail          = Rule{Name: "invite", Kind: KindStoreEmail, Limit: 3, Window: 24 * time.Hour}
	PhotoUploadByUser           = Rule{Name: "photo-upload", Kind: KindUser, Limit: 30, Window: time.Minute}
	PhotoUploadByStore          = Rule{Name: "photo-upload", Kind: KindStore, Limit: 60, Window: time.Minute}
)

// The rules of the store page and client accounts (ADR 0033, added to ADR
// 0021's table in step 7.12). The per-IP halves run in middleware.RateLimits;
// the phone, client-account and recipient halves run in the handlers, and
// the per-email half of client-email-code in the use case.
var (
	// StorePageByIP covers the page, the catalog, a kit and the head
	// fragment.
	StorePageByIP      = Rule{Name: "store-page", Kind: KindIP, Limit: 600, Window: 10 * time.Minute}
	StoreQuoteByIP     = Rule{Name: "store-quote", Kind: KindIP, Limit: 120, Window: 10 * time.Minute}
	StoreOrderByIP     = Rule{Name: "store-order", Kind: KindIP, Limit: 10, Window: time.Hour}
	StoreOrderByPhone  = Rule{Name: "store-order", Kind: KindPhone, Limit: 5, Window: time.Hour}
	StoreTrackingByIP  = Rule{Name: "store-tracking", Kind: KindIP, Limit: 120, Window: 10 * time.Minute}
	StoreClaimByClient = Rule{Name: "store-claim", Kind: KindClient, Limit: 20, Window: 10 * time.Minute}
	// StoreConfirmationEmailByEmail is keyed on the recipient.
	StoreConfirmationEmailByEmail = Rule{Name: "store-confirmation-email", Kind: KindEmail, Limit: 3, Window: time.Hour}
	ClientEmailCodeByIP           = Rule{Name: "client-email-code", Kind: KindIP, Limit: 10, Window: time.Hour}
	// ClientEmailCodeByEmail is counted only by the use case's
	// CodeSendLimiter (adapter/redis), on both send paths ("Receber código"
	// and a Google sign-in that needs a code). A handler must never count it
	// too, or every code would spend two of the email's five.
	ClientEmailCodeByEmail       = Rule{Name: "client-email-code", Kind: KindEmail, Limit: 5, Window: time.Hour}
	ClientEmailCodeVerifyByIP    = Rule{Name: "client-email-code-verify", Kind: KindIP, Limit: 30, Window: 10 * time.Minute}
	ClientEmailCodeVerifyByEmail = Rule{Name: "client-email-code-verify", Kind: KindEmail, Limit: 10, Window: 10 * time.Minute}
	// ClientGoogleNonceByIP bounds the nonces one address can park in Redis,
	// ten minutes each.
	ClientGoogleNonceByIP = Rule{Name: "client-google-nonce", Kind: KindIP, Limit: 60, Window: 10 * time.Minute}
	ClientGoogleByIP      = Rule{Name: "client-google", Kind: KindIP, Limit: 60, Window: 10 * time.Minute}
	ClientRefreshByIP     = Rule{Name: "client-refresh", Kind: KindIP, Limit: 300, Window: 10 * time.Minute}
)

// The rules of online payments on the store page (ADR 0039, step 10.7).
// Creating a Pix code or a card payment makes calls to Asaas, so it is the
// tightest; reading the payment block and asking for a check is polled by the
// page every few seconds. The per-attempt rule runs in the use case's
// limiter, once per read-back of one attempt at Asaas.
var (
	StorePaymentByIP     = Rule{Name: "store-payment", Kind: KindIP, Limit: 20, Window: 10 * time.Minute}
	StorePaymentReadByIP = Rule{Name: "store-payment-read", Kind: KindIP, Limit: 300, Window: 10 * time.Minute}
	StoreChargeCheck     = Rule{Name: "store-charge-check", Kind: KindAttempt, Limit: 10, Window: time.Minute}
)

// The ceilings of ADR 0034, which amends ADR 0021: a rule on every route
// that had none. APIByIP runs in middleware.RateLimits.ByIPOnRefusal and
// counts only the requests authn refuses; the per-user and per-client
// rules run in middleware.RateLimits.ByPrincipal, after authn;
// SwitchTenantByIP, HealthByIP and StorePhotoByIP run in ByIP.
var (
	APIByIP = Rule{Name: "api-ip", Kind: KindIP, Limit: 300, Window: 10 * time.Minute}
	// SwitchTenantByIP counts every /auth/switch-tenant request. It has a
	// rule of its own, not APIByIP: a flood of junk tokens at the admin
	// routes must not block a signed-in member from "Trocar de loja".
	SwitchTenantByIP = Rule{Name: "switch-tenant", Kind: KindIP, Limit: 300, Window: 10 * time.Minute}
	// HealthByIP covers /healthz and /readyz, which nginx proxies publicly
	// and which ping Postgres and Redis.
	HealthByIP       = Rule{Name: "health", Kind: KindIP, Limit: 120, Window: time.Minute}
	AdminReadByUser  = Rule{Name: "admin-read", Kind: KindUser, Limit: 600, Window: time.Minute}
	AdminWriteByUser = Rule{Name: "admin-write", Kind: KindUser, Limit: 120, Window: time.Minute}
	// MeReadByClient and MeWriteByClient are keyed on the client account,
	// never on a staff user, so the two never share a count.
	MeReadByClient  = Rule{Name: "me-read", Kind: KindClient, Limit: 300, Window: time.Minute}
	MeWriteByClient = Rule{Name: "me-write", Kind: KindClient, Limit: 30, Window: time.Minute}
	// StorePhotoByIP replaces StorePageByIP on GET /api/v1/store/photos/{photoId}:
	// one store page loads dozens of photos, so the page's ceiling would
	// refuse a shopper on a busy catalog.
	StorePhotoByIP = Rule{Name: "store-photo", Kind: KindIP, Limit: 3000, Window: 10 * time.Minute}
)

// The rules of the Asaas webhook (ADR 0039 section 5), both counted by
// handler.AsaasWebhook: per IP on every request, before it reads the body,
// and per account reference on refusals only (a wrong token or an unknown
// reference), so a delivery with the store's token never meets it. They
// are high on purpose: every store's events come from Asaas's few
// addresses, and Asaas pauses a store's webhook queue after 15 failed
// deliveries, a 429 included, so a limit Asaas could meet (it redelivers a
// queue in a burst after an outage) would stop the store's events. They
// bound a flood from elsewhere; the read-back of lost webhooks covers a
// paused queue anyway.
var (
	WebhookByIP  = Rule{Name: "asaas-webhook", Kind: KindIP, Limit: 3000, Window: time.Minute}
	WebhookByRef = Rule{Name: "asaas-webhook-ref", Kind: KindWebhookRef, Limit: 600, Window: time.Minute}
)

// The rules of shipping (ADR 0038, amendment A7). StoreFreightByIP guards the
// store page's frete quote, which may reach Melhor Envio (the name store-quote
// already belongs to Monte o seu's quote); ShippingWebhookByIP is Melhor
// Envio's webhook, counted before the body is read and high for the reason
// WebhookByIP is; ShippingCallbackByIP is the OAuth callback, a browser
// navigation that a person makes once. The store's own budget of Melhor Envio
// quotes (melhor-envio-quote, 600 per 10 minutes) is counted by the use case,
// not by the router.
var (
	StoreFreightByIP     = Rule{Name: "store-freight", Kind: KindIP, Limit: 60, Window: 10 * time.Minute}
	ShippingWebhookByIP  = Rule{Name: "shipping-webhook", Kind: KindIP, Limit: 3000, Window: time.Minute}
	ShippingCallbackByIP = Rule{Name: "shipping-callback", Kind: KindIP, Limit: 30, Window: 10 * time.Minute}
)

// MetaCallbackByIP is the Meta login's callback (ADR 0043): like the Melhor
// Envio one, a browser navigation a person makes once.
var MetaCallbackByIP = Rule{Name: "meta-callback", Kind: KindIP, Limit: 30, Window: 10 * time.Minute}

// WhatsAppSignupByIP is "Conectar o WhatsApp" (ADR 0043, phase 5): its
// start and its completion, which a person makes once, like the Meta login's
// callback. It counts every request, before authn.
var WhatsAppSignupByIP = Rule{Name: "whatsapp-signup", Kind: KindIP, Limit: 30, Window: 10 * time.Minute}

// MetaWebhookByIP is Meta's webhook (ADR 0043, phase 3), counted before the
// body is read and high for the reason WebhookByIP is: Meta's deliveries
// come from a few addresses and batch up to 1000 changes.
var MetaWebhookByIP = Rule{Name: "meta-webhook", Kind: KindIP, Limit: 3000, Window: time.Minute}

// The rules of Configurações › Plano (ADR 0049 sections 6 and 10).
// BillingPayByUser is "Pagar" on an invoice, counted per Dono after authn
// and the store check: each call may create a payment at Asaas, and a
// person pays a few times a year, so 20 in 10 minutes leaves room for
// retries and the 12x choice while bounding what a stolen session could
// make Asaas do. BillingWebhookByIP is the parent account's webhook,
// counted before the token or the body is read and high for the reason
// WebhookByIP is: Asaas's deliveries come from a few addresses, and a
// paused queue would stop every store's invoices.
var (
	BillingPayByUser   = Rule{Name: "billing-pay", Kind: KindUser, Limit: 20, Window: 10 * time.Minute}
	BillingWebhookByIP = Rule{Name: "billing-webhook", Kind: KindIP, Limit: 3000, Window: time.Minute}
)

// ReadMethod reports whether method counts against a read ceiling: GET and
// HEAD do, every other method is a write (ADR 0034).
func ReadMethod(method string) bool {
	return method == http.MethodGet || method == http.MethodHead
}

// Rules returns every rule of ADR 0021 and ADR 0034, for checks that cover
// them all.
func Rules() []Rule {
	return []Rule{
		SignUpByIP, SignUpByEmail, LogInByIP, LogInByEmail, RefreshByIP,
		PasswordResetByIP, PasswordResetByEmail, PasswordResetConfirmByIP, PasswordResetConfirmByEmail,
		InvitationPreviewByIP, InvitationAcceptByIP, CreateTenantByUser,
		InviteByStore, InviteByUser, InviteByStoreEmail,
		PhotoUploadByUser, PhotoUploadByStore,
		StorePageByIP, StoreQuoteByIP, StoreOrderByIP, StoreOrderByPhone, StoreTrackingByIP,
		StoreClaimByClient, StoreConfirmationEmailByEmail,
		ClientEmailCodeByIP, ClientEmailCodeByEmail, ClientEmailCodeVerifyByIP, ClientEmailCodeVerifyByEmail,
		ClientGoogleNonceByIP, ClientGoogleByIP, ClientRefreshByIP,
		StorePaymentByIP, StorePaymentReadByIP, StoreChargeCheck,
		APIByIP, SwitchTenantByIP, HealthByIP, AdminReadByUser, AdminWriteByUser, MeReadByClient, MeWriteByClient, StorePhotoByIP,
		WebhookByIP, WebhookByRef,
		StoreFreightByIP, ShippingWebhookByIP, ShippingCallbackByIP, MetaCallbackByIP, MetaWebhookByIP,
		WhatsAppSignupByIP,
		BillingPayByUser, BillingWebhookByIP,
	}
}

// Key is the Redis key of rule for value: g:rl:{rule}:{kind}:{value}. Keys
// are global, because a limit is checked before or without a tenant.
func (r Rule) Key(value string) string {
	return "g:rl:" + r.Name + ":" + r.Kind + ":" + value
}

// pseudonymLabel separates the pseudonym key from the reset-code key it is
// derived from, so the two uses stay apart (ADR 0021).
const pseudonymLabel = "encomendo rate-limit email v1"

// DerivePseudonymKey derives the pseudonym key from the reset-code key:
// HMAC-SHA256(resetCodeKey, label). It needs no secret of its own.
func DerivePseudonymKey(resetCodeKey []byte) []byte {
	m := hmac.New(sha256.New, resetCodeKey)
	m.Write([]byte(pseudonymLabel))
	return m.Sum(nil)
}

// MinKeyLength is the shortest key Pseudonyms accepts: shorter, and an HMAC
// of a known address list could be brute-forced.
const MinKeyLength = 32

// Pseudonyms turns emails and IP addresses into the values of keys, so
// neither sits in Redis in clear (ADR 0021). Each value is an HMAC-SHA256
// under a server key, in hex, with the kind of value mixed in so an email
// and an address never share one.
type Pseudonyms struct {
	key []byte
}

// NewPseudonyms returns the pseudonyms keyed with key, which step 2.6
// derives from the reset-code HMAC key. It returns an error for a key under
// MinKeyLength bytes: an empty key would make the HMAC a plain hash that a
// list of addresses reverses.
func NewPseudonyms(key []byte) (Pseudonyms, error) {
	if len(key) < MinKeyLength {
		return Pseudonyms{}, fmt.Errorf("ratelimit: the pseudonym key needs at least %d bytes, got %d", MinKeyLength, len(key))
	}
	return Pseudonyms{key: append([]byte(nil), key...)}, nil
}

// IsZero reports whether p is the zero Pseudonyms, which has no key.
func (p Pseudonyms) IsZero() bool { return len(p.key) == 0 }

// Email returns the value for email, from its lower-cased key, so changing
// the case of an email never buys more attempts (ADR 0010).
func (p Pseudonyms) Email(email identity.Email) string { return p.of("email", email.Key()) }

// StoreEmail returns the value of a store-and-email key.
func (p Pseudonyms) StoreEmail(store shared.TenantID, email identity.Email) string {
	return store.String() + ":" + p.Email(email)
}

// IP returns the value for a client address as ClientIP.Value gives it:
// 64 lower-case hex digits, the form the client sign-in budgets take
// (appidentity.VerifyCodeInput.ClientIP).
func (p Pseudonyms) IP(value string) string { return p.of("ip", value) }

// Phone returns the value for a WhatsApp number as the store page's
// checkout validated it, so no client's number sits in Redis in clear.
func (p Pseudonyms) Phone(phone string) string { return p.of("phone", phone) }

// WebhookRef returns the value for the account reference of a webhook URL,
// so no reference sits in Redis in clear.
func (p Pseudonyms) WebhookRef(ref string) string { return p.of("webhook-ref", ref) }

// Client returns the value for a client account. Its id is no secret, but
// the pseudonym keeps every key the same shape.
func (p Pseudonyms) Client(id shared.ClientAccountID) string { return p.of("client", id.String()) }

func (p Pseudonyms) of(kind, value string) string {
	m := hmac.New(sha256.New, p.key)
	m.Write([]byte(kind))
	m.Write([]byte{0})
	m.Write([]byte(value))
	return hex.EncodeToString(m.Sum(nil))
}
