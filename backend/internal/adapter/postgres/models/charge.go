package models

import (
	"fmt"
	"time"

	"gorm.io/gorm"

	appcharge "github.com/bergsantana/encomendo/backend/internal/app/charge"
	"github.com/bergsantana/encomendo/backend/internal/domain/charge"
	"github.com/bergsantana/encomendo/backend/internal/domain/order"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// PaymentAccount maps payment_accounts (0029): a store's Asaas account, with
// the sealed key and the webhook token's hash beside the domain's fields.
// The provider columns are null until Asaas answers; the application writes
// the row only then.
type PaymentAccount struct {
	TenantID          string     `gorm:"column:tenant_id"`
	ID                string     `gorm:"column:id;primaryKey"`
	ProviderAccountID *string    `gorm:"column:provider_account_id"`
	WalletID          *string    `gorm:"column:wallet_id"`
	APIKeyCiphertext  []byte     `gorm:"column:api_key_ciphertext"`
	APIKeyKeyID       *string    `gorm:"column:api_key_key_id"`
	WebhookTokenHash  []byte     `gorm:"column:webhook_token_hash"`
	AccountRef        string     `gorm:"column:account_ref"`
	State             string     `gorm:"column:state"`
	StateReason       *string    `gorm:"column:state_reason"`
	Anticipation      bool       `gorm:"column:anticipation"`
	AnticipationPayer string     `gorm:"column:anticipation_payer"`
	InstallmentCost   string     `gorm:"column:installment_cost"`
	TermsVersion      string     `gorm:"column:terms_version"`
	TermsAcceptedBy   string     `gorm:"column:terms_accepted_by"`
	TermsAcceptedAt   time.Time  `gorm:"column:terms_accepted_at"`
	LastRefreshedAt   *time.Time `gorm:"column:last_refreshed_at"`
	Version           int        `gorm:"column:version"`
	CreatedAt         time.Time  `gorm:"column:created_at"`
}

// TableName returns payment_accounts.
func (PaymentAccount) TableName() string { return "payment_accounts" }

// PaymentAccountColumns reads a payment_accounts row into PaymentAccount.
const PaymentAccountColumns = "tenant_id, id, provider_account_id, wallet_id, api_key_ciphertext, api_key_key_id, webhook_token_hash, " +
	"account_ref, state, state_reason, anticipation, anticipation_payer, installment_cost, terms_version, terms_accepted_by, terms_accepted_at, " +
	"last_refreshed_at, version, created_at"

// PaymentAccountFromDomain returns the row of a new account with its
// secrets. It returns an error for a terms version the build has no text
// for.
func PaymentAccountFromDomain(a *charge.Account, s appcharge.AccountSecrets) (PaymentAccount, error) {
	r := a.Record()
	label, ok := appcharge.TermsLabel(r.Terms.Version)
	if !ok {
		return PaymentAccount{}, fmt.Errorf("terms version %d has no label", r.Terms.Version)
	}
	reason := ""
	if r.Reason != "" {
		reason = r.Reason
	}
	m := PaymentAccount{
		TenantID: r.Tenant.String(), ID: r.ID.String(), ProviderAccountID: &r.ProviderAccount, WalletID: &r.Wallet,
		APIKeyCiphertext: s.KeyCiphertext, APIKeyKeyID: &s.KeyID, WebhookTokenHash: s.WebhookTokenHash[:], AccountRef: s.Ref,
		State: string(r.State), Anticipation: r.Anticipation, AnticipationPayer: string(r.AnticipationPayer),
		InstallmentCost: string(r.InstallmentCost), TermsVersion: label,
		TermsAcceptedBy: r.Terms.By.String(), TermsAcceptedAt: r.Terms.At.UTC(), Version: r.Version, CreatedAt: r.CreatedAt.UTC(),
	}
	if reason != "" {
		m.StateReason = &reason
	}
	return m, nil
}

// PaymentAccountUpdate returns the columns of payment_accounts an update may
// change, the ones 0029 and 0042 grant; version is the new one.
func PaymentAccountUpdate(a *charge.Account, version int) (map[string]any, error) {
	r := a.Record()
	label, ok := appcharge.TermsLabel(r.Terms.Version)
	if !ok {
		return nil, fmt.Errorf("terms version %d has no label", r.Terms.Version)
	}
	var reason any
	if r.Reason != "" {
		reason = r.Reason
	}
	return map[string]any{
		"state": string(r.State), "state_reason": reason, "anticipation": r.Anticipation,
		"anticipation_payer": string(r.AnticipationPayer), "installment_cost": string(r.InstallmentCost),
		"terms_version": label, "terms_accepted_by": r.Terms.By.String(), "terms_accepted_at": r.Terms.At.UTC(),
		"version": version, "updated_at": gorm.Expr("now()"),
	}, nil
}

// ToDomain rebuilds the account and returns its secrets. A row with the
// provider columns null is not an account the application made.
func (m PaymentAccount) ToDomain() (*charge.Account, appcharge.AccountSecrets, error) {
	var sec appcharge.AccountSecrets
	if m.ProviderAccountID == nil || m.WalletID == nil || m.APIKeyKeyID == nil || m.APIKeyCiphertext == nil {
		return nil, sec, fmt.Errorf("payment account %s has no provider data", m.ID)
	}
	version, ok := appcharge.TermsVersionOf(m.TermsVersion)
	if !ok {
		return nil, sec, fmt.Errorf("payment account %s accepted terms %q, which this build does not know", m.ID, m.TermsVersion)
	}
	rec := charge.AccountRecord{
		ProviderAccount: *m.ProviderAccountID, Wallet: *m.WalletID, State: charge.AccountState(m.State), Anticipation: m.Anticipation,
		AnticipationPayer: charge.AnticipationPayer(m.AnticipationPayer), InstallmentCost: charge.InstallmentCost(m.InstallmentCost),
		CreatedAt: m.CreatedAt.UTC(), Version: m.Version, Terms: charge.TermsAcceptance{Version: version, At: m.TermsAcceptedAt.UTC()},
	}
	if m.StateReason != nil {
		rec.Reason = *m.StateReason
	}
	var err error
	if rec.Tenant, err = parseID[shared.TenantID](m.TenantID); err != nil {
		return nil, sec, err
	}
	if rec.ID, err = parseID[shared.PaymentAccountID](m.ID); err != nil {
		return nil, sec, err
	}
	if rec.Terms.By, err = parseID[shared.UserID](m.TermsAcceptedBy); err != nil {
		return nil, sec, err
	}
	a, err := charge.RestoreAccount(rec)
	if err != nil {
		return nil, sec, err
	}
	if len(m.WebhookTokenHash) != 32 {
		return nil, sec, fmt.Errorf("payment account %s has a bad webhook token hash", m.ID)
	}
	sec = appcharge.AccountSecrets{Ref: m.AccountRef, KeyCiphertext: m.APIKeyCiphertext, KeyID: *m.APIKeyKeyID}
	copy(sec.WebhookTokenHash[:], m.WebhookTokenHash)
	return a, sec, nil
}

// Charge maps charges (0029): a Cobrança.
type Charge struct {
	TenantID    string     `gorm:"column:tenant_id"`
	ID          string     `gorm:"column:id;primaryKey"`
	OrderID     string     `gorm:"column:order_id"`
	Kind        string     `gorm:"column:kind"`
	AmountCents int64      `gorm:"column:amount_cents"`
	Currency    string     `gorm:"column:currency"`
	Origin      string     `gorm:"column:origin"`
	ExpiresAt   *time.Time `gorm:"column:expires_at"`
	State       string     `gorm:"column:state"`
	CreatedBy   *string    `gorm:"column:created_by"`
	Version     int        `gorm:"column:version"`
	CreatedAt   time.Time  `gorm:"column:created_at"`
}

// TableName returns charges.
func (Charge) TableName() string { return "charges" }

// ChargeColumns reads a charges row into Charge.
const ChargeColumns = "tenant_id, id, order_id, kind, amount_cents, currency, origin, expires_at, state, created_by, version, created_at"

// ChargeAttempt maps charge_attempts (0029, 0042): one Asaas payment made
// for a Cobrança, with the fee rate it was priced at and, for a card made
// while anticipation was on, the anticipation estimate and its source. The
// Pix code and its image are written by the store page function only.
type ChargeAttempt struct {
	TenantID              string     `gorm:"column:tenant_id"`
	ID                    string     `gorm:"column:id;primaryKey"`
	ChargeID              string     `gorm:"column:charge_id"`
	ProviderPaymentID     string     `gorm:"column:provider_payment_id"`
	ProviderInstallmentID *string    `gorm:"column:provider_installment_id"`
	Method                string     `gorm:"column:method"`
	Installments          int        `gorm:"column:installments"`
	AmountCents           int64      `gorm:"column:amount_cents"`
	Currency              string     `gorm:"column:currency"`
	CardCostCents         int64      `gorm:"column:card_cost_cents"`
	FeeCents              int64      `gorm:"column:fee_cents"`
	FeeBasisPoints        int        `gorm:"column:fee_basis_points"`
	AnticipationCents     *int64     `gorm:"column:anticipation_cents"`
	AnticipationSource    *string    `gorm:"column:anticipation_source"`
	FeeRefundedCents      int64      `gorm:"column:fee_refunded_cents"`
	PixExpiresAt          *time.Time `gorm:"column:pix_expires_at"`
	InvoiceURL            *string    `gorm:"column:invoice_url"`
	State                 string     `gorm:"column:state"`
	RefundedCents         int64      `gorm:"column:refunded_cents"`
	PaymentID             *string    `gorm:"column:payment_id"`
	CreatedAt             time.Time  `gorm:"column:created_at"`
}

// TableName returns charge_attempts.
func (ChargeAttempt) TableName() string { return "charge_attempts" }

// ChargeAttemptColumns reads a charge_attempts row into ChargeAttempt, never
// the Pix code or its image: the staff side has no use for them.
const ChargeAttemptColumns = "tenant_id, id, charge_id, provider_payment_id, provider_installment_id, method, installments, amount_cents, " +
	"currency, card_cost_cents, fee_cents, fee_basis_points, anticipation_cents, anticipation_source, fee_refunded_cents, pix_expires_at, " +
	"invoice_url, state, refunded_cents, payment_id, created_at"

// ChargeUpdate returns the columns of charges an update may change; version
// is the new one.
func ChargeUpdate(r charge.Record, version int) map[string]any {
	return map[string]any{
		"state": string(r.State), "expires_at": nilable(timeOrNil(r.ExpiresAt)), "version": version, "updated_at": gorm.Expr("now()"),
	}
}

// ChargeFromRecord returns the rows of a charge and its attempts.
func ChargeFromRecord(r charge.Record) (Charge, []ChargeAttempt) {
	c := Charge{
		TenantID: r.Tenant.String(), ID: r.ID.String(), OrderID: r.Order.String(), Kind: string(r.Kind), AmountCents: r.Amount.Cents(),
		Currency: r.Amount.Currency(), Origin: string(r.Origin), ExpiresAt: timeOrNil(r.ExpiresAt), State: string(r.State),
		CreatedBy: optID(r.CreatedBy), Version: r.Version, CreatedAt: r.CreatedAt.UTC(),
	}
	atts := make([]ChargeAttempt, len(r.Attempts))
	for i, a := range r.Attempts {
		atts[i] = ChargeAttempt{
			TenantID: c.TenantID, ID: a.ID.String(), ChargeID: c.ID, ProviderPaymentID: a.Provider.Payment, Method: string(a.Method),
			Installments: a.Installments, AmountCents: a.Price.Amount.Cents(), Currency: c.Currency, CardCostCents: a.Price.CardCost.Cents(),
			FeeCents: a.Price.Fee.Cents(), FeeBasisPoints: a.Price.FeeRate.BasisPoints(), FeeRefundedCents: a.FeeRefunded.Cents(),
			PixExpiresAt: timeOrNil(a.Provider.PixExpiry), State: string(a.State), RefundedCents: a.Refunded.Cents(),
			PaymentID: optID(a.Payment), CreatedAt: a.CreatedAt.UTC(),
		}
		atts[i].AnticipationCents, atts[i].AnticipationSource = AnticipationColumns(a.Price)
		if a.Provider.Installment != "" {
			inst := a.Provider.Installment
			atts[i].ProviderInstallmentID = &inst
		}
		if a.Provider.InvoiceURL != "" {
			url := a.Provider.InvoiceURL
			atts[i].InvoiceURL = &url
		}
	}
	return c, atts
}

// AnticipationColumns returns the anticipation_cents and anticipation_source
// of a price: both null when it has no estimate, as charge_attempts holds
// them both or neither (0042).
func AnticipationColumns(p charge.Price) (*int64, *string) {
	if p.AnticipationSource == "" {
		return nil, nil
	}
	cents, source := p.Anticipation.Cents(), string(p.AnticipationSource)
	return &cents, &source
}

// AttemptUpsertColumns are the columns of charge_attempts a Save may change
// on an attempt that is already stored: the ones 0029 grants, bar the Pix
// code and its image, which only the store page function writes.
var AttemptUpsertColumns = []string{
	"provider_installment_id", "state", "fee_refunded_cents", "refunded_cents", "payment_id", "pix_expires_at", "invoice_url", "updated_at",
}

// ToRecord rebuilds the charge's record from its attempts, oldest first.
func (m Charge) ToRecord(attempts []ChargeAttempt) (charge.Record, error) {
	r := charge.Record{
		Kind: order.PaymentKind(m.Kind), Origin: charge.Origin(m.Origin), State: charge.State(m.State), Version: m.Version,
		CreatedAt: m.CreatedAt.UTC(), ExpiresAt: zeroTime(m.ExpiresAt),
	}
	var err error
	if r.Tenant, err = parseID[shared.TenantID](m.TenantID); err != nil {
		return r, err
	}
	if r.ID, err = parseID[shared.ChargeID](m.ID); err != nil {
		return r, err
	}
	if r.Order, err = parseID[shared.OrderID](m.OrderID); err != nil {
		return r, err
	}
	if m.CreatedBy != nil {
		if r.CreatedBy, err = parseID[shared.UserID](*m.CreatedBy); err != nil {
			return r, err
		}
	}
	if r.Amount, err = shared.NewMoney(m.AmountCents, m.Currency); err != nil {
		return r, err
	}
	for _, a := range attempts {
		ar, err := a.toRecord()
		if err != nil {
			return r, err
		}
		r.Attempts = append(r.Attempts, ar)
	}
	return r, nil
}

func (a ChargeAttempt) toRecord() (charge.AttemptRecord, error) {
	r := charge.AttemptRecord{
		Method: charge.Method(a.Method), Installments: a.Installments, State: charge.AttemptState(a.State), CreatedAt: a.CreatedAt.UTC(),
		Provider: charge.ProviderRefs{Payment: a.ProviderPaymentID, PixExpiry: zeroTime(a.PixExpiresAt)},
	}
	if a.ProviderInstallmentID != nil {
		r.Provider.Installment = *a.ProviderInstallmentID
	}
	if a.InvoiceURL != nil {
		r.Provider.InvoiceURL = *a.InvoiceURL
	}
	var err error
	if r.ID, err = parseID[shared.ChargeAttemptID](a.ID); err != nil {
		return r, err
	}
	if a.PaymentID != nil {
		if r.Payment, err = parseID[shared.PaymentID](*a.PaymentID); err != nil {
			return r, err
		}
	}
	money := func(cents int64) (shared.Money, error) { return shared.NewMoney(cents, a.Currency) }
	if r.Price.Amount, err = money(a.AmountCents); err != nil {
		return r, err
	}
	if r.Price.CardCost, err = money(a.CardCostCents); err != nil {
		return r, err
	}
	if r.Price.Fee, err = money(a.FeeCents); err != nil {
		return r, err
	}
	if r.Price.Total, err = money(a.AmountCents + a.CardCostCents); err != nil {
		return r, err
	}
	r.Price.FeeRate = charge.FeeRate(a.FeeBasisPoints)
	var anticipation int64
	if a.AnticipationCents != nil {
		anticipation = *a.AnticipationCents
	}
	if r.Price.Anticipation, err = money(anticipation); err != nil {
		return r, err
	}
	if a.AnticipationSource != nil {
		r.Price.AnticipationSource = charge.AnticipationSource(*a.AnticipationSource)
	}
	if r.Refunded, err = money(a.RefundedCents); err != nil {
		return r, err
	}
	r.FeeRefunded, err = money(a.FeeRefundedCents)
	return r, err
}

// ChargeLog maps charge_log (0029): what happened to a Cobrança.
type ChargeLog struct {
	TenantID    string    `gorm:"column:tenant_id"`
	ID          string    `gorm:"column:id;primaryKey"`
	ChargeID    string    `gorm:"column:charge_id"`
	Kind        string    `gorm:"column:kind"`
	ByUser      *string   `gorm:"column:by_user"`
	AmountCents *int64    `gorm:"column:amount_cents"`
	Currency    string    `gorm:"column:currency"`
	At          time.Time `gorm:"column:at"`
	// AttemptID names the attempt of a refund the system asked (0040, ADR
	// 0046); null otherwise.
	AttemptID *string `gorm:"column:attempt_id"`
}

// TableName returns charge_log.
func (ChargeLog) TableName() string { return "charge_log" }

// ChargeLogColumns reads a charge_log row into ChargeLog.
const ChargeLogColumns = "tenant_id, id, charge_id, kind, by_user, amount_cents, currency, at, attempt_id"

// ChargeLogFromNote returns the row of a note.
func ChargeLogFromNote(tenant shared.TenantID, n appcharge.Note) ChargeLog {
	row := ChargeLog{
		TenantID: tenant.String(), ID: n.ID.String(), ChargeID: n.Charge.String(), Kind: string(n.Kind), ByUser: optID(n.By),
		Currency: appcharge.Currency, At: n.At.UTC(), AttemptID: optID(n.Attempt),
	}
	if n.Kind == appcharge.NoteRefundRequested {
		cents := n.Amount.Cents()
		row.AmountCents = &cents
	}
	return row
}

// ToNote returns the note the row stores.
func (m ChargeLog) ToNote() (appcharge.Note, error) {
	n := appcharge.Note{Kind: appcharge.NoteKind(m.Kind), At: m.At.UTC()}
	var err error
	if n.ID, err = shared.ParseID(m.ID); err != nil {
		return n, err
	}
	if n.Charge, err = parseID[shared.ChargeID](m.ChargeID); err != nil {
		return n, err
	}
	if m.ByUser != nil {
		if n.By, err = parseID[shared.UserID](*m.ByUser); err != nil {
			return n, err
		}
	}
	if m.AttemptID != nil {
		if n.Attempt, err = parseID[shared.ChargeAttemptID](*m.AttemptID); err != nil {
			return n, err
		}
	}
	if m.AmountCents != nil {
		n.Amount, err = shared.NewMoney(*m.AmountCents, m.Currency)
	}
	return n, err
}

// ChargeEvent maps charge_events (0029), the webhook inbox.
type ChargeEvent struct {
	ID              string    `gorm:"column:id"`
	ProviderEventID string    `gorm:"column:provider_event_id"`
	EventType       string    `gorm:"column:event_type"`
	Body            string    `gorm:"column:body"`
	ReceivedAt      time.Time `gorm:"column:received_at"`
	Attempts        int       `gorm:"column:attempts"`
}

// ChargeEventColumns reads a pending charge_events row into ChargeEvent.
const ChargeEventColumns = "id, provider_event_id, event_type, body::text AS body, received_at, attempts"

// ToDomain returns the inbox event.
func (m ChargeEvent) ToDomain() (appcharge.InboxEvent, error) {
	id, err := shared.ParseID(m.ID)
	if err != nil {
		return appcharge.InboxEvent{}, err
	}
	return appcharge.InboxEvent{
		ID: id, ProviderEventID: m.ProviderEventID, Type: m.EventType, Body: []byte(m.Body), ReceivedAt: m.ReceivedAt.UTC(), Attempts: m.Attempts,
	}, nil
}
