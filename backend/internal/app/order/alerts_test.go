package order_test

import (
	"context"
	"errors"
	"testing"
	"time"

	apporder "github.com/bergsantana/encomendo/backend/internal/app/order"
	"github.com/bergsantana/encomendo/backend/internal/app/shared/authz"
	"github.com/bergsantana/encomendo/backend/internal/domain/order"
	"github.com/bergsantana/encomendo/backend/internal/domain/schedule"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

func (h *harness) checker(t *testing.T) *apporder.AlertChecker {
	t.Helper()
	c, err := apporder.NewAlertChecker(apporder.AlertDeps{Repo: h.repo, Workflows: h.workflows, Store: h.facts, Tx: h.tx, Clock: h.clock})
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func (h *harness) system(t *testing.T) context.Context {
	t.Helper()
	p, err := shared.NewSystemPrincipal(h.store)
	if err != nil {
		t.Fatal(err)
	}
	return authz.WithPrincipal(context.Background(), p)
}

func alertEntries(h *harness, id shared.OrderID) []order.HistoryEntry {
	var out []order.HistoryEntry
	for _, e := range h.repo.Written(h.store, id) {
		if e.Kind == order.HistoryAlert {
			out = append(out, e)
		}
	}
	return out
}

func TestNewAlertChecker_RefusesAMissingPort(t *testing.T) {
	t.Parallel()
	if _, err := apporder.NewAlertChecker(apporder.AlertDeps{}); err == nil {
		t.Error("a checker with no ports was made")
	}
}

func TestMarkAlerts_SystemOnly(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	if _, err := h.checker(t).MarkAlerts(h.owner(t)); !errors.Is(err, authz.ErrNotSystem) {
		t.Errorf("an owner: err = %v, want ErrNotSystem", err)
	}
}

// TestMarkAlerts_EntryOnce: a late item is noted once, by the system, and
// the order's version does not move (ADR 0032).
func TestMarkAlerts_EntryOnce(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	v := h.create(h.owner(t), t, nil).Order
	v = h.pay(h.staff(t), t, v, order.PaymentDeposit, v.DepositDue.Cents())
	h.clock.Set(start.Add(16 * 24 * time.Hour)) // 12-17: the banco, due 12-16, has not arrived
	got, err := h.checker(t).MarkAlerts(h.system(t))
	if err != nil {
		t.Fatal(err)
	}
	if got.Marked != 1 {
		t.Fatalf("marked %d, want 1", got.Marked)
	}
	entries := alertEntries(h, v.ID)
	if len(entries) != 1 || entries[0].Alert != schedule.AlertLate || !entries[0].By.IsZero() || entries[0].Item != v.Items[0].ID {
		t.Errorf("alert entries = %+v, want one Atrasada by the system", entries)
	}
	if again, err := h.checker(t).MarkAlerts(h.system(t)); err != nil || again.Marked != 0 {
		t.Errorf("a second check marked %d (%v), want 0", again.Marked, err)
	}
	if stored, _ := h.repo.Stored(h.store, v.ID); stored.Version != v.Version {
		t.Errorf("version = %d after the check, want %d", stored.Version, v.Version)
	}
}

// TestMarkAlerts_ClearsWhenTheAlertGoes: a mark goes with its alert, so a
// new one would be noted if it came back.
func TestMarkAlerts_ClearsWhenTheAlertGoes(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	v := h.create(h.owner(t), t, nil).Order
	v = h.pay(h.staff(t), t, v, order.PaymentDeposit, v.DepositDue.Cents())
	h.clock.Set(start.Add(16 * 24 * time.Hour))
	if _, err := h.checker(t).MarkAlerts(h.system(t)); err != nil {
		t.Fatal(err)
	}
	ok := order.CheckOK
	if err := h.svc.MovePurchased(h.staff(t), []apporder.PurchaseMoveInput{
		{Order: v.ID, Move: order.PurchaseMove{Item: v.Items[0].ID, To: order.ItemReceived, Check: &ok}},
	}); err != nil {
		t.Fatal(err)
	}
	got, err := h.checker(t).MarkAlerts(h.system(t))
	if err != nil || got.Cleared != 1 || got.Marked != 0 {
		t.Errorf("after the item arrived: %+v, %v; want one cleared", got, err)
	}
}
