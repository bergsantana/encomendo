package billing_test

import (
	"errors"
	"testing"

	"github.com/bergsantana/encomendo/backend/internal/domain/billing"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
	"github.com/bergsantana/encomendo/backend/internal/testkit"
)

func TestInvoice_RedateAndReopen(t *testing.T) {
	t.Parallel()

	s := active(t, basicoAnual, "2027-04-01", "2028-04-01")
	inv := invoice(t, s, billing.InvoiceRenewal, basicoAnual, "2027-04-01", "2028-04-01", "")
	if !inv.AllowsInstallments() || inv.Plan() != basicoAnual {
		t.Error("a yearly invoice does not allow installments")
	}
	if err := inv.Redate(day(t, "2027-05-10")); err != nil || inv.PeriodStart().String() != "2027-05-10" || inv.PeriodEnd().String() != "2028-05-10" {
		t.Errorf("Redate: [%s, %s), %v", inv.PeriodStart(), inv.PeriodEnd(), err)
	}
	wantErr(t, inv.Redate(shared.CivilDate{}), shared.ErrInvalid)
	proration := invoice(t, s, billing.InvoiceProration, basicoAnual, "2027-06-01", "2028-04-01", "")
	wantErr(t, proration.Redate(day(t, "2027-06-02")), shared.ErrInvalid)
	wantErr(t, inv.Reopen(day(t, "2027-06-01")), billing.ErrInvalidMove)

	paid := invoice(t, s, billing.InvoiceRenewal, basicoAnual, "2027-04-01", "2028-04-01", "2027-04-01")
	if err := paid.Reopen(day(t, "2027-06-01")); err != nil {
		t.Fatal(err)
	}
	if !paid.Open() || paid.Due().String() != "2027-06-01" || !paid.PaidAt().IsZero() {
		t.Errorf("reopened: %s due %s paid %v", paid.State(), paid.Due(), paid.PaidAt())
	}
	if got := s.NextActionAt([]*billing.Invoice{paid}); !got.Equal(billing.StartOf(day(t, "2027-06-02"))) {
		t.Errorf("a reopened invoice is past due on %v, want the day after", got)
	}
	// A void invoice is re-dated by nobody.
	s2, invs := paidApril(t, basicoMensal)
	renewal := invoice(t, s2, billing.InvoiceRenewal, basicoMensal, "2027-05-01", "2027-06-01", "")
	must(t)(s2.RequestCancel(append(invs, renewal), dono, at(t, "2027-04-26")))
	must(t)(s2.Reconcile(cat(t), append(invs, renewal), testkit.NextID(), at(t, "2027-04-26")))
	wantErr(t, renewal.Redate(day(t, "2027-05-02")), billing.ErrInvoiceNotOpen)
}

func TestRestoreInvoice(t *testing.T) {
	t.Parallel()

	s := active(t, basicoMensal, "2027-04-01", "2027-05-01")
	good := billing.InvoiceRecord{
		Tenant: tenantID, ID: testkit.NextID(), Subscription: s.ID(), Kind: billing.InvoiceRenewal, Plan: basicoMensal,
		PeriodStart: day(t, "2027-04-01"), PeriodEnd: day(t, "2027-05-01"), Amount: testkit.BRL(t, 5_000), Due: day(t, "2027-04-01"),
		State: billing.InvoiceStateVoid, VoidReason: billing.VoidReissued, IssuedAt: at(t, "2027-03-25"), Version: 3,
	}
	inv, err := billing.RestoreInvoice(good)
	if err != nil || inv.VoidReason() != billing.VoidReissued || inv.Version() != 3 || inv.Open() {
		t.Fatalf("restore = %+v, %v", inv, err)
	}
	cases := map[string]func(r *billing.InvoiceRecord){
		"no id":               func(r *billing.InvoiceRecord) { r.ID = shared.ID{} },
		"no subscription":     func(r *billing.InvoiceRecord) { r.Subscription = shared.ID{} },
		"unknown kind":        func(r *billing.InvoiceRecord) { r.Kind = "refund" },
		"unknown plan":        func(r *billing.InvoiceRecord) { r.Plan.Key = "ouro" },
		"an empty period":     func(r *billing.InvoiceRecord) { r.PeriodEnd = r.PeriodStart },
		"no due date":         func(r *billing.InvoiceRecord) { r.Due = shared.CivilDate{} },
		"below R$ 5,00":       func(r *billing.InvoiceRecord) { r.Amount = testkit.BRL(t, 499) },
		"unknown state":       func(r *billing.InvoiceRecord) { r.State = "draft" },
		"void with no reason": func(r *billing.InvoiceRecord) { r.VoidReason = "" },
		"open with a reason":  func(r *billing.InvoiceRecord) { r.State = billing.InvoiceStateOpen },
		"paid with no time":   func(r *billing.InvoiceRecord) { r.State, r.VoidReason = billing.InvoiceStatePaid, "" },
		"open with a paid time": func(r *billing.InvoiceRecord) {
			r.State, r.VoidReason, r.PaidAt = billing.InvoiceStateOpen, "", at(t, "2027-04-02")
		},
		"version 0": func(r *billing.InvoiceRecord) { r.Version = 0 },
		"no tenant": func(r *billing.InvoiceRecord) { r.Tenant = shared.TenantID{} },
	}
	for name, breakIt := range cases {
		r := good
		breakIt(&r)
		if _, err := billing.RestoreInvoice(r); !errors.Is(err, billing.ErrInvalidRecord) {
			t.Errorf("%s: err = %v", name, err)
		}
	}
}
