package postgres

import (
	"context"
	"errors"
	"fmt"
	"time"

	"gorm.io/gorm"

	"github.com/bergsantana/encomendo/backend/internal/adapter/postgres/models"
	appcharge "github.com/bergsantana/encomendo/backend/internal/app/charge"
	"github.com/bergsantana/encomendo/backend/internal/domain/charge"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// chargeScope returns the transaction's connection for a call on tenant of
// the charge context's staff-only tables (0029): a staff scope or the
// system scope of that store. A store page scope, or another store, is
// refused before any SQL; RLS would show it nothing, which a read can't tell
// from an empty store. The refusal matches no sentinel: it is a bug.
func chargeScope(ctx context.Context, tenant shared.TenantID) (*gorm.DB, error) {
	db, err := conn(ctx)
	if err != nil {
		return nil, err
	}
	s := txScope(ctx)
	if s.Store || tenant.IsZero() || s.TenantID != tenant || (s.UserID.IsZero() && !s.System) {
		return nil, errChargeScope
	}
	return db, nil
}

var errChargeScope = errors.New("postgres: the charge tables need a staff or system scope of the store the call names")

// PaymentAccounts implements appcharge.Accounts on payment_accounts (0029).
// The table is staff-and-system under RLS, and the repository refuses any
// other scope. The key's ciphertext and the webhook token's hash live in the
// row beside the domain's fields and are never part of the Account.
type PaymentAccounts struct{}

var _ appcharge.Accounts = (*PaymentAccounts)(nil)

// NewPaymentAccounts returns the payment accounts repository.
func NewPaymentAccounts() *PaymentAccounts { return &PaymentAccounts{} }

// ByTenant implements appcharge.Accounts.
func (*PaymentAccounts) ByTenant(ctx context.Context, tenant shared.TenantID) (*charge.Account, appcharge.AccountSecrets, error) {
	db, err := chargeScope(ctx, tenant)
	if err != nil {
		return nil, appcharge.AccountSecrets{}, err
	}
	var rows []models.PaymentAccount
	err = db.Table("payment_accounts").Select(models.PaymentAccountColumns).Where("tenant_id = ?", tenant.String()).Find(&rows).Error
	if err != nil {
		return nil, appcharge.AccountSecrets{}, wrap("read the payment account", err)
	}
	if len(rows) == 0 {
		return nil, appcharge.AccountSecrets{}, appcharge.ErrAccountNotFound
	}
	a, sec, err := rows[0].ToDomain()
	if err != nil {
		return nil, appcharge.AccountSecrets{}, fmt.Errorf("stored payment account is invalid: %s", err.Error())
	}
	return a, sec, nil
}

// Create implements appcharge.Accounts. A second account for the store, or
// a reference already used, is shared.ErrConflict.
func (*PaymentAccounts) Create(ctx context.Context, a *charge.Account, s appcharge.AccountSecrets) error {
	db, err := chargeScope(ctx, a.TenantID())
	if err != nil {
		return err
	}
	row, err := models.PaymentAccountFromDomain(a, s)
	if err != nil {
		return fmt.Errorf("encode the payment account: %w", err)
	}
	return wrap("insert the payment account", db.Create(&row).Error)
}

// Save implements appcharge.Accounts, with the optimistic lock on version.
func (*PaymentAccounts) Save(ctx context.Context, a *charge.Account) error {
	db, err := chargeScope(ctx, a.TenantID())
	if err != nil {
		return err
	}
	cols, err := models.PaymentAccountUpdate(a, a.Version()+1)
	if err != nil {
		return fmt.Errorf("encode the payment account: %w", err)
	}
	res := db.Table("payment_accounts").Where("tenant_id = ? AND id = ? AND version = ?", a.TenantID().String(), a.ID().String(), a.Version()).Updates(cols)
	ok, err := affected(res, "update the payment account")
	if err != nil || ok {
		return err
	}
	var n int64
	if err := db.Table("payment_accounts").Where("tenant_id = ? AND id = ?", a.TenantID().String(), a.ID().String()).Count(&n).Error; err != nil {
		return wrap("check the payment account", err)
	}
	if n == 0 {
		return appcharge.ErrAccountNotFound
	}
	return shared.ErrVersionConflict
}

// Refreshed implements appcharge.Accounts. It writes the refresh time only:
// the audit trigger ignores such an update (0029).
func (*PaymentAccounts) Refreshed(ctx context.Context, tenant shared.TenantID, at time.Time) error {
	db, err := chargeScope(ctx, tenant)
	if err != nil {
		return err
	}
	res := db.Table("payment_accounts").Where("tenant_id = ?", tenant.String()).Update("last_refreshed_at", at.UTC())
	ok, err := affected(res, "record the refresh")
	if err != nil {
		return err
	}
	if !ok {
		return appcharge.ErrAccountNotFound
	}
	return nil
}
