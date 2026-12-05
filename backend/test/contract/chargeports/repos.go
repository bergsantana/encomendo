package chargeports

import (
	"context"
	"errors"
	"testing"
	"time"

	appcharge "github.com/bergsantana/encomendo/backend/internal/app/charge"
	appshared "github.com/bergsantana/encomendo/backend/internal/app/shared"
	"github.com/bergsantana/encomendo/backend/internal/domain/charge"
	"github.com/bergsantana/encomendo/backend/internal/domain/order"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// Store is one store of the suites, with a staff user.
type Store struct {
	Tenant shared.TenantID
	User   shared.UserID
}

// Staff returns the staff scope of the store.
func (s Store) Staff() appshared.Scope { return appshared.Scope{TenantID: s.Tenant, UserID: s.User} }

// System returns the store's system scope, the worker's.
func (s Store) System() appshared.Scope { return appshared.Scope{TenantID: s.Tenant, System: true} }

// Page returns the store page scope.
func (s Store) Page() appshared.Scope { return appshared.Scope{TenantID: s.Tenant, Store: true} }

// StoreOrder is an order the store page knows by token, owing Owed cents.
type StoreOrder struct {
	ID    shared.OrderID
	Token shared.Secret
	Owed  int64
}

// ReposHarness is every repository of the charge context with what the
// suites need to seed around them: stores, orders (Postgres has foreign keys
// from a charge to its order), webhook events (only the webhook function
// writes one).
type ReposHarness struct {
	Accounts     appcharge.Accounts
	Charges      appcharge.Charges
	StoreCharges appcharge.StoreCharges
	Inbox        appcharge.Inbox
	Reports      appcharge.Reports
	Tx           appshared.TxManager
	NewID        func() shared.ID
	// NewStore returns a new store with a staff user.
	NewStore func(t *testing.T) Store
	// NewOrder returns an order of the store, for a staff charge.
	NewOrder func(t *testing.T, tenant shared.TenantID) shared.OrderID
	// NewStoreOrder returns an order the store page finds by its token, with
	// what it owes.
	NewStoreOrder func(t *testing.T, tenant shared.TenantID) StoreOrder
	// Deliver puts a webhook event in the store's inbox as the webhook
	// function would, and reports whether it was stored (false for an event
	// id the store already has). The store must have an account.
	Deliver func(t *testing.T, s Store, providerEventID string, body string) bool
}

type reposCase struct {
	name string
	run  func(*testing.T, ReposHarness)
}

// RunReposContract runs every case of the charge repositories' contract;
// fresh makes a new harness for each. A fake that fails it is a bug.
func RunReposContract(t *testing.T, fresh func(t *testing.T) ReposHarness) {
	t.Helper()
	var all []reposCase
	for _, group := range [][]reposCase{accountCases, unlinkCases, chargeCases, storeCases, inboxCases, reportCases} {
		all = append(all, group...)
	}
	for _, c := range all {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			c.run(t, fresh(t))
		})
	}
}

// in runs fn in a transaction with the scope.
func (h ReposHarness) in(t *testing.T, s appshared.Scope, fn func(ctx context.Context) error) error {
	t.Helper()
	return h.Tx.WithinTx(appshared.WithScope(context.Background(), s), fn)
}

// must runs fn and fails the test on its error.
func (h ReposHarness) must(t *testing.T, s appshared.Scope, fn func(ctx context.Context) error) {
	t.Helper()
	if err := h.in(t, s, fn); err != nil {
		t.Fatal(err)
	}
}

func brl(t *testing.T, cents int64) shared.Money {
	t.Helper()
	m, err := shared.NewMoney(cents, "BRL")
	if err != nil {
		t.Fatal(err)
	}
	return m
}

var when = time.Date(2026, 12, 2, 15, 0, 0, 0, time.UTC)

// secretsFor returns account secrets with a ref unique to the call.
func (h ReposHarness) secretsFor() appcharge.AccountSecrets {
	id := h.NewID()
	ref := "ref" + id.String() // 39 characters of letters, digits and '-'
	s := appcharge.AccountSecrets{Ref: ref, KeyCiphertext: []byte("sealed-" + id.String()), KeyID: "k1"}
	copy(s.WebhookTokenHash[:], id[:])
	copy(s.WebhookTokenHash[16:], id[:])
	return s
}

// newAccount opens an account of the store, optionally approved.
func (h ReposHarness) newAccount(t *testing.T, s Store, approved bool) (*charge.Account, appcharge.AccountSecrets) {
	t.Helper()
	a, err := charge.OpenAccount(charge.OpenAccountSpec{
		Tenant: s.Tenant, ID: shared.PaymentAccountID(h.NewID()), ProviderAccount: "acc_1", Wallet: "wal_1",
		Terms: charge.TermsAcceptance{Version: appcharge.TermsVersion, By: s.User, At: when}, Now: when,
	})
	if err != nil {
		t.Fatal(err)
	}
	sec := h.secretsFor()
	h.must(t, s.Staff(), func(ctx context.Context) error { return h.Accounts.Create(ctx, a, sec) })
	if approved {
		h.must(t, s.Staff(), func(ctx context.Context) error {
			got, _, err := h.Accounts.ByTenant(ctx, s.Tenant)
			if err != nil {
				return err
			}
			if _, err := got.UpdateState(charge.AccountApproved, ""); err != nil {
				return err
			}
			a = got
			return h.Accounts.Save(ctx, got)
		})
	}
	return a, sec
}

func isConflict(err error) bool { return errors.Is(err, shared.ErrConflict) }

// rates are the rates every attempt of the suites is priced with.
func rates(t *testing.T) charge.Rates {
	t.Helper()
	r, err := charge.NewRates([]charge.RateBand{{UpTo: 1, BasisPoints: 299}, {UpTo: 6, BasisPoints: 349}, {UpTo: 12, BasisPoints: 399}}, 49)
	if err != nil {
		t.Fatal(err)
	}
	return r
}

// newCharge builds an unsaved staff charge of cents on the order, made at at.
func (h ReposHarness) newCharge(t *testing.T, s Store, ord shared.OrderID, cents int64, at time.Time) *charge.Charge {
	t.Helper()
	c, err := charge.New(charge.NewSpec{
		Tenant: s.Tenant, ID: shared.ChargeID(h.NewID()), Order: ord, Kind: order.PaymentDeposit, Amount: brl(t, cents),
		Origin: charge.OriginStaff, By: s.User, Now: at,
	})
	if err != nil {
		t.Fatal(err)
	}
	return c
}

// addPix adds a Pix attempt for provider payment id to c.
func (h ReposHarness) addPix(t *testing.T, c *charge.Charge, payment string, at time.Time) charge.Attempt {
	t.Helper()
	a, err := c.AddAttempt(charge.AttemptSpec{
		ID: shared.ChargeAttemptID(h.NewID()), Method: charge.MethodPix, Installments: 1, FeeRate: charge.DefaultFeeRate,
		Terms:    charge.CardTerms{Rates: rates(t), InstallmentCost: charge.InstallmentCostStore},
		Provider: charge.ProviderRefs{Payment: payment, PixExpiry: at.Add(10 * time.Hour)}, Now: at,
	})
	if err != nil {
		t.Fatal(err)
	}
	return a
}

// addCard adds a card attempt in n installments.
func (h ReposHarness) addCard(t *testing.T, c *charge.Charge, payment, installment string, n int, at time.Time) charge.Attempt {
	t.Helper()
	a, err := c.AddAttempt(charge.AttemptSpec{
		ID: shared.ChargeAttemptID(h.NewID()), Method: charge.MethodCard, Installments: n, FeeRate: charge.DefaultFeeRate,
		Terms:    charge.CardTerms{Rates: rates(t), InstallmentCost: charge.InstallmentCostClient},
		Provider: charge.ProviderRefs{Payment: payment, Installment: installment, InvoiceURL: "https://asaas.test/i/" + payment}, Now: at,
	})
	if err != nil {
		t.Fatal(err)
	}
	return a
}

// NewAccountForTest opens an approved account of the store through the
// harness's repository, for tests outside the suites.
func NewAccountForTest(t *testing.T, h ReposHarness, s Store) {
	t.Helper()
	h.newAccount(t, s, true)
}
