package postgres

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5/pgconn"
	"gorm.io/gorm"

	"github.com/bergsantana/encomendo/backend/internal/adapter/postgres/models"
	appcharge "github.com/bergsantana/encomendo/backend/internal/app/charge"
	"github.com/bergsantana/encomendo/backend/internal/domain/charge"
	"github.com/bergsantana/encomendo/backend/internal/domain/customer"
	"github.com/bergsantana/encomendo/backend/internal/domain/order"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// StoreCharges implements appcharge.StoreCharges: the store page's way to
// the charge tables, which is the SECURITY DEFINER store functions of
// migration 0029, keyed by the plain tracking token. A store page scope has
// no policy on payment_accounts, charges or charge_attempts, so nothing here
// reads a table, and nothing the functions leave out (the fee, the author,
// the installment id, what was refunded) can leak. Each method checks the
// transaction's scope first, so a wrong caller fails with a plain error.
type StoreCharges struct{}

var _ appcharge.StoreCharges = (*StoreCharges)(nil)

// NewStoreCharges returns the store page's charges repository.
func NewStoreCharges() *StoreCharges { return &StoreCharges{} }

// invalidParameter is the code the store functions raise for arguments the
// store page may not use: an amount the order does not owe, a cancelled
// order, a bad attempt.
const invalidParameter = "22023"

func isInvalidParameter(err error) bool {
	var pg *pgconn.PgError
	return errors.As(err, &pg) && pg.Code == invalidParameter
}

// Settings implements appcharge.StoreCharges through store_payment_settings.
func (*StoreCharges) Settings(ctx context.Context) (appcharge.StoreSettings, error) {
	db, err := conn(ctx)
	if err != nil {
		return appcharge.StoreSettings{}, err
	}
	if !hasStore(ctx) {
		return appcharge.StoreSettings{}, errStoreScope
	}
	var rows []struct {
		InstallmentCost   string `gorm:"column:installment_cost"`
		Approved          bool   `gorm:"column:approved"`
		Anticipation      bool   `gorm:"column:anticipation"`
		AnticipationPayer string `gorm:"column:anticipation_payer"`
	}
	if err := db.Raw(`SELECT installment_cost, approved, anticipation, anticipation_payer FROM store_payment_settings()`).
		Scan(&rows).Error; err != nil {
		return appcharge.StoreSettings{}, wrap("read the payment settings", err)
	}
	if len(rows) == 0 || !rows[0].Approved {
		return appcharge.StoreSettings{}, nil
	}
	r := rows[0]
	cost, payer := charge.InstallmentCost(r.InstallmentCost), charge.AnticipationPayer(r.AnticipationPayer)
	if !cost.Valid() || !payer.Valid() {
		return appcharge.StoreSettings{}, fmt.Errorf("store_payment_settings answered the installment cost %q and the anticipation payer %q",
			r.InstallmentCost, r.AnticipationPayer)
	}
	return appcharge.StoreSettings{Approved: true, InstallmentCost: cost, Anticipation: r.Anticipation, AnticipationPayer: payer}, nil
}

// Key implements appcharge.StoreCharges through store_payment_key, which
// answers only for an order of the store that is not cancelled and still
// owes money, under an approved account.
func (*StoreCharges) Key(ctx context.Context, token shared.Secret) (appcharge.StoreKey, bool, error) {
	db, err := conn(ctx)
	if err != nil {
		return appcharge.StoreKey{}, false, err
	}
	if !hasStore(ctx) {
		return appcharge.StoreKey{}, false, errStoreScope
	}
	var rows []struct {
		Ciphertext      []byte `gorm:"column:api_key_ciphertext"`
		KeyID           string `gorm:"column:api_key_key_id"`
		ProviderAccount string `gorm:"column:provider_account_id"`
		AccountID       string `gorm:"column:account_id"`
	}
	err = db.Raw(`SELECT api_key_ciphertext, api_key_key_id, provider_account_id, account_id::text AS account_id
		FROM store_payment_key(?)`, token.Reveal()).Scan(&rows).Error
	if err != nil {
		return appcharge.StoreKey{}, false, wrap("read the account key for the store page", err)
	}
	if len(rows) == 0 {
		return appcharge.StoreKey{}, false, nil
	}
	id, err := shared.ParsePaymentAccountID(rows[0].AccountID)
	if err != nil {
		return appcharge.StoreKey{}, false, fmt.Errorf("store_payment_key answered a bad account id: %s", err.Error())
	}
	return appcharge.StoreKey{Ciphertext: rows[0].Ciphertext, KeyID: rows[0].KeyID, ProviderAccount: rows[0].ProviderAccount, Account: id}, true, nil
}

// OrderByToken implements appcharge.StoreCharges through
// store_order_by_token.
func (*StoreCharges) OrderByToken(ctx context.Context, token shared.Secret) (shared.OrderID, bool, error) {
	if _, err := conn(ctx); err != nil {
		return shared.OrderID{}, false, err
	}
	if !hasStore(ctx) {
		return shared.OrderID{}, false, errStoreScope
	}
	return orderByToken(ctx, token)
}

// storeChargeRow is one row of store_order_charges: a charge, with an
// attempt when it has one that is not cancelled.
type storeChargeRow struct {
	ChargeID        string     `gorm:"column:charge_id"`
	Kind            string     `gorm:"column:kind"`
	AmountCents     int64      `gorm:"column:amount_cents"`
	Currency        string     `gorm:"column:currency"`
	Origin          string     `gorm:"column:origin"`
	ChargeState     string     `gorm:"column:charge_state"`
	ExpiresAt       *time.Time `gorm:"column:expires_at"`
	AttemptID       *string    `gorm:"column:attempt_id"`
	ProviderPayment *string    `gorm:"column:provider_payment_id"`
	Method          *string    `gorm:"column:method"`
	Installments    *int       `gorm:"column:installments"`
	CardCostCents   *int64     `gorm:"column:card_cost_cents"`
	PixExpiresAt    *time.Time `gorm:"column:pix_expires_at"`
	PixPayload      *string    `gorm:"column:pix_payload"`
	PixImage        *string    `gorm:"column:pix_qr_image"`
	InvoiceURL      *string    `gorm:"column:invoice_url"`
	AttemptState    *string    `gorm:"column:attempt_state"`
}

// Charges implements appcharge.StoreCharges through store_order_charges.
func (*StoreCharges) Charges(ctx context.Context, token shared.Secret) ([]appcharge.StoreCharge, error) {
	db, err := conn(ctx)
	if err != nil {
		return nil, err
	}
	if !hasStore(ctx) {
		return nil, errStoreScope
	}
	var rows []storeChargeRow
	if err := db.Raw(`SELECT charge_id, kind, amount_cents, currency, origin, charge_state, expires_at, attempt_id, provider_payment_id,
		method, installments, card_cost_cents, pix_expires_at, pix_payload, pix_qr_image, invoice_url, attempt_state
		FROM store_order_charges(?)`, token.Reveal()).Scan(&rows).Error; err != nil {
		return nil, wrap("read the order's charges", err)
	}
	var out []appcharge.StoreCharge
	for _, r := range rows {
		c, err := r.charge()
		if err != nil {
			return nil, fmt.Errorf("store_order_charges answered a bad row: %s", err.Error())
		}
		if n := len(out); n == 0 || out[n-1].ID != c.ID {
			out = append(out, c)
		}
		if r.AttemptID != nil {
			a, err := r.attempt(out[len(out)-1].Amount.Currency())
			if err != nil {
				return nil, fmt.Errorf("store_order_charges answered a bad attempt: %s", err.Error())
			}
			out[len(out)-1].Attempts = append(out[len(out)-1].Attempts, a)
		}
	}
	return out, nil
}

func (r storeChargeRow) charge() (appcharge.StoreCharge, error) {
	id, err := shared.ParseChargeID(r.ChargeID)
	if err != nil {
		return appcharge.StoreCharge{}, err
	}
	amount, err := shared.NewMoney(r.AmountCents, r.Currency)
	if err != nil {
		return appcharge.StoreCharge{}, err
	}
	c := appcharge.StoreCharge{
		ID: id, Kind: order.PaymentKind(r.Kind), Amount: amount, Origin: charge.Origin(r.Origin), State: charge.State(r.ChargeState),
	}
	if r.ExpiresAt != nil {
		c.ExpiresAt = r.ExpiresAt.UTC()
	}
	return c, nil
}

func (r storeChargeRow) attempt(currency string) (appcharge.StoreAttempt, error) {
	id, err := shared.ParseChargeAttemptID(*r.AttemptID)
	if err != nil {
		return appcharge.StoreAttempt{}, err
	}
	cost, err := shared.NewMoney(orZero(r.CardCostCents), currency)
	if err != nil {
		return appcharge.StoreAttempt{}, err
	}
	a := appcharge.StoreAttempt{
		ID: id, ProviderPayment: orZero(r.ProviderPayment), Method: charge.Method(orZero(r.Method)), Installments: orZero(r.Installments),
		CardCost: cost, PixPayload: orZero(r.PixPayload), PixImage: orZero(r.PixImage), InvoiceURL: orZero(r.InvoiceURL),
		State: charge.AttemptState(orZero(r.AttemptState)),
	}
	if r.PixExpiresAt != nil {
		a.PixExpiresAt = r.PixExpiresAt.UTC()
	}
	return a, nil
}

func orZero[T any](p *T) T {
	var zero T
	if p == nil {
		return zero
	}
	return *p
}

// OpenCharge implements appcharge.StoreCharges through store_open_charge.
// The function raises for an amount the order does not owe or a cancelled
// order, which is false here; a charge of that kind already open is left as
// it is.
func (*StoreCharges) OpenCharge(ctx context.Context, token shared.Secret, id shared.ChargeID, kind order.PaymentKind, amount shared.Money) (bool, error) {
	db, err := conn(ctx)
	if err != nil {
		return false, err
	}
	if !hasStore(ctx) {
		return false, errStoreScope
	}
	var row struct {
		Answer *string `gorm:"column:answer"`
	}
	// A savepoint, so a refusal of the function does not abort the
	// transaction the use case goes on in.
	err = db.Transaction(func(tx *gorm.DB) error {
		return tx.Raw(`SELECT store_open_charge(?, CAST(? AS uuid), ?, CAST(? AS bigint))::text AS answer`,
			token.Reveal(), id.String(), string(kind), amount.Cents()).Scan(&row).Error
	})
	if isInvalidParameter(err) {
		return false, nil
	}
	if err != nil {
		return false, wrap("open the store page charge", err)
	}
	// The function answers true when it made the charge, false when the token
	// names no order, and may name an existing open charge instead.
	return row.Answer != nil && *row.Answer != "false" && *row.Answer != "f", nil
}

// AddAttempt implements appcharge.StoreCharges through
// store_add_charge_attempt. The function refuses a fee rate that is not the
// store's own (ADR 0048 choice E) as it refuses a bad attempt: false here,
// as for a Cobrança that is no longer open.
func (*StoreCharges) AddAttempt(ctx context.Context, token shared.Secret, a appcharge.NewAttempt) (bool, error) {
	db, err := conn(ctx)
	if err != nil {
		return false, err
	}
	if !hasStore(ctx) {
		return false, errStoreScope
	}
	var installment, payload, image, invoice *string
	for dst, v := range map[**string]string{&installment: a.Refs.Installment, &payload: a.PixPayload, &image: a.PixImage, &invoice: a.Refs.InvoiceURL} {
		if v != "" {
			s := v
			*dst = &s
		}
	}
	anticipation, source := models.AnticipationColumns(a.Price)
	var expiry *time.Time
	if !a.Refs.PixExpiry.IsZero() {
		t := a.Refs.PixExpiry.UTC()
		expiry = &t
	}
	var ok bool
	err = db.Transaction(func(tx *gorm.DB) error { // a savepoint, as in OpenCharge
		return tx.Raw(`SELECT store_add_charge_attempt(?, CAST(? AS uuid), CAST(? AS uuid), ?, CAST(? AS text), ?, CAST(? AS int),
			CAST(? AS bigint), CAST(? AS bigint), CAST(? AS int), CAST(? AS bigint), CAST(? AS text),
			CAST(? AS timestamptz), CAST(? AS text), CAST(? AS text), CAST(? AS text))`,
			token.Reveal(), a.Charge.String(), a.ID.String(), a.Refs.Payment, installment, string(a.Method), a.Installments,
			a.Price.CardCost.Cents(), a.Price.Fee.Cents(), a.Price.FeeRate.BasisPoints(), anticipation, source,
			expiry, payload, image, invoice).Scan(&ok).Error
	})
	if isInvalidParameter(err) {
		return false, nil
	}
	return ok, wrap("record the attempt", err)
}

// StoreOrderDocuments implements appcharge.OrderDocuments over
// store_order_document (0032, ADR 0042): the sealed CPF or CNPJ of the store
// page order with a tracking token, opened with box. It never writes.
type StoreOrderDocuments struct{ box DocumentBox }

// NewStoreOrderDocuments returns the reader, opening documents with box
// (PERSONAL_DATA_KEYS).
func NewStoreOrderDocuments(box DocumentBox) *StoreOrderDocuments {
	return &StoreOrderDocuments{box: box}
}

// OrderDocument implements appcharge.OrderDocuments in a store page scope;
// ok is false for an unknown token and an order without a document.
func (d *StoreOrderDocuments) OrderDocument(ctx context.Context, token shared.Secret) (customer.Document, bool, error) {
	db, err := conn(ctx)
	if err != nil {
		return customer.Document{}, false, err
	}
	if !hasStore(ctx) {
		return customer.Document{}, false, errStoreScope
	}
	var rows []struct {
		OrderID    string  `gorm:"column:order_id"`
		Kind       *string `gorm:"column:document_kind"`
		Ciphertext []byte  `gorm:"column:document_ciphertext"`
		KeyID      *string `gorm:"column:document_key_id"`
	}
	err = db.Raw(`SELECT order_id::text AS order_id, document_kind, document_ciphertext, document_key_id
		FROM store_order_document(?)`, token.Reveal()).Scan(&rows).Error
	if err != nil {
		return customer.Document{}, false, wrap("read the order's document for the store page", err)
	}
	if len(rows) == 0 {
		return customer.Document{}, false, nil
	}
	r := rows[0]
	doc, err := openDocument(d.box, "order", txScope(ctx).TenantID, r.OrderID, documentRow{Kind: r.Kind, Ciphertext: r.Ciphertext, KeyID: r.KeyID})
	if err != nil {
		return customer.Document{}, false, err
	}
	return doc, !doc.IsZero(), nil
}
