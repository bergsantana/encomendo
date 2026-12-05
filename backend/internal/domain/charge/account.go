package charge

import (
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// AccountState is the store's account as the provider reports it (ADR 0039
// section 1): "Envie os documentos", "Em análise", "Aprovada", "Recusada".
// The values are part of the API contract.
type AccountState string

// The account states.
const (
	AccountAwaitingDocuments AccountState = "awaiting_documents"
	AccountUnderReview       AccountState = "under_review"
	AccountApproved          AccountState = "approved"
	AccountRejected          AccountState = "rejected"
)

// Valid reports whether s is a known state.
func (s AccountState) Valid() bool {
	switch s {
	case AccountAwaitingDocuments, AccountUnderReview, AccountApproved, AccountRejected:
		return true
	}
	return false
}

const maxReason = 500

// TermsAcceptance is who accepted which version of the payment terms, and
// when. The terms are versioned; an owner accepts again when the version
// changes (the user's answer 19).
type TermsAcceptance struct {
	Version int
	By      shared.UserID
	At      time.Time
}

func (t TermsAcceptance) valid() bool { return t.Version >= 1 && !t.By.IsZero() && !t.At.IsZero() }

// Account is the store's account with the provider, "Conta de recebimento"
// (ADR 0039 section 1). One per store. It holds no key material: the
// account's API key lives encrypted in the adapter and never reaches the
// domain (section 11).
type Account struct {
	tenant            shared.TenantID
	id                shared.PaymentAccountID
	provider          string // the provider's account id, opaque
	wallet            string // the provider's wallet id, opaque
	state             AccountState
	reason            string // the provider's reason for a rejection
	anticipation      bool
	anticipationPayer AnticipationPayer
	installmentCost   InstallmentCost
	terms             TermsAcceptance
	createdAt         time.Time
	version           int
}

// OpenAccountSpec is what OpenAccount needs: the ids the provider answered
// when it created the account, and the owner's acceptance of the terms.
type OpenAccountSpec struct {
	Tenant          shared.TenantID
	ID              shared.PaymentAccountID
	ProviderAccount string
	Wallet          string
	Terms           TermsAcceptance
	Now             time.Time
}

// OpenAccount returns a new account, waiting for the owner's documents,
// with automatic anticipation off and the store paying both the
// installment cost ("parcelado sem juros") and anticipation until the
// owner chooses otherwise (ADR 0048 choice H). It returns
// shared.ErrInvalid for a missing id, provider account, wallet, time or
// terms acceptance.
func OpenAccount(s OpenAccountSpec) (*Account, error) {
	provider, wallet := strings.TrimSpace(s.ProviderAccount), strings.TrimSpace(s.Wallet)
	if s.Tenant.IsZero() || s.ID.IsZero() || provider == "" || wallet == "" || s.Now.IsZero() || !s.Terms.valid() {
		return nil, fmt.Errorf("charge: open account: %w", shared.ErrInvalid)
	}
	return &Account{
		tenant: s.Tenant, id: s.ID, provider: provider, wallet: wallet,
		state: AccountAwaitingDocuments, installmentCost: InstallmentCostStore, anticipationPayer: AnticipationPayerStore,
		terms: s.Terms, createdAt: s.Now, version: 1,
	}, nil
}

// TenantID returns the store.
func (a *Account) TenantID() shared.TenantID { return a.tenant }

// ID returns the account's id.
func (a *Account) ID() shared.PaymentAccountID { return a.id }

// ProviderAccount returns the provider's account id.
func (a *Account) ProviderAccount() string { return a.provider }

// Wallet returns the provider's wallet id of the store.
func (a *Account) Wallet() string { return a.wallet }

// State returns the state last read from the provider, and the provider's
// reason when it rejected the account.
func (a *Account) State() (AccountState, string) { return a.state, a.reason }

// Approved reports whether the account may charge. Until then the store
// page takes no orders, and staff orders are paid by hand only (ADR 0048
// sections 1 and 3).
func (a *Account) Approved() bool { return a.state == AccountApproved }

// Anticipation reports whether "Antecipação automática do cartão" is on.
func (a *Account) Anticipation() bool { return a.anticipation }

// AnticipationPayer returns who pays what card anticipation costs. It acts
// only while Anticipation is on (ADR 0048 section 5).
func (a *Account) AnticipationPayer() AnticipationPayer { return a.anticipationPayer }

// InstallmentCost returns who pays the card installment cost.
func (a *Account) InstallmentCost() InstallmentCost { return a.installmentCost }

// Terms returns the last acceptance of the payment terms.
func (a *Account) Terms() TermsAcceptance { return a.terms }

// NeedsTerms reports whether the owner must accept the terms again: the
// version accepted is older than current. Nothing stops meanwhile; the
// admin shows a banner (docs/product/design-document.md, Pagamento).
func (a *Account) NeedsTerms(current int) bool { return a.terms.Version < current }

// CreatedAt returns when the account was opened.
func (a *Account) CreatedAt() time.Time { return a.createdAt }

// Version returns the version the account was read at, for optimistic
// locking.
func (a *Account) Version() int { return a.version }

// UpdateState records the state read from the provider, which owns it (ADR
// 0039 section 1), so any move between known states is taken. The reason
// is kept for a rejection only, trimmed. It reports whether anything
// changed. It returns shared.ErrInvalid for an unknown state and a
// ValidationError on "reason" over 500 characters.
func (a *Account) UpdateState(state AccountState, reason string) (bool, error) {
	if !state.Valid() {
		return false, fmt.Errorf("charge: account state %q: %w", state, shared.ErrInvalid)
	}
	reason = strings.TrimSpace(reason)
	if state != AccountRejected {
		reason = ""
	}
	if utf8.RuneCountInString(reason) > maxReason {
		return false, fieldError("reason", msgReasonTooLong)
	}
	changed := a.state != state || a.reason != reason
	a.state, a.reason = state, reason
	return changed, nil
}

// SetAnticipation turns "Antecipação automática do cartão" on or off, as
// the provider confirmed it. It returns ErrAccountNotApproved before
// approval.
func (a *Account) SetAnticipation(on bool) error {
	if !a.Approved() {
		return ErrAccountNotApproved
	}
	a.anticipation = on
	return nil
}

// SetInstallmentCost chooses who pays the card installment cost. Charges
// already open keep their attempts' prices. It returns a ValidationError on
// "installmentCost" for an unknown setting and ErrAccountNotApproved before
// approval.
func (a *Account) SetInstallmentCost(c InstallmentCost) error {
	if !c.Valid() {
		return fieldError("installmentCost", msgInstallmentCost)
	}
	if !a.Approved() {
		return ErrAccountNotApproved
	}
	a.installmentCost = c
	return nil
}

// SetAnticipationPayer chooses who pays what card anticipation costs
// ("Taxa de antecipação", ADR 0048 choice H). It may be chosen while
// anticipation is off, and acts only once it is on. Charges already open
// keep their attempts' prices. It returns a ValidationError on
// "anticipationPayer" for an unknown setting and ErrAccountNotApproved
// before approval, as the other card settings.
func (a *Account) SetAnticipationPayer(p AnticipationPayer) error {
	if !p.Valid() {
		return fieldError("anticipationPayer", msgAnticipationPayer)
	}
	if !a.Approved() {
		return ErrAccountNotApproved
	}
	a.anticipationPayer = p
	return nil
}

// AcceptTerms records the owner's acceptance of a version of the terms. It
// returns shared.ErrInvalid for a missing user or time, or a version below
// 1 or below the one already accepted.
func (a *Account) AcceptTerms(t TermsAcceptance) error {
	if !t.valid() || t.Version < a.terms.Version {
		return fmt.Errorf("charge: accept terms v%d: %w", t.Version, shared.ErrInvalid)
	}
	a.terms = t
	return nil
}

// AccountRecord is an account as a repository stores it, without the key.
type AccountRecord struct {
	Tenant            shared.TenantID
	ID                shared.PaymentAccountID
	ProviderAccount   string
	Wallet            string
	State             AccountState
	Reason            string
	Anticipation      bool
	AnticipationPayer AnticipationPayer
	InstallmentCost   InstallmentCost
	Terms             TermsAcceptance
	CreatedAt         time.Time
	Version           int
}

// Record returns every field of the account.
func (a *Account) Record() AccountRecord {
	return AccountRecord{
		Tenant: a.tenant, ID: a.id, ProviderAccount: a.provider, Wallet: a.wallet, State: a.state, Reason: a.reason,
		Anticipation: a.anticipation, AnticipationPayer: a.anticipationPayer, InstallmentCost: a.installmentCost, Terms: a.terms,
		CreatedAt: a.createdAt, Version: a.version,
	}
}

// RestoreAccount rebuilds a stored account. It returns ErrInvalidRecord
// for a record that breaks a rule an account always keeps.
func RestoreAccount(r AccountRecord) (*Account, error) {
	a, err := OpenAccount(OpenAccountSpec{
		Tenant: r.Tenant, ID: r.ID, ProviderAccount: r.ProviderAccount, Wallet: r.Wallet, Terms: r.Terms, Now: r.CreatedAt,
	})
	bad := err != nil || !r.State.Valid() || !r.InstallmentCost.Valid() || !r.AnticipationPayer.Valid() || r.Version < 1 ||
		(r.State != AccountRejected && r.Reason != "") || r.ProviderAccount != a.provider || r.Wallet != a.wallet
	if bad {
		return nil, fmt.Errorf("%w: account %v", ErrInvalidRecord, r.ID)
	}
	a.state, a.reason, a.anticipation, a.installmentCost, a.version = r.State, r.Reason, r.Anticipation, r.InstallmentCost, r.Version
	a.anticipationPayer = r.AnticipationPayer
	return a, nil
}

// OpenKind names one kind of thing that keeps a store's account in use, so
// it can't be unlinked (ADR 0047, section 1). The values are part of the API
// contract (PaymentOpenItem.kind).
type OpenKind string

// The open kinds, in the order the refusal lists them.
const (
	OpenCharges       OpenKind = "open_charges"
	OpenPayments      OpenKind = "pending_payments"
	OpenToRefund      OpenKind = "to_refund"
	OpenContested     OpenKind = "contested"
	OpenRefunds       OpenKind = "refunds_in_progress"
	OpenCheckouts     OpenKind = "awaiting_checkout"
	OpenStoreBalances OpenKind = "store_balances"
	OpenWebhookEvents OpenKind = "webhook_events"
)

// OpenItems counts what still runs through the store's account: Cobranças
// open; attempts pending (a Pix code not paid yet, a card in analysis), "A
// devolver" or contested; refunds asked and not finished; orders awaiting
// their checkout payment (ADR 0046); store page orders, not cancelled and
// not awaiting their checkout payment, with a saldo still to receive,
// which only the account can collect (ADR 0048 choice J); and webhook
// events not processed yet.
type OpenItems struct {
	Charges, Payments, ToRefund, Contested, Refunds, Checkouts, StoreBalances, WebhookEvents int
}

// OpenCount is one kind of OpenItems with its count.
type OpenCount struct {
	Kind  OpenKind
	Count int
}

// Counts returns the kinds with a count above zero, in the refusal's order.
func (o OpenItems) Counts() []OpenCount {
	var out []OpenCount
	for _, c := range []OpenCount{
		{OpenCharges, o.Charges}, {OpenPayments, o.Payments}, {OpenToRefund, o.ToRefund}, {OpenContested, o.Contested},
		{OpenRefunds, o.Refunds}, {OpenCheckouts, o.Checkouts}, {OpenStoreBalances, o.StoreBalances}, {OpenWebhookEvents, o.WebhookEvents},
	} {
		if c.Count > 0 {
			out = append(out, c)
		}
	}
	return out
}

// Any reports whether anything is open.
func (o OpenItems) Any() bool { return len(o.Counts()) > 0 }

// Unlink checks that the account may be forgotten ("Desvincular conta do
// Asaas", ADR 0047): nothing may still be open, so no money or event is
// left on an account Encomendo no longer holds. The account keeps existing
// at the provider; the repository deletes the store's record of it. It
// returns ErrAccountInUse when open has anything, whatever the account's
// state.
func (a *Account) Unlink(open OpenItems) error {
	if open.Any() {
		return ErrAccountInUse
	}
	return nil
}
