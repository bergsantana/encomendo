package billing_test

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	appbilling "github.com/bergsantana/encomendo/backend/internal/app/billing"
	"github.com/bergsantana/encomendo/backend/internal/domain/billing"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// ownerCalls are the use cases of billing:manage, each with a valid
// request.
func ownerCalls(w *world, inv shared.ID) map[string]func(context.Context) error {
	return map[string]func(context.Context) error{
		"Billing": func(ctx context.Context) error { _, err := w.svc.Billing(ctx); return err },
		"SetDetails": func(ctx context.Context) error {
			_, err := w.svc.SetDetails(ctx, detailsRequest("k-details"))
			return err
		},
		"PreviewChange": func(ctx context.Context) error { _, err := w.svc.PreviewChange(ctx, avancadoMensal); return err },
		"ChangePlan": func(ctx context.Context) error {
			_, err := w.svc.ChangePlan(ctx, appbilling.ChangeRequest{To: avancadoMensal, Key: key("k-change")})
			return err
		},
		"CancelChange":   func(ctx context.Context) error { _, err := w.svc.CancelChange(ctx, 1); return err },
		"RequestCancel":  func(ctx context.Context) error { _, err := w.svc.RequestCancel(ctx, 1); return err },
		"WithdrawCancel": func(ctx context.Context) error { _, err := w.svc.WithdrawCancel(ctx, 1); return err },
		"ListInvoices":   func(ctx context.Context) error { _, err := w.svc.ListInvoices(ctx, "", 0); return err },
		"InstallmentLines": func(ctx context.Context) error {
			_, err := w.svc.InstallmentLines(ctx, inv)
			return err
		},
		"Pay": func(ctx context.Context) error {
			_, err := w.svc.Pay(ctx, appbilling.PayRequest{Invoice: inv, Mode: appbilling.PayAny, Key: key("k-pay")})
			return err
		},
	}
}

func detailsRequest(k string) appbilling.DetailsRequest {
	return appbilling.DetailsRequest{
		Details:       billing.DetailsInput{Name: "Alta RPM Ltda", DocumentKind: "cpf", DocumentValue: "529.982.247-25", Email: "dono@altarpm.example"},
		AcceptedTerms: true, Key: key(k),
	}
}

// Configurações › Plano is the Dono's alone (C14): admin, staff, viewer
// and the system are refused before anything is read or sent to Asaas.
func TestService_BillingManageIsOwnerOnly(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	_, inv := w.activePaid(profissionalAnual, "2027-03-01", "2028-03-01")
	seeded := len(w.asaas.Calls())
	for name, call := range ownerCalls(w, inv.ID()) {
		for _, p := range []shared.Principal{w.admin, w.staff, w.viewer, w.system} {
			if err := call(w.as(p)); !errors.Is(err, shared.ErrForbidden) {
				t.Errorf("%s as %s: err = %v, want forbidden", name, p.Role(), err)
			}
		}
		if err := call(context.Background()); !errors.Is(err, shared.ErrUnauthenticated) {
			t.Errorf("%s with no caller: err = %v, want unauthenticated", name, err)
		}
	}
	if calls := w.asaas.Calls()[seeded:]; len(calls) != 0 {
		t.Errorf("Asaas was called on refused requests: %v", calls)
	}
	for name, call := range ownerCalls(w, inv.ID()) {
		if err := call(w.as(w.owner)); errors.Is(err, shared.ErrForbidden) {
			t.Errorf("%s as the owner: %v", name, err)
		}
	}
}

// Every role reads the plan (settings:read): the menu and the banners
// depend on it.
func TestPlan_EveryRoleReadsIt(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.activePaid(basicoMensal, "2027-03-01", "2027-04-01")
	for _, p := range []shared.Principal{w.owner, w.admin, w.staff, w.viewer} {
		v, err := w.svc.Plan(w.as(p))
		if err != nil {
			t.Fatalf("Plan as %s: %v", p.Role(), err)
		}
		if v.Plan != basicoMensal || v.State != billing.StateActive || len(v.Features) != 0 || v.PeriodEnd != day(t, "2027-04-01") {
			t.Errorf("Plan as %s = %+v", p.Role(), v)
		}
	}
	if _, err := w.svc.Plan(w.sysCtx()); !errors.Is(err, shared.ErrForbidden) {
		t.Errorf("Plan as the system: err = %v, want forbidden", err)
	}
}

// With BILLING_ENABLED off (C16) the staff use cases answer not found, the
// worker does nothing and every feature is included.
func TestBillingOff(t *testing.T) {
	t.Parallel()
	w := newWorldWith(t, false)
	w.subscription(billing.SubscriptionRecord{State: billing.StateTrialing, Plan: profissionalMensal})
	if _, err := w.svc.Plan(w.as(w.owner)); !errors.Is(err, appbilling.ErrBillingOff) || !errors.Is(err, shared.ErrNotFound) {
		t.Errorf("Plan: err = %v, want ErrBillingOff", err)
	}
	if _, err := w.svc.Billing(w.as(w.owner)); !errors.Is(err, appbilling.ErrBillingOff) {
		t.Errorf("Billing: err = %v, want ErrBillingOff", err)
	}
	if _, err := w.svc.Billing(w.as(w.staff)); !errors.Is(err, shared.ErrForbidden) {
		t.Errorf("Billing as staff with billing off: err = %v, want forbidden first", err)
	}
	run, err := w.sys.Advance(w.sysCtx(), w.tenant)
	if err != nil || len(run.Steps) != 0 || w.sub().TrialEndsOn != (shared.CivilDate{}) {
		t.Errorf("Advance with billing off: %+v, %v; trial %v", run, err, w.sub().TrialEndsOn)
	}
	if err := w.sys.EnsureWebhook(context.Background()); err != nil || len(w.asaas.Calls()) != 0 {
		t.Errorf("EnsureWebhook with billing off: %v, calls %v", err, w.asaas.Calls())
	}
	got := must[[]billing.Feature](t)(w.svc.Features(w.as(w.staff), w.tenant))
	if !slices.Equal(got, billing.AllFeatures()) {
		t.Errorf("Features with billing off = %v, want all", got)
	}
}

func TestFeatures(t *testing.T) {
	t.Parallel()
	for _, tt := range []struct {
		name string
		seed func(w *world)
		want []billing.Feature
	}{
		{"no subscription row yet", func(*world) {}, billing.AllFeatures()},
		{"the trial", func(w *world) {
			w.subscription(billing.SubscriptionRecord{State: billing.StateTrialing, Plan: profissionalMensal, TrialEndsOn: day(t, "2027-03-20")})
		}, billing.AllFeatures()},
		{"Básico", func(w *world) { w.activePaid(basicoMensal, "2027-03-01", "2027-04-01") }, nil},
		{"Avançado", func(w *world) { w.activePaid(avancadoMensal, "2027-03-01", "2027-04-01") }, billing.AllFeatures()},
		{"suspended on Profissional", func(w *world) {
			w.subscription(billing.SubscriptionRecord{
				State: billing.StateSuspended, Plan: profissionalMensal, TrialEndsOn: day(t, "2027-01-16"),
				PeriodStart: day(t, "2027-02-01"), PeriodEnd: day(t, "2027-03-01"), SuspendedAt: at(t, "2027-02-09"),
			})
		}, nil},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			w := newWorld(t)
			tt.seed(w)
			got, err := w.svc.Features(w.as(w.staff), w.tenant)
			if err != nil || !slices.Equal(got, tt.want) {
				t.Errorf("Features = %v, %v; want %v", got, err, tt.want)
			}
			for _, f := range billing.AllFeatures() {
				in, err := w.svc.Includes(w.sysCtx(), w.tenant, f)
				if err != nil || in != slices.Contains(tt.want, f) {
					t.Errorf("Includes(%s) in the system scope = %v, %v", f, in, err)
				}
			}
		})
	}
}

// Features answers only for the store of the caller's scope.
func TestFeatures_RefusesAnotherStore(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	other := shared.TenantID(w.ids.NewID())
	if _, err := w.svc.Features(w.as(w.staff), other); err == nil {
		t.Error("Features for another store answered")
	}
}

func TestNewService_NamesWhatIsMissing(t *testing.T) {
	t.Parallel()
	if _, err := appbilling.NewService(appbilling.Deps{}); err == nil {
		t.Error("NewService with no ports")
	}
	if _, err := appbilling.NewSystem(appbilling.Deps{}); err == nil {
		t.Error("NewSystem with no ports")
	}
}

// The Dono's view: the plans, the masked document, the open invoices and
// when a cancel would take effect.
func TestBilling_TheView(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	s, _ := w.activePaid(profissionalMensal, "2027-03-01", "2027-04-01")
	v := must[appbilling.View](t)(w.svc.Billing(w.as(w.owner)))
	if v.Version != s.Version() || v.Details == nil || v.Details.Document != "***.982.247-**" || len(v.Plans) != 6 ||
		v.TermsVersion != appbilling.TermsVersion || v.TermsAccepted != 1 || len(v.OpenInvoices) != 0 {
		t.Errorf("Billing = %+v", v)
	}
	if v.CancelOutcome == nil || v.CancelOutcome.AtOnce || v.CancelOutcome.EffectiveOn != day(t, "2027-04-01") {
		t.Errorf("CancelOutcome = %+v, want the period's end", v.CancelOutcome)
	}
}

func TestListInvoices_PagesNewestFirst(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	id := w.ids.NewID()
	var invs []*billing.Invoice
	for i, start := range []string{"2027-01-01", "2027-02-01", "2027-03-01"} {
		end := []string{"2027-02-01", "2027-03-01", "2027-04-01"}[i]
		invs = append(invs, w.invoiceFor(id, billing.InvoiceRenewal, basicoMensal, start, end, start))
	}
	w.subscription(billing.SubscriptionRecord{
		ID: id, State: billing.StateActive, Plan: basicoMensal, TrialEndsOn: day(t, "2027-01-01"),
		PeriodStart: day(t, "2027-03-01"), PeriodEnd: day(t, "2027-04-01"),
	}, invs...)
	first := must[appbilling.InvoicePage](t)(w.svc.ListInvoices(w.as(w.owner), "", 2))
	if len(first.Items) != 2 || first.Items[0].ID != invs[2].ID() || first.Next == "" {
		t.Fatalf("first page = %+v", first)
	}
	second := must[appbilling.InvoicePage](t)(w.svc.ListInvoices(w.as(w.owner), first.Next, 2))
	if len(second.Items) != 1 || second.Items[0].ID != invs[0].ID() || second.Next != "" {
		t.Errorf("second page = %+v", second)
	}
	_, err := w.svc.ListInvoices(w.as(w.owner), "", 101)
	wantField(t, err, "limit")
	_, err = w.svc.ListInvoices(w.as(w.owner), "nope", 2)
	wantField(t, err, "cursor")
}

// "Em quantas vezes?" is priced on the server from the configured rates
// when Asaas gives none, and from Asaas's own when it does (C11).
func TestInstallmentLines(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	s := w.subscription(billing.SubscriptionRecord{
		State: billing.StateActive, Plan: profissionalAnual, TrialEndsOn: day(t, "2027-03-10"),
		PeriodStart: day(t, "2027-03-10"), PeriodEnd: day(t, "2028-03-10"),
	})
	inv := w.invoice(s, billing.InvoiceFirst, profissionalAnual, "2027-03-10", "2028-03-10", "")
	w.store.Seed(s, time.Time{}, inv)
	lines := must[[]appbilling.InstallmentLineView](t)(w.svc.InstallmentLines(w.as(w.owner), inv.ID()))
	last := lines[len(lines)-1]
	if len(lines) != 12 || last.Installments != 12 || last.Total.Cents() != 80834 || last.Surcharge.Cents() != 834 {
		t.Errorf("12x = %+v of %d lines, want R$ 808,34 with R$ 8,34 (ADR 0049 section 6)", last, len(lines))
	}
	if lines[0].Surcharge.Cents() != 0 {
		t.Errorf("1x surcharge = %v, want none", lines[0].Surcharge)
	}

	monthly := w.invoice(s, billing.InvoiceProration, profissionalMensal, "2027-03-10", "2027-04-10", "")
	w.store.Seed(s, time.Time{}, monthly)
	_, err := w.svc.InstallmentLines(w.as(w.owner), monthly.ID())
	wantField(t, err, "installments")
	_, err = w.svc.InstallmentLines(w.as(w.owner), w.ids.NewID())
	wantErr(t, err, appbilling.ErrInvoiceNotFound)
}
