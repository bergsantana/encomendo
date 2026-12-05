// Package billingports holds the contract suite of app/billing's
// Repository and Inbox ports. It runs against the in-memory fake
// (app/billing/fake) here and against adapter/postgres in
// test/integration/postgres/billing_contract_test.go, as encomendo_app with
// 0045's RLS, grants and triggers, so a fake that drifts from Postgres
// fails (backend/CLAUDE.md, Testing).
//
// RunProviderContract is the suite of the Provider port, Encomendo's Asaas
// parent account. It runs against adapter/asaas talking to fixtures copied
// from Asaas's documentation and against the same adapter talking to the dev
// fake (adapter/asaas/asaasfake), so a fake that drifts from what the
// adapter expects, or an adapter that drifts from the fixtures, fails there.
// It never calls Asaas.
package billingports

import (
	"context"
	"errors"
	"testing"
	"time"

	appbilling "github.com/bergsantana/encomendo/backend/internal/app/billing"
	appshared "github.com/bergsantana/encomendo/backend/internal/app/shared"
	"github.com/bergsantana/encomendo/backend/internal/domain/billing"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// Store is one store of the suite, with a staff user.
type Store struct {
	Tenant    shared.TenantID
	User      shared.UserID
	CreatedAt time.Time
}

// Staff is the store's staff scope.
func (s Store) Staff() appshared.Scope { return appshared.Scope{TenantID: s.Tenant, UserID: s.User} }

// System is the store's system scope, the worker's.
func (s Store) System() appshared.Scope { return appshared.Scope{TenantID: s.Tenant, System: true} }

// Page is the store page scope.
func (s Store) Page() appshared.Scope { return appshared.Scope{TenantID: s.Tenant, Store: true} }

// Harness is the billing ports with what the suite needs around them.
type Harness struct {
	Repo  appbilling.Repository
	Inbox appbilling.Inbox
	Tx    appshared.TxManager
	NewID func() shared.ID
	// NewStore returns a new store with a staff user and no subscription.
	NewStore func(t *testing.T) Store
	// Deliver stores a webhook event as asaas_billing_event would, and
	// reports false for an Asaas event id the store already has.
	Deliver func(t *testing.T, s Store, asaasEventID, body string) bool
	// NextAction reads the store's stored next action (zero for none).
	NextAction func(t *testing.T, s Store) time.Time
}

type contractCase struct {
	name string
	run  func(*testing.T, Harness)
}

// RunContract runs every case; fresh makes a harness for each. A fake that
// fails it is a bug.
func RunContract(t *testing.T, fresh func(t *testing.T) Harness) {
	t.Helper()
	var all []contractCase
	for _, group := range [][]contractCase{subscriptionCases, invoiceCases, paymentCases, inboxCases} {
		all = append(all, group...)
	}
	for _, c := range all {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			c.run(t, fresh(t))
		})
	}
}

// in runs fn in one transaction of scope.
func in(h Harness, scope appshared.Scope, fn func(ctx context.Context) error) error {
	return h.Tx.WithinTx(appshared.WithScope(context.Background(), scope), fn)
}

// must runs fn in scope and fails t on an error.
func must(t *testing.T, h Harness, scope appshared.Scope, fn func(ctx context.Context) error) {
	t.Helper()
	if err := in(h, scope, fn); err != nil {
		t.Fatal(err)
	}
}

// refused runs fn in scope and fails t unless it fails.
func refused(t *testing.T, h Harness, scope appshared.Scope, what string, fn func(ctx context.Context) error) {
	t.Helper()
	if err := in(h, scope, fn); err == nil {
		t.Errorf("%s: no error, want a refusal", what)
	}
}

var (
	basicoMensal       = billing.PlanRef{Key: billing.PlanBasico, Cycle: billing.CycleMonthly, Version: 1}
	profissionalMensal = billing.PlanRef{Key: billing.PlanProfissional, Cycle: billing.CycleMonthly, Version: 1}
	profissionalAnual  = billing.PlanRef{Key: billing.PlanProfissional, Cycle: billing.CycleYearly, Version: 1}
)

func day(t *testing.T, s string) shared.CivilDate {
	t.Helper()
	d, err := shared.ParseCivilDate(s)
	if err != nil {
		t.Fatal(err)
	}
	return d
}

// at is 10:00 in Brazil's time on day s, in UTC at microseconds, as
// Postgres keeps it.
func at(t *testing.T, s string) time.Time {
	t.Helper()
	return billing.StartOf(day(t, s)).Add(10 * time.Hour).UTC()
}

func brl(t *testing.T, cents int64) shared.Money {
	t.Helper()
	m, err := shared.NewMoney(cents, "BRL")
	if err != nil {
		t.Fatal(err)
	}
	return m
}

// newSub returns the row billing.New makes for the store.
func newSub(t *testing.T, h Harness, s Store) *billing.Subscription {
	t.Helper()
	var sub *billing.Subscription
	must(t, h, s.Staff(), func(ctx context.Context) error {
		cat, err := h.Repo.Catalogue(ctx)
		if err != nil {
			return err
		}
		sub, err = billing.New(s.Tenant, h.NewID(), cat)
		return err
	})
	return sub
}

// active returns an active subscription of the store on plan for
// [2027-03-01, 2027-04-01), with the Dados de cobrança and a customer,
// stored by the system.
func active(t *testing.T, h Harness, s Store, plan billing.PlanRef) *billing.Subscription {
	t.Helper()
	sub, err := billing.RestoreSubscription(billing.SubscriptionRecord{
		Tenant: s.Tenant, ID: h.NewID(), State: billing.StateActive, Plan: plan, TrialEndsOn: day(t, "2027-01-16"),
		PeriodStart: day(t, "2027-03-01"), PeriodEnd: day(t, "2027-04-01"), Version: 1,
		Details:       billing.MaskedDetails{Name: "Alta RPM", Email: "dono@altarpm.example", Document: "***.982.247-**"},
		Terms:         billing.Terms{Version: 1, By: s.User, At: at(t, "2027-02-01")},
		AsaasCustomer: "cus_" + h.NewID().String(),
	})
	if err != nil {
		t.Fatal(err)
	}
	must(t, h, s.System(), func(ctx context.Context) error {
		return h.Repo.CreateSubscription(ctx, sub, billing.StartOf(day(t, "2027-03-25")))
	})
	return sub
}

// invoice builds an invoice of sub for [start, end), due on start.
func invoice(t *testing.T, h Harness, sub *billing.Subscription, kind billing.InvoiceKind, plan billing.PlanRef, start, end string, cents int64) *billing.Invoice {
	t.Helper()
	inv, err := billing.RestoreInvoice(billing.InvoiceRecord{
		Tenant: sub.TenantID(), ID: h.NewID(), Subscription: sub.ID(), Kind: kind, Plan: plan, PeriodStart: day(t, start),
		PeriodEnd: day(t, end), Amount: brl(t, cents), Due: day(t, start), State: billing.InvoiceStateOpen,
		IssuedAt: at(t, start).Add(-7 * 24 * time.Hour), Version: 1,
	})
	if err != nil {
		t.Fatal(err)
	}
	return inv
}

func read(t *testing.T, h Harness, s Store) *billing.Subscription {
	t.Helper()
	var sub *billing.Subscription
	must(t, h, s.System(), func(ctx context.Context) error {
		var err error
		sub, err = h.Repo.Subscription(ctx, s.Tenant)
		return err
	})
	return sub
}

func wantIs(t *testing.T, what string, err, want error) {
	t.Helper()
	if !errors.Is(err, want) {
		t.Errorf("%s: err = %v, want %v", what, err, want)
	}
}

var subscriptionCases = []contractCase{
	{"the catalogue is the seed", func(t *testing.T, h Harness) {
		s := h.NewStore(t)
		must(t, h, s.Staff(), func(ctx context.Context) error {
			cat, err := h.Repo.Catalogue(ctx)
			if err != nil {
				return err
			}
			p, err := cat.Price(profissionalAnual)
			if err != nil || p.Price.Cents() != 80000 || p.FeeBasisPoints != 60 || len(p.Features) != 3 || len(cat.Plans()) != 6 {
				t.Errorf("Profissional anual = %+v, %v", p, err)
			}
			return nil
		})
	}},
	{"a store has one subscription, the staff only the new one", func(t *testing.T, h Harness) {
		s := h.NewStore(t)
		err := in(h, s.Staff(), func(ctx context.Context) error {
			_, err := h.Repo.Subscription(ctx, s.Tenant)
			return err
		})
		wantIs(t, "no row", err, appbilling.ErrSubscriptionNotFound)
		refused(t, h, s.Staff(), "staff insert an active row", func(ctx context.Context) error {
			return h.Repo.CreateSubscription(ctx, active2(t, h, s), time.Time{})
		})
		sub := newSub(t, h, s)
		must(t, h, s.Staff(), func(ctx context.Context) error { return h.Repo.CreateSubscription(ctx, sub, time.Time{}) })
		got := read(t, h, s)
		if got.ID() != sub.ID() || got.State() != billing.StateTrialing || got.Version() != 1 || got.Plan() != profissionalMensal {
			t.Errorf("read back %+v", got)
		}
		err = in(h, s.System(), func(ctx context.Context) error { return h.Repo.CreateSubscription(ctx, newSub(t, h, s), time.Time{}) })
		wantIs(t, "a second row", err, shared.ErrConflict)
	}},
	{"saving checks the version and keeps the Asaas subscription the worker's", func(t *testing.T, h Harness) {
		s := h.NewStore(t)
		sub := active(t, h, s, basicoMensal)
		stale := read(t, h, s)
		sub.SetAsaasSubscription("sub_1")
		must(t, h, s.System(), func(ctx context.Context) error { return h.Repo.SaveSubscription(ctx, sub, time.Time{}) })
		if got := read(t, h, s); got.Version() != 2 || got.AsaasSubscription() != "sub_1" {
			t.Errorf("after save: version %d, %q", got.Version(), got.AsaasSubscription())
		}
		err := in(h, s.System(), func(ctx context.Context) error { return h.Repo.SaveSubscription(ctx, stale, time.Time{}) })
		wantIs(t, "a stale save", err, shared.ErrVersionConflict)
		staffCopy := read(t, h, s)
		staffCopy.SetAsaasSubscription("sub_2")
		refused(t, h, s.Staff(), "staff change the Asaas subscription", func(ctx context.Context) error {
			return h.Repo.SaveSubscription(ctx, staffCopy, time.Time{})
		})
	}},
	{"staff move the next action only earlier", func(t *testing.T, h Harness) {
		s := h.NewStore(t)
		active(t, h, s, basicoMensal) // next action 2027-03-25
		earlier, later := billing.StartOf(day(t, "2027-03-20")), billing.StartOf(day(t, "2027-04-20"))
		for _, step := range []struct {
			scope appshared.Scope
			at    time.Time
			want  time.Time
		}{
			{s.Staff(), later, billing.StartOf(day(t, "2027-03-25"))},
			{s.Staff(), time.Time{}, billing.StartOf(day(t, "2027-03-25"))},
			{s.Staff(), earlier, earlier},
			{s.System(), later, later},
			{s.System(), time.Time{}, time.Time{}},
			{s.Staff(), earlier, time.Time{}}, // never from none
		} {
			must(t, h, step.scope, func(ctx context.Context) error { return h.Repo.ScheduleNext(ctx, s.Tenant, step.at) })
			if got := nextAction(t, h, s); !got.Equal(step.want) {
				t.Errorf("after %v from system=%v: next = %v, want %v", step.at, step.scope.System, got, step.want)
			}
		}
	}},
	{"the store's creation and the scopes", func(t *testing.T, h Harness) {
		s, other := h.NewStore(t), h.NewStore(t)
		active(t, h, s, basicoMensal)
		must(t, h, s.Staff(), func(ctx context.Context) error {
			created, err := h.Repo.StoreCreatedAt(ctx, s.Tenant)
			if err != nil || !created.Equal(s.CreatedAt) {
				t.Errorf("created at %v, %v; want %v", created, err, s.CreatedAt)
			}
			return nil
		})
		for name, scope := range map[string]appshared.Scope{"another store": other.Staff(), "the store page": s.Page(), "no scope": {}} {
			refused(t, h, scope, "read as "+name, func(ctx context.Context) error {
				_, err := h.Repo.Subscription(ctx, s.Tenant)
				return err
			})
		}
	}},
	{"notices are recorded once, by the system", func(t *testing.T, h Harness) {
		s, other := h.NewStore(t), h.NewStore(t)
		d := day(t, "2027-03-20")
		sent := func(scope appshared.Scope, tenant shared.TenantID, kind appbilling.NoticeKind, on shared.CivilDate) bool {
			var got bool
			must(t, h, scope, func(ctx context.Context) error {
				var err error
				got, err = h.Repo.NoticeSent(ctx, tenant, kind, on)
				return err
			})
			return got
		}
		if sent(s.System(), s.Tenant, appbilling.NoticeTrialEndsTomorrow, d) {
			t.Error("a notice never recorded reads as sent")
		}
		for i, want := range []bool{true, false} {
			must(t, h, s.System(), func(ctx context.Context) error {
				fresh, err := h.Repo.RecordNotice(ctx, s.Tenant, h.NewID(), appbilling.NoticeTrialEndsTomorrow, d)
				if err == nil && fresh != want {
					t.Errorf("record %d: fresh = %v", i, fresh)
				}
				return err
			})
		}
		if !sent(s.System(), s.Tenant, appbilling.NoticeTrialEndsTomorrow, d) {
			t.Error("the recorded notice reads as not sent")
		}
		// Another kind, another day and another store's notice are their own.
		if sent(s.System(), s.Tenant, appbilling.NoticePastDue, d) || sent(s.System(), s.Tenant, appbilling.NoticeTrialEndsTomorrow, d.AddDays(1)) ||
			sent(other.System(), other.Tenant, appbilling.NoticeTrialEndsTomorrow, d) {
			t.Error("a notice reads as sent for another kind, day or store")
		}
		refused(t, h, s.Staff(), "staff record a notice", func(ctx context.Context) error {
			_, err := h.Repo.RecordNotice(ctx, s.Tenant, h.NewID(), appbilling.NoticePastDue, d)
			return err
		})
		refused(t, h, s.Staff(), "staff read a notice", func(ctx context.Context) error {
			_, err := h.Repo.NoticeSent(ctx, s.Tenant, appbilling.NoticeTrialEndsTomorrow, d)
			return err
		})
	}},
}

// active2 is an active row not stored, for a refused insert.
func active2(t *testing.T, h Harness, s Store) *billing.Subscription {
	t.Helper()
	sub, err := billing.RestoreSubscription(billing.SubscriptionRecord{
		Tenant: s.Tenant, ID: h.NewID(), State: billing.StateActive, Plan: basicoMensal, TrialEndsOn: day(t, "2027-01-16"),
		PeriodStart: day(t, "2027-03-01"), PeriodEnd: day(t, "2027-04-01"), Version: 1,
	})
	if err != nil {
		t.Fatal(err)
	}
	return sub
}

// nextAction reads the stored next action through the harness: the ports
// have no getter for it.
func nextAction(t *testing.T, h Harness, s Store) time.Time {
	t.Helper()
	return h.NextAction(t, s)
}
