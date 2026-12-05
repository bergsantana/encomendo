package campaigns

import (
	"strings"
	"time"
	"unicode/utf8"

	"github.com/bergsantana/encomendo/backend/internal/domain/ads"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// AccountState is the health of the store's WhatsApp account. A store with
// no account has none: "Desconectar" deletes the row.
type AccountState string

// The states of an account.
const (
	AccountConnected      AccountState = "connected"
	AccountNeedsReconnect AccountState = "needs_reconnect"
)

// NameStatus is Meta's review of the number's display name.
type NameStatus string

// The display name's reviews.
const (
	NameApproved NameStatus = "approved"
	NamePending  NameStatus = "pending"
	NameRejected NameStatus = "rejected"
)

// Quality is Meta's rating of the number.
type Quality string

// The ratings: "Alta", "Média", "Baixa", "Sem avaliação ainda".
const (
	QualityHigh    Quality = "high"
	QualityMedium  Quality = "medium"
	QualityLow     Quality = "low"
	QualityUnknown Quality = "unknown"
)

// MaxDisplayName is the longest display name kept.
const MaxDisplayName = 200

// NumberInfo is what Meta says of the store's number: the number itself,
// the display name and its review, the quality, how many people the
// business may reach per 24 hours (0 for no limit) and whether the account
// has a payment method (nil when Meta does not say).
type NumberInfo struct {
	Phone          string
	DisplayName    string
	NameStatus     NameStatus
	Quality        Quality
	MessagingLimit int
	BillingReady   *bool
}

// normalized checks info, cutting the display name and reading unknown
// reviews and ratings as pending and unknown. A phone that is no Brazilian
// WhatsApp number or a negative limit is a ValidationError.
func (i NumberInfo) normalized() (NumberInfo, error) {
	if !validPhone(i.Phone) || i.MessagingLimit < 0 {
		return NumberInfo{}, fieldError("phoneNumberId", "Este número não é um WhatsApp do Brasil.")
	}
	i.DisplayName = cut(strings.TrimSpace(i.DisplayName), MaxDisplayName)
	switch i.NameStatus {
	case NameApproved, NamePending, NameRejected:
	default:
		i.NameStatus = NamePending
	}
	switch i.Quality {
	case QualityHigh, QualityMedium, QualityLow, QualityUnknown:
	default:
		i.Quality = QualityUnknown
	}
	if i.BillingReady != nil {
		b := *i.BillingReady
		i.BillingReady = &b
	}
	return i, nil
}

// AccountSpec is a WhatsApp account Embedded Signup connected: the ids Meta
// confirmed, the sealed token, the number and whether it came with the
// WhatsApp Business app (coexistence).
type AccountSpec struct {
	TenantID      shared.TenantID
	WABAID        string
	PhoneNumberID string
	Token         ads.Sealed
	Info          NumberInfo
	Coexistence   bool
	By            shared.UserID
	Now           time.Time
}

// Account is the store's WhatsApp Business account for campaigns (ADR
// 0043, phase 5): one per store, its number unique across stores, so a
// webhook names one store.
type Account struct {
	tenantID      shared.TenantID
	state         AccountState
	wabaID        string
	phoneNumberID string
	token         ads.Sealed
	info          NumberInfo
	coexistence   bool
	connectedBy   shared.UserID
	connectedAt   time.Time
	checkedAt     time.Time
	version       int
}

// Connect makes the account, connected, at version 0. It returns a
// ValidationError on phoneNumberId for ids that are not Meta's or a number
// that is no Brazilian WhatsApp, and on id for a missing store, member or
// sealed token.
func Connect(spec AccountSpec) (*Account, error) {
	if spec.TenantID.IsZero() || spec.By.IsZero() || !spec.Token.Valid() || spec.Now.IsZero() {
		return nil, fieldError("id", "Conexão sem loja, membro ou acesso.")
	}
	if !metaIDPattern.MatchString(spec.WABAID) || !metaIDPattern.MatchString(spec.PhoneNumberID) {
		return nil, fieldError("phoneNumberId", "A Meta não confirmou este número.")
	}
	info, err := spec.Info.normalized()
	if err != nil {
		return nil, err
	}
	return &Account{
		tenantID: spec.TenantID, state: AccountConnected, wabaID: spec.WABAID, phoneNumberID: spec.PhoneNumberID,
		token: spec.Token, info: info, coexistence: spec.Coexistence, connectedBy: spec.By, connectedAt: spec.Now,
		checkedAt: spec.Now,
	}, nil
}

// Reconnect takes a new signup in place of the stored one, keeping the
// stored row's version, and reports whether the WhatsApp account changed
// (the old account's templates become "De outra conta").
func (a *Account) Reconnect(next *Account) bool {
	changed := a.wabaID != next.wabaID
	version := a.version
	*a = *next
	a.version = version
	return changed
}

// Refused marks the account needs_reconnect because Meta refused token, and
// reports whether it did: only while the account still holds that token, so
// a newer signup is never undone (ADR 0043, phase 1).
func (a *Account) Refused(token ads.Sealed) bool {
	if a.state == AccountNeedsReconnect || a.token.KeyID != token.KeyID || string(a.token.Ciphertext) != string(token.Ciphertext) {
		return false
	}
	a.state = AccountNeedsReconnect
	return true
}

// Refresh keeps what Meta says of the number now, read at now. A number
// Meta reports differently from the one connected is a ValidationError and
// changes nothing.
func (a *Account) Refresh(info NumberInfo, now time.Time) error {
	clean, err := info.normalized()
	if err != nil {
		return err
	}
	if clean.Phone != a.info.Phone {
		return fieldError("phoneNumberId", "A Meta informou outro número para esta conta.")
	}
	a.info, a.checkedAt = clean, now
	return nil
}

// AccountRefusal is an account that cannot send now (409 whatsapp_not_ready
// or whatsapp_not_connected), with the contract's title. It matches
// shared.ErrConflict.
type AccountRefusal struct {
	// Reconnect is true for whatsapp_not_connected: Meta refused the token.
	Reconnect bool
	Title     string
}

// Error returns the title.
func (e *AccountRefusal) Error() string { return "campaigns: " + e.Title }

// Unwrap makes errors.Is(err, shared.ErrConflict) true.
func (e *AccountRefusal) Unwrap() error { return shared.ErrConflict }

// The titles of an account that cannot send (docs/api/openapi.yaml,
// CampaignConflict).
const (
	MsgReconnect   = "A Meta pediu para conectar o WhatsApp de novo."
	MsgNoBilling   = "Falta cadastrar a forma de pagamento na conta do WhatsApp na Meta."
	MsgNameRefused = "A Meta recusou o nome exibido do número. Corrija no WhatsApp Manager da Meta."
)

// Ready returns nil when a campaign may start sending through the account,
// and an *AccountRefusal otherwise: Meta refused the token, the account has
// no payment method at Meta (when Meta says), or Meta refused the display
// name.
func (a *Account) Ready() error {
	switch {
	case a.state != AccountConnected:
		return &AccountRefusal{Reconnect: true, Title: MsgReconnect}
	case a.info.BillingReady != nil && !*a.info.BillingReady:
		return &AccountRefusal{Title: MsgNoBilling}
	case a.info.NameStatus == NameRejected:
		return &AccountRefusal{Title: MsgNameRefused}
	}
	return nil
}

// Issue returns what stops a sending campaign on this account now:
// IssueWhatsAppReconnect, IssueBilling, or IssueNone. A refused display
// name has no issue of its own: Meta refuses each send, and the campaign
// counts them failed.
func (a *Account) Issue() Issue {
	switch {
	case a.state != AccountConnected:
		return IssueWhatsAppReconnect
	case a.info.BillingReady != nil && !*a.info.BillingReady:
		return IssueBilling
	}
	return IssueNone
}

// TenantID returns the store.
func (a *Account) TenantID() shared.TenantID { return a.tenantID }

// State returns connected or needs_reconnect.
func (a *Account) State() AccountState { return a.state }

// WABAID returns the WhatsApp Business account's id at Meta.
func (a *Account) WABAID() string { return a.wabaID }

// PhoneNumberID returns the number's id at Meta.
func (a *Account) PhoneNumberID() string { return a.phoneNumberID }

// Token returns the sealed token.
func (a *Account) Token() ads.Sealed { return a.token }

// Info returns what Meta last said of the number.
func (a *Account) Info() NumberInfo { return a.info }

// Coexistence reports whether the number is also in the WhatsApp Business
// app.
func (a *Account) Coexistence() bool { return a.coexistence }

// ConnectedBy returns who connected.
func (a *Account) ConnectedBy() shared.UserID { return a.connectedBy }

// ConnectedAt returns when.
func (a *Account) ConnectedAt() time.Time { return a.connectedAt }

// CheckedAt returns when Meta was last read.
func (a *Account) CheckedAt() time.Time { return a.checkedAt }

// Version returns the version: 0 until stored.
func (a *Account) Version() int { return a.version }

// AccountRecord is the stored form of an Account.
type AccountRecord struct {
	AccountSpec
	State     AccountState
	CheckedAt time.Time
	Version   int
}

// Record returns the stored form; Now is the connection's time.
func (a *Account) Record() AccountRecord {
	return AccountRecord{
		AccountSpec: AccountSpec{
			TenantID: a.tenantID, WABAID: a.wabaID, PhoneNumberID: a.phoneNumberID, Token: a.token, Info: a.info,
			Coexistence: a.coexistence, By: a.connectedBy, Now: a.connectedAt,
		},
		State: a.state, CheckedAt: a.checkedAt, Version: a.version,
	}
}

// RestoreAccount rebuilds a stored account. A record Connect would refuse,
// an unknown state or a version below 1 is ErrInvalidRecord. The member
// who connected may be gone (zero) once stored.
func RestoreAccount(r AccountRecord) (*Account, error) {
	spec := r.AccountSpec
	by := spec.By
	if by.IsZero() {
		spec.By = shared.UserID{1}
	}
	a, err := Connect(spec)
	if err != nil || r.Version < 1 || (r.State != AccountConnected && r.State != AccountNeedsReconnect) ||
		utf8.RuneCountInString(spec.Info.DisplayName) > MaxDisplayName {
		return nil, ErrInvalidRecord
	}
	a.connectedBy, a.state, a.checkedAt, a.version = by, r.State, r.CheckedAt, r.Version
	return a, nil
}
