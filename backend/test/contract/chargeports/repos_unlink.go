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

// unlinkCases are the Accounts methods of "Desvincular conta do Asaas" (ADR
// 0047).
var unlinkCases = []reposCase{
	{"Delete forgets the account, checks the version, and a new account may follow", accountDelete},
	{"only the store's staff deletes an account", accountDeleteScopes},
	{"the store page opens no Cobrança and adds no attempt once the account is gone", accountDeletedStopsTheStorePage},
	{"InUse counts what is open and names the orders behind it", accountInUse},
	{"a store with nothing open is not in use", accountNotInUse},
	{"InUse counts the store page orders with a saldo and names them", accountInUseStoreBalances},
	{"the account locks need a transaction and the store's staff or system scope", accountLocks},
}

func accountDelete(t *testing.T, h ReposHarness) {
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
		if err := a.SetAnticipation(true); err != nil {
			return err
		}
		return h.Accounts.Save(ctx, a)
	})
	err := h.in(t, s.Staff(), func(ctx context.Context) error { return h.Accounts.Delete(ctx, stale) })
	if !errors.Is(err, shared.ErrVersionConflict) {
		t.Errorf("a stale delete: %v, want a version conflict", err)
	}
	var current *charge.Account
	h.must(t, s.Staff(), func(ctx context.Context) error {
		a, _, err := h.Accounts.ByTenant(ctx, s.Tenant)
		current = a
		return err
	})
	h.must(t, s.Staff(), func(ctx context.Context) error { return h.Accounts.Delete(ctx, current) })
	err = h.in(t, s.Staff(), func(ctx context.Context) error {
		_, _, err := h.Accounts.ByTenant(ctx, s.Tenant)
		return err
	})
	if !errors.Is(err, appcharge.ErrAccountNotFound) {
		t.Errorf("ByTenant after Delete: %v, want not found", err)
	}
	if err := h.in(t, s.Staff(), func(ctx context.Context) error { return h.Accounts.Delete(ctx, current) }); !errors.Is(err, appcharge.ErrAccountNotFound) {
		t.Errorf("a second Delete: %v, want not found", err)
	}
	h.newAccount(t, s, false) // one account per store at a time: a new one fits
}

func accountDeletedStopsTheStorePage(t *testing.T, h ReposHarness) {
	s := h.NewStore(t)
	o := h.NewStoreOrder(t, s.Tenant)
	h.newAccount(t, s, true)
	open := shared.ChargeID(h.NewID())
	h.must(t, s.Page(), func(ctx context.Context) error {
		ok, err := h.StoreCharges.OpenCharge(ctx, o.Token, open, order.PaymentDeposit, brl(t, 1000))
		if err == nil && !ok {
			t.Error("OpenCharge answered false with an approved account")
		}
		return err
	})
	h.must(t, s.Staff(), func(ctx context.Context) error {
		a, _, err := h.Accounts.ByTenant(ctx, s.Tenant)
		if err != nil {
			return err
		}
		return h.Accounts.Delete(ctx, a)
	})
	price, err := charge.PriceOf(charge.PriceSpec{Amount: brl(t, 1000), Method: charge.MethodPix, Installments: 1, FeeRate: charge.DefaultFeeRate})
	if err != nil {
		t.Fatal(err)
	}
	h.must(t, s.Page(), func(ctx context.Context) error {
		opened, err := h.StoreCharges.OpenCharge(ctx, o.Token, shared.ChargeID(h.NewID()), order.PaymentBalance, brl(t, 1000))
		if err != nil || opened {
			t.Errorf("OpenCharge after the delete = %v, %v; want false", opened, err)
		}
		added, err := h.StoreCharges.AddAttempt(ctx, o.Token, appcharge.NewAttempt{
			ID: shared.ChargeAttemptID(h.NewID()), Charge: open, Method: charge.MethodPix, Installments: 1, Price: price,
			Refs:       charge.ProviderRefs{Payment: "pay_after", PixExpiry: time.Now().Add(time.Hour).UTC().Truncate(time.Second)},
			PixPayload: "00020126pix", PixImage: "iVBORw0KGgo=",
		})
		if err != nil || added {
			t.Errorf("AddAttempt after the delete = %v, %v; want false", added, err)
		}
		return nil
	})
}

func accountDeleteScopes(t *testing.T, h ReposHarness) {
	a := h.NewStore(t)
	b := h.NewStore(t)
	acc, _ := h.newAccount(t, a, false)
	for name, scope := range map[string]appshared.Scope{
		"the system scope": a.System(), "another store's staff": b.Staff(), "the store page": a.Page(),
	} {
		if err := h.in(t, scope, func(ctx context.Context) error { return h.Accounts.Delete(ctx, acc) }); err == nil {
			t.Errorf("%s deleted the account", name)
		}
	}
	if err := h.Accounts.Delete(context.Background(), acc); !errors.Is(err, appshared.ErrNoTransaction) {
		t.Errorf("Delete outside a transaction: %v", err)
	}
	h.must(t, a.Staff(), func(ctx context.Context) error {
		_, _, err := h.Accounts.ByTenant(ctx, a.Tenant)
		return err
	})
}

// openCharges stores, on three orders of s: an open Cobrança with a pending
// Pix code, one "A devolver" with a refund asked of it, and one contested
// whose only refund was asked long ago; and a cancelled one on a fourth.
func (h ReposHarness) openCharges(t *testing.T, s Store) []shared.OrderID {
	t.Helper()
	orders := []shared.OrderID{h.NewOrder(t, s.Tenant), h.NewOrder(t, s.Tenant), h.NewOrder(t, s.Tenant), h.NewOrder(t, s.Tenant)}
	open := h.newCharge(t, s, orders[0], 10000, when)
	h.addPix(t, open, "pay_open", when)
	toRefund := h.newCharge(t, s, orders[1], 20000, when)
	if err := toRefund.MarkToRefund(h.addPix(t, toRefund, "pay_to_refund", when).ID()); err != nil {
		t.Fatal(err)
	}
	contested := h.newCharge(t, s, orders[2], 30000, when)
	a := h.addPix(t, contested, "pay_contested", when)
	if err := contested.MarkToRefund(a.ID()); err != nil {
		t.Fatal(err)
	}
	if err := contested.Contest(a.ID()); err != nil {
		t.Fatal(err)
	}
	cancelled := h.newCharge(t, s, orders[3], 40000, when)
	h.addPix(t, cancelled, "pay_cancelled", when)
	if err := cancelled.Cancel(); err != nil {
		t.Fatal(err)
	}
	h.must(t, s.Staff(), func(ctx context.Context) error {
		for _, c := range []*charge.Charge{open, toRefund, contested, cancelled} {
			if err := h.Charges.Create(ctx, c); err != nil {
				return err
			}
		}
		for _, n := range []appcharge.Note{
			{ID: h.NewID(), Charge: toRefund.ID(), Kind: appcharge.NoteRefundRequested, By: s.User, Amount: brl(t, 20000), At: when},
			{ID: h.NewID(), Charge: contested.ID(), Kind: appcharge.NoteRefundRequested, By: s.User, Amount: brl(t, 30000), At: when.Add(-60 * 24 * time.Hour)},
		} {
			if err := h.Charges.Note(ctx, n); err != nil {
				return err
			}
		}
		return nil
	})
	return orders[:3]
}

func accountInUse(t *testing.T, h ReposHarness) {
	s := h.NewStore(t)
	h.newAccount(t, s, true)
	busy := h.openCharges(t, s)
	if !h.Deliver(t, s, "evt_waiting", `{"id":"evt_waiting","event":"PAYMENT_RECEIVED"}`) {
		t.Fatal("the event was not stored")
	}
	quiet := h.NewStore(t) // another store's charges never count
	h.newAccount(t, quiet, true)
	h.openCharges(t, quiet)
	since := when.Add(-30 * 24 * time.Hour)
	h.must(t, s.Staff(), func(ctx context.Context) error {
		got, err := h.Accounts.InUse(ctx, s.Tenant, since, 20)
		if err != nil {
			return err
		}
		want := charge.OpenItems{Charges: 1, Payments: 1, ToRefund: 1, Contested: 1, Refunds: 1, WebhookEvents: 1}
		if got.Items != want {
			t.Errorf("open = %+v, want %+v", got.Items, want)
		}
		if !sameOrders(got.Orders, busy) {
			t.Errorf("orders = %+v, want %v", got.Orders, busy)
		}
		two, err := h.Accounts.InUse(ctx, s.Tenant, since, 2)
		if err == nil && len(two.Orders) != 2 {
			t.Errorf("limit 2 named %d orders", len(two.Orders))
		}
		return err
	})
}

func sameOrders(got []appcharge.OrderRef, want []shared.OrderID) bool {
	if len(got) != len(want) {
		return false
	}
	seen := map[shared.OrderID]bool{}
	for _, o := range got {
		seen[o.ID] = true
	}
	for _, id := range want {
		if !seen[id] {
			return false
		}
	}
	return true
}

// A store page order with a saldo can only be paid through the account, so
// it keeps the account in use (ADR 0048 choice J); another store's never
// counts.
func accountInUseStoreBalances(t *testing.T, h ReposHarness) {
	s := h.NewStore(t)
	h.newAccount(t, s, true)
	o := h.NewStoreOrder(t, s.Tenant)
	other := h.NewStore(t)
	h.newAccount(t, other, true)
	h.NewStoreOrder(t, other.Tenant)
	h.must(t, s.Staff(), func(ctx context.Context) error {
		got, err := h.Accounts.InUse(ctx, s.Tenant, when, 20)
		if err != nil {
			return err
		}
		if want := (charge.OpenItems{StoreBalances: 1}); got.Items != want {
			t.Errorf("open = %+v, want %+v", got.Items, want)
		}
		if !sameOrders(got.Orders, []shared.OrderID{o.ID}) {
			t.Errorf("orders = %+v, want the store page order", got.Orders)
		}
		return nil
	})
}

func accountNotInUse(t *testing.T, h ReposHarness) {
	s := h.NewStore(t)
	h.newAccount(t, s, true)
	h.must(t, s.Staff(), func(ctx context.Context) error {
		got, err := h.Accounts.InUse(ctx, s.Tenant, when, 20)
		if err == nil && (got.Items.Any() || len(got.Orders) != 0) {
			t.Errorf("a quiet store is in use: %+v", got)
		}
		return err
	})
}

func accountLocks(t *testing.T, h ReposHarness) {
	a := h.NewStore(t)
	b := h.NewStore(t)
	for name, lock := range map[string]func(ctx context.Context, tenant shared.TenantID) error{
		"LockShared": h.Accounts.LockShared, "LockExclusive": h.Accounts.LockExclusive,
	} {
		h.must(t, a.Staff(), func(ctx context.Context) error { return lock(ctx, a.Tenant) })
		h.must(t, a.System(), func(ctx context.Context) error { return lock(ctx, a.Tenant) })
		if err := h.in(t, b.Staff(), func(ctx context.Context) error { return lock(ctx, a.Tenant) }); err == nil {
			t.Errorf("%s: another store's staff took the lock", name)
		}
		if err := h.in(t, a.Page(), func(ctx context.Context) error { return lock(ctx, a.Tenant) }); err == nil {
			t.Errorf("%s: the store page took the lock", name)
		}
		if err := lock(context.Background(), a.Tenant); !errors.Is(err, appshared.ErrNoTransaction) {
			t.Errorf("%s outside a transaction: %v", name, err)
		}
	}
}
