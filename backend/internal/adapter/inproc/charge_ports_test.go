package inproc_test

import (
	"context"
	"errors"
	"testing"

	"github.com/bergsantana/encomendo/backend/internal/adapter/inproc"
	appcharge "github.com/bergsantana/encomendo/backend/internal/app/charge"
	apporder "github.com/bergsantana/encomendo/backend/internal/app/order"
	appshared "github.com/bergsantana/encomendo/backend/internal/app/shared"
	sharedfake "github.com/bergsantana/encomendo/backend/internal/app/shared/fake"
	apptenancy "github.com/bergsantana/encomendo/backend/internal/app/tenancy"
	"github.com/bergsantana/encomendo/backend/internal/domain/charge"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
	"github.com/bergsantana/encomendo/backend/internal/domain/tenancy"
	"github.com/bergsantana/encomendo/backend/internal/domain/workflow"
)

type staffOrders struct{ view apporder.View }

func (s staffOrders) Get(context.Context, shared.OrderID) (apporder.View, error) { return s.view, nil }

type storeOrders struct{ due apporder.OrderDue }

func (s storeOrders) DueFor(context.Context, shared.OrderID) (apporder.OrderDue, error) {
	return s.due, nil
}

func staffView(t *testing.T, phase workflow.Phase, owed, balance int64) apporder.View {
	t.Helper()
	return apporder.View{
		ID: shared.OrderID{1}, Number: "P-0231", Status: apporder.StatusView{Phase: phase},
		Total: money(t, 100_000), DepositOwed: money(t, owed), BalanceDue: money(t, balance),
	}
}

// DueFor reads in the scope it runs in: the staff view for a staff scope,
// the client read model for a store page, and never another store's order.
func TestChargeOrders_DueForFollowsTheScope(t *testing.T) {
	t.Parallel()
	tenant := shared.TenantID{7}
	staff := staffOrders{view: staffView(t, workflow.PhaseAwaitingDeposit, 50_000, 100_000)}
	store := storeOrders{due: apporder.OrderDue{Number: "P-0232", Currency: "BRL", DepositOwed: money(t, 10), BalanceDue: money(t, 20), Total: money(t, 30)}}
	port := inproc.NewChargeOrders(nil, staff, store)

	staffCtx := appshared.WithScope(context.Background(), appshared.Scope{TenantID: tenant, UserID: shared.UserID{1}})
	due, err := port.DueFor(staffCtx, tenant, shared.OrderID{1})
	if err != nil || due.Number != "P-0231" || due.DepositOwed.Cents() != 50_000 || !due.AwaitingDeposit || due.Closed || due.Currency != "BRL" {
		t.Errorf("staff = %+v, %v", due, err)
	}
	pageCtx := appshared.WithScope(context.Background(), appshared.Scope{TenantID: tenant, Store: true})
	if due, err = port.DueFor(pageCtx, tenant, shared.OrderID{1}); err != nil || due.Number != "P-0232" || due.Total.Cents() != 30 {
		t.Errorf("store page = %+v, %v", due, err)
	}
	if _, err = port.DueFor(pageCtx, shared.TenantID{8}, shared.OrderID{1}); !errors.Is(err, shared.ErrForbidden) {
		t.Errorf("another store's order = %v, want forbidden", err)
	}
}

func TestChargeOrders_DueForStaffClosesCancelledAndHandedOver(t *testing.T) {
	t.Parallel()
	tenant := shared.TenantID{7}
	ctx := appshared.WithScope(context.Background(), appshared.Scope{TenantID: tenant, UserID: shared.UserID{1}})
	for _, phase := range []workflow.Phase{workflow.PhaseCancelled, workflow.PhaseHandedOver} {
		port := inproc.NewChargeOrders(nil, staffOrders{view: staffView(t, phase, 0, 0)}, storeOrders{})
		if due, err := port.DueFor(ctx, tenant, shared.OrderID{1}); err != nil || !due.Closed {
			t.Errorf("%s = %+v, %v; want closed", phase, due, err)
		}
	}
	// A sinal still owed in a later phase is not "awaiting the deposit".
	port := inproc.NewChargeOrders(nil, staffOrders{view: staffView(t, workflow.PhaseSourcing, 5, 10)}, storeOrders{})
	if due, _ := port.DueFor(ctx, tenant, shared.OrderID{1}); due.AwaitingDeposit {
		t.Errorf("sourcing order awaits the deposit: %+v", due)
	}
}

type tenancyFacts struct {
	view apptenancy.StoreDefaultsView
	err  error
}

func (t tenancyFacts) StoreDefaults(context.Context) (apptenancy.StoreDefaultsView, error) {
	return t.view, t.err
}

func TestChargeStore_FactsGiveTheSlugTheZoneAndTheFeeRate(t *testing.T) {
	t.Parallel()
	port := inproc.NewChargeStore(tenancyFacts{view: apptenancy.StoreDefaultsView{Slug: "motopecas", TimeZone: tenancy.ZoneSaoPaulo, FeeBasisPoints: 250}})
	got, err := port.Facts(context.Background())
	if err != nil || got.Slug != "motopecas" || got.Zone == nil || got.Zone.String() != "America/Sao_Paulo" || got.FeeRate != 250 {
		t.Errorf("facts = %+v, %v", got, err)
	}
	if _, err := inproc.NewChargeStore(tenancyFacts{view: apptenancy.StoreDefaultsView{Slug: "x", TimeZone: "Mars/Base", FeeBasisPoints: 100}}).Facts(context.Background()); err == nil {
		t.Error("a bad zone was accepted")
	}
	// A rate out of 1 to 1000 never prices a payment (ADR 0048 choice E).
	for _, bp := range []int{0, 1001} {
		view := apptenancy.StoreDefaultsView{Slug: "x", TimeZone: tenancy.ZoneSaoPaulo, FeeBasisPoints: bp}
		if _, err := inproc.NewChargeStore(tenancyFacts{view: view}).Facts(context.Background()); !errors.Is(err, charge.ErrInvalidFeeRate) {
			t.Errorf("rate %d = %v, want an invalid fee rate", bp, err)
		}
	}
	if _, err := inproc.NewChargeStore(tenancyFacts{err: errBoom}).Facts(context.Background()); !errors.Is(err, errBoom) {
		t.Errorf("tenancy's error = %v", err)
	}
}

type settingsOnly struct {
	appcharge.StoreCharges
	approved bool
	cost     charge.InstallmentCost
	err      error
}

func (s settingsOnly) Settings(context.Context) (appcharge.StoreSettings, error) {
	return appcharge.StoreSettings{
		Approved: s.approved, InstallmentCost: s.cost, Anticipation: s.approved, AnticipationPayer: charge.AnticipationPayerClient,
	}, s.err
}

func TestStorefrontPayments_SettingsAskTheStoreSettings(t *testing.T) {
	t.Parallel()
	ctx := appshared.WithScope(context.Background(), appshared.Scope{TenantID: shared.TenantID{7}, Store: true})
	tx := sharedfake.NewTxManager()
	got, err := inproc.NewStorefrontPayments(settingsOnly{approved: true, cost: charge.InstallmentCostClient}, tx).Settings(ctx)
	if err != nil || !got.Approved || got.InstallmentCost != charge.InstallmentCostClient || !got.Anticipation ||
		got.AnticipationPayer != charge.AnticipationPayerClient {
		t.Errorf("approved = %+v, %v", got, err)
	}
	if got, err := inproc.NewStorefrontPayments(settingsOnly{}, tx).Settings(ctx); err != nil || got.Approved {
		t.Errorf("no account = %+v, %v", got, err)
	}
	if _, err := inproc.NewStorefrontPayments(settingsOnly{err: errBoom}, tx).Settings(ctx); !errors.Is(err, errBoom) {
		t.Errorf("settings error = %v", err)
	}
}
