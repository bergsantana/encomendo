package chargeports

import (
	"context"
	"errors"
	"testing"

	appcharge "github.com/bergsantana/encomendo/backend/internal/app/charge"
	appshared "github.com/bergsantana/encomendo/backend/internal/app/shared"
	"github.com/bergsantana/encomendo/backend/internal/domain/charge"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

var accountCases = []reposCase{
	{"an account round-trips with its secrets beside it", accountRoundTrip},
	{"a store has one account, and a reference names one store", accountUnique},
	{"Save changes the state, settings and terms, and checks the version", accountSave},
	{"Refreshed records the time and never the version", accountRefreshed},
	{"an unknown account is not found", accountUnknown},
	{"another store, the store page and a missing transaction are refused", accountScopes},
	{"the system scope reads and saves the account of its store", accountSystem},
}

func accountRoundTrip(t *testing.T, h ReposHarness) {
	s := h.NewStore(t)
	a, sec := h.newAccount(t, s, false)
	h.must(t, s.Staff(), func(ctx context.Context) error {
		got, gotSec, err := h.Accounts.ByTenant(ctx, s.Tenant)
		if err != nil {
			return err
		}
		if got.Record() != a.Record() {
			t.Errorf("account = %+v, want %+v", got.Record(), a.Record())
		}
		if gotSec.Ref != sec.Ref || gotSec.KeyID != sec.KeyID || string(gotSec.KeyCiphertext) != string(sec.KeyCiphertext) || gotSec.WebhookTokenHash != sec.WebhookTokenHash {
			t.Errorf("secrets = %+v, want %+v", gotSec, sec)
		}
		return nil
	})
}

func accountUnique(t *testing.T, h ReposHarness) {
	s := h.NewStore(t)
	a, sec := h.newAccount(t, s, false)
	other := h.NewStore(t)
	b, err := charge.OpenAccount(charge.OpenAccountSpec{
		Tenant: s.Tenant, ID: shared.PaymentAccountID(h.NewID()), ProviderAccount: "acc_2", Wallet: "wal_2",
		Terms: charge.TermsAcceptance{Version: 1, By: s.User, At: when}, Now: when,
	})
	if err != nil {
		t.Fatal(err)
	}
	err = h.in(t, s.Staff(), func(ctx context.Context) error { return h.Accounts.Create(ctx, b, h.secretsFor()) })
	if !isConflict(err) {
		t.Errorf("a second account for the store: %v, want a conflict", err)
	}
	c, err := charge.OpenAccount(charge.OpenAccountSpec{
		Tenant: other.Tenant, ID: shared.PaymentAccountID(h.NewID()), ProviderAccount: "acc_3", Wallet: "wal_3",
		Terms: charge.TermsAcceptance{Version: 1, By: other.User, At: when}, Now: when,
	})
	if err != nil {
		t.Fatal(err)
	}
	err = h.in(t, other.Staff(), func(ctx context.Context) error { return h.Accounts.Create(ctx, c, sec) })
	if !isConflict(err) {
		t.Errorf("a reference already used by another store: %v, want a conflict", err)
	}
	_ = a
}

func accountSave(t *testing.T, h ReposHarness) {
	s := h.NewStore(t)
	h.newAccount(t, s, true)
	var stale *charge.Account
	h.must(t, s.Staff(), func(ctx context.Context) error {
		a, _, err := h.Accounts.ByTenant(ctx, s.Tenant)
		stale = a
		return err
	})
	h.must(t, s.Staff(), func(ctx context.Context) error {
		a, _, err := h.Accounts.ByTenant(ctx, s.Tenant)
		if err != nil {
			return err
		}
		if err := a.SetInstallmentCost(charge.InstallmentCostClient); err != nil {
			return err
		}
		if err := a.SetAnticipation(true); err != nil {
			return err
		}
		if err := a.SetAnticipationPayer(charge.AnticipationPayerClient); err != nil {
			return err
		}
		if _, err := a.UpdateState(charge.AccountRejected, "Documentos recusados"); err != nil {
			return err
		}
		return h.Accounts.Save(ctx, a)
	})
	h.must(t, s.Staff(), func(ctx context.Context) error {
		a, _, err := h.Accounts.ByTenant(ctx, s.Tenant)
		if err != nil {
			return err
		}
		state, reason := a.State()
		if state != charge.AccountRejected || reason != "Documentos recusados" || !a.Anticipation() ||
			a.AnticipationPayer() != charge.AnticipationPayerClient || a.InstallmentCost() != charge.InstallmentCostClient || a.Version() != 3 {
			t.Errorf("saved account = %+v (version %d)", a.Record(), a.Version())
		}
		return nil
	})
	err := h.in(t, s.Staff(), func(ctx context.Context) error { return h.Accounts.Save(ctx, stale) })
	if !errors.Is(err, shared.ErrVersionConflict) {
		t.Errorf("a stale save: %v, want a version conflict", err)
	}
}

func accountRefreshed(t *testing.T, h ReposHarness) {
	s := h.NewStore(t)
	h.newAccount(t, s, false)
	h.must(t, s.Staff(), func(ctx context.Context) error { return h.Accounts.Refreshed(ctx, s.Tenant, when) })
	h.must(t, s.Staff(), func(ctx context.Context) error {
		a, _, err := h.Accounts.ByTenant(ctx, s.Tenant)
		if err == nil && a.Version() != 1 {
			t.Errorf("version = %d after Refreshed, want 1", a.Version())
		}
		return err
	})
}

func accountUnknown(t *testing.T, h ReposHarness) {
	s := h.NewStore(t)
	err := h.in(t, s.Staff(), func(ctx context.Context) error {
		_, _, err := h.Accounts.ByTenant(ctx, s.Tenant)
		return err
	})
	if !errors.Is(err, appcharge.ErrAccountNotFound) {
		t.Errorf("ByTenant: %v", err)
	}
	if err := h.in(t, s.Staff(), func(ctx context.Context) error { return h.Accounts.Refreshed(ctx, s.Tenant, when) }); !errors.Is(err, appcharge.ErrAccountNotFound) {
		t.Errorf("Refreshed: %v", err)
	}
}

func accountScopes(t *testing.T, h ReposHarness) {
	a := h.NewStore(t)
	b := h.NewStore(t)
	acc, _ := h.newAccount(t, a, false)
	calls := map[string]func(ctx context.Context) error{
		"ByTenant":  func(ctx context.Context) error { _, _, err := h.Accounts.ByTenant(ctx, a.Tenant); return err },
		"Create":    func(ctx context.Context) error { return h.Accounts.Create(ctx, acc, h.secretsFor()) },
		"Save":      func(ctx context.Context) error { return h.Accounts.Save(ctx, acc) },
		"Refreshed": func(ctx context.Context) error { return h.Accounts.Refreshed(ctx, a.Tenant, when) },
	}
	for name, call := range calls {
		if err := h.in(t, b.Staff(), call); err == nil {
			t.Errorf("%s: another store's staff was served", name)
		}
		if err := h.in(t, a.Page(), call); err == nil {
			t.Errorf("%s: the store page was served", name)
		}
		if err := call(context.Background()); !errors.Is(err, appshared.ErrNoTransaction) {
			t.Errorf("%s outside a transaction: %v", name, err)
		}
	}
}

func accountSystem(t *testing.T, h ReposHarness) {
	s := h.NewStore(t)
	h.newAccount(t, s, false)
	h.must(t, s.System(), func(ctx context.Context) error {
		a, _, err := h.Accounts.ByTenant(ctx, s.Tenant)
		if err != nil {
			return err
		}
		if _, err := a.UpdateState(charge.AccountUnderReview, ""); err != nil {
			return err
		}
		if err := h.Accounts.Save(ctx, a); err != nil {
			return err
		}
		return h.Accounts.Refreshed(ctx, s.Tenant, when)
	})
}
