package billing_test

import (
	"errors"
	"testing"
	"time"

	"github.com/bergsantana/encomendo/backend/internal/domain/billing"
	"github.com/bergsantana/encomendo/backend/internal/domain/charge"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
	"github.com/bergsantana/encomendo/backend/internal/testkit"
)

func yearlyInvoice(t testing.TB) *billing.Invoice {
	t.Helper()
	s := active(t, profissionalAnual, "2027-04-01", "2028-04-01")
	return invoice(t, s, billing.InvoiceRenewal, profissionalAnual, "2027-04-01", "2028-04-01", "")
}

func newPayment(t testing.TB, inv *billing.Invoice, source billing.PaymentSource, n int) (*billing.Payment, error) {
	t.Helper()
	return billing.NewPayment(billing.PaymentSpec{
		ID: testkit.NextID(), Invoice: inv, Source: source, Installments: n, Rates: tableRates(t), Now: at(t, "2027-04-01"),
	})
}

func TestInstallmentLines_TheDonoPaysTheCardCost(t *testing.T) {
	t.Parallel()

	lines, err := billing.InstallmentLines(testkit.BRL(t, 80_000), tableRates(t))
	if err != nil {
		t.Fatal(err)
	}
	if len(lines) != 12 {
		t.Fatalf("%d lines, want 12", len(lines))
	}
	if one := lines[0]; one.Count != 1 || one.Total.Cents() != 80_000 || !one.CardCost.IsZero() {
		t.Errorf("1x = %+v, want no surcharge", one)
	}
	// ADR 0049 section 6: R$ 800,00 in 12x is R$ 808,34, 12x de R$ 67,36.
	twelve := lines[11]
	if twelve.Count != 12 || twelve.Total.Cents() != 80_834 || twelve.CardCost.Cents() != 834 || twelve.Installment.Cents() != 6_736 {
		t.Errorf("12x = %+v", twelve)
	}
	inv := yearlyInvoice(t)
	if fromInvoice, err := inv.Installments(tableRates(t)); err != nil || len(fromInvoice) != 12 || fromInvoice[11].Total.Cents() != 80_834 {
		t.Errorf("Invoice.Installments = %d lines, %v", len(fromInvoice), err)
	}
	// R$ 12,00: only 1x and 2x keep installments of at least R$ 5,00.
	small, err := billing.InstallmentLines(testkit.BRL(t, 1_200), tableRates(t))
	if err != nil || len(small) != 2 {
		t.Errorf("R$ 12,00: %d lines, %v", len(small), err)
	}
	if _, err := billing.InstallmentLines(testkit.BRL(t, 80_000), charge.Rates{}); !errors.Is(err, charge.ErrInvalidRates) {
		t.Errorf("zero rates: %v", err)
	}
	monthly := active(t, basicoMensal, "2027-04-01", "2027-05-01")
	_, err = invoice(t, monthly, billing.InvoiceRenewal, basicoMensal, "2027-04-01", "2027-05-01", "").Installments(tableRates(t))
	wantField(t, err, "installments", "Só a fatura de um plano anual pode ser parcelada.")
}

func wantField(t testing.TB, err error, field, msg string) {
	t.Helper()
	var ve *shared.ValidationError
	if !errors.As(err, &ve) || len(ve.Fields) != 1 || ve.Fields[0].Field != field || ve.Fields[0].Message != msg {
		t.Fatalf("err = %v, want %q on %s", err, msg, field)
	}
}

func TestNewPayment(t *testing.T) {
	t.Parallel()

	t.Run("in 12x, priced on the server", func(t *testing.T) {
		t.Parallel()

		inv := yearlyInvoice(t)
		p, err := newPayment(t, inv, billing.PaymentInstallments, 12)
		if err != nil {
			t.Fatal(err)
		}
		if p.Amount().Cents() != 80_000 || p.Surcharge().Cents() != 834 || p.Total().Cents() != 80_834 || p.Installments() != 12 ||
			p.State() != billing.PaymentCreating || p.Invoice() != inv.ID() || p.Source() != billing.PaymentInstallments ||
			p.TenantID() != tenantID || p.Version() != 1 || !p.CreatedAt().Equal(at(t, "2027-04-01")) || p.Method() != "" ||
			!p.ConfirmedAt().IsZero() {
			t.Errorf("payment = %+v", p)
		}
		if inv.Amount().Cents() != 80_000 {
			t.Error("the surcharge reached the invoice")
		}
	})
	t.Run("one-off, no surcharge", func(t *testing.T) {
		t.Parallel()

		p, err := newPayment(t, yearlyInvoice(t), billing.PaymentOneOff, 1)
		if err != nil || !p.Surcharge().IsZero() || p.Total().Cents() != 80_000 {
			t.Errorf("one-off = %+v, %v", p, err)
		}
	})
	t.Run("refusals", func(t *testing.T) {
		t.Parallel()

		monthly := active(t, basicoMensal, "2027-04-01", "2027-05-01")
		monthlyInv := invoice(t, monthly, billing.InvoiceRenewal, basicoMensal, "2027-04-01", "2027-05-01", "")
		_, err := newPayment(t, monthlyInv, billing.PaymentInstallments, 3)
		wantField(t, err, "installments", "Só a fatura de um plano anual pode ser parcelada.")
		for _, n := range []int{0, 13} {
			_, err = newPayment(t, yearlyInvoice(t), billing.PaymentInstallments, n)
			wantField(t, err, "installments", "Use de 1 a 12 parcelas no cartão.")
		}
		y := active(t, basicoAnual, "2027-04-01", "2028-04-01")
		small, err := billing.RestoreInvoice(billing.InvoiceRecord{
			Tenant: tenantID, ID: testkit.NextID(), Subscription: y.ID(), Kind: billing.InvoiceProration, Plan: basicoAnual,
			PeriodStart: day(t, "2027-10-01"), PeriodEnd: day(t, "2028-04-01"), Amount: testkit.BRL(t, 900),
			Due: day(t, "2027-10-01"), State: billing.InvoiceStateOpen, IssuedAt: at(t, "2027-10-01"), Version: 1,
		})
		if err != nil {
			t.Fatal(err)
		}
		_, err = newPayment(t, small, billing.PaymentInstallments, 2)
		wantField(t, err, "installments", "Cada parcela precisa ser de pelo menos R$ 5,00.")
		_, err = billing.NewPayment(billing.PaymentSpec{ID: testkit.NextID(), Invoice: yearlyInvoice(t), Source: billing.PaymentInstallments, Installments: 2, Now: at(t, "2027-04-01")})
		wantErr(t, err, charge.ErrInvalidRates)
		_, err = newPayment(t, yearlyInvoice(t), billing.PaymentOneOff, 2)
		wantErr(t, err, shared.ErrInvalid)
		first := invoice(t, monthly, billing.InvoiceFirst, basicoMensal, "2027-04-01", "2027-05-01", "")
		_, err = newPayment(t, first, billing.PaymentSubscription, 1)
		wantErr(t, err, shared.ErrInvalid)
		_, err = newPayment(t, monthlyInv, billing.PaymentSubscription, 1)
		if err != nil {
			t.Errorf("a subscription payment for a renewal: %v", err)
		}
		_, err = newPayment(t, yearlyInvoice(t), "cash", 1)
		wantErr(t, err, shared.ErrInvalid)
		_, err = newPayment(t, nil, billing.PaymentOneOff, 1)
		wantErr(t, err, shared.ErrInvalid)
		paid := invoice(t, monthly, billing.InvoiceRenewal, basicoMensal, "2027-05-01", "2027-06-01", "2027-05-01")
		_, err = newPayment(t, paid, billing.PaymentOneOff, 1)
		wantErr(t, err, billing.ErrInvoiceNotOpen)
	})
}

func created(t testing.TB, p *billing.Payment) *billing.Payment {
	t.Helper()
	ref := billing.AsaasRef{PaymentID: "pay_1", InvoiceURL: "https://asaas/i/1"}
	if p.Source() == billing.PaymentInstallments {
		ref.InstallmentID = "ins_1"
	}
	if p.Source() == billing.PaymentSubscription {
		ref.SubscriptionID = "sub_1"
	}
	if err := p.MarkCreated(ref); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestPayment_Lifecycle(t *testing.T) {
	t.Parallel()

	inv := yearlyInvoice(t)
	p, _ := newPayment(t, inv, billing.PaymentInstallments, 12)
	if err := p.MarkCreated(billing.AsaasRef{PaymentID: "pay_1", InvoiceURL: "https://asaas/i/1"}); !errors.Is(err, shared.ErrInvalid) {
		t.Errorf("no installment id: %v", err)
	}
	created(t, p)
	if p.State() != billing.PaymentPending || p.Asaas().InstallmentID != "ins_1" {
		t.Errorf("after creation: %s %+v", p.State(), p.Asaas())
	}
	wantErr(t, p.MarkCreated(billing.AsaasRef{PaymentID: "x", InvoiceURL: "y", InstallmentID: "z"}), billing.ErrInvalidMove)
	candidate, _ := newPayment(t, inv, billing.PaymentInstallments, 12)
	other, _ := newPayment(t, inv, billing.PaymentInstallments, 6)
	if !p.Reusable(candidate) || p.Reusable(other) {
		t.Error("Reusable: the same mode and total is reused, another count is not")
	}
	if _, err := p.Confirm(inv, nil, "cash", at(t, "2027-04-02")); !errors.Is(err, shared.ErrInvalid) {
		t.Errorf("unknown method: %v", err)
	}
	pays, err := p.Confirm(inv, nil, billing.MethodCard, at(t, "2027-04-02"))
	if err != nil || !pays || p.State() != billing.PaymentConfirmed || p.Method() != billing.MethodCard {
		t.Fatalf("Confirm = %v, %v; %s", pays, err, p.State())
	}
	if p.Reusable(candidate) {
		t.Error("a confirmed payment is reusable")
	}
	_, err = p.Confirm(inv, nil, billing.MethodCard, at(t, "2027-04-02"))
	wantErr(t, err, billing.ErrInvalidMove)
	wantErr(t, p.ChargeBack(), nil)
	if p.State() != billing.PaymentChargedBack {
		t.Errorf("state %s", p.State())
	}
	wantErr(t, p.Cancel(), billing.ErrInvalidMove)
}

func TestPayment_AtMostOneConfirmedPerInvoice(t *testing.T) {
	t.Parallel()

	inv := yearlyInvoice(t)
	first := created(t, must2(t)(newPayment(t, inv, billing.PaymentOneOff, 1)))
	second := created(t, must2(t)(newPayment(t, inv, billing.PaymentInstallments, 12)))
	if pays, _ := first.Confirm(inv, []*billing.Payment{first, second}, billing.MethodPix, at(t, "2027-04-02")); !pays {
		t.Fatal("the first payment does not pay")
	}
	pays, err := second.Confirm(inv, []*billing.Payment{first, second}, billing.MethodCard, at(t, "2027-04-02"))
	if err != nil || pays || second.State() != billing.PaymentRefundDue {
		t.Errorf("the second: pays %v, %v, %s", pays, err, second.State())
	}
	wantErr(t, second.MarkRefunded(), nil)
	if second.State() != billing.PaymentRefunded {
		t.Errorf("state %s", second.State())
	}
	wantErr(t, second.MarkRefunded(), billing.ErrInvalidMove)
	wantErr(t, first.MarkRefundDue(), nil)

	voided := yearlyInvoice(t)
	late := created(t, must2(t)(newPayment(t, voided, billing.PaymentOneOff, 1)))
	pending := must2(t)(newPayment(t, voided, billing.PaymentOneOff, 1))
	wantErr(t, pending.Cancel(), nil)
	other := created(t, must2(t)(newPayment(t, voided, billing.PaymentOneOff, 1)))
	wantErr(t, other.Cancel(), nil)
	if pending.State() != billing.PaymentCancelled || other.State() != billing.PaymentCancelled {
		t.Errorf("cancelled: %s %s", pending.State(), other.State())
	}
	if _, err := late.Confirm(yearlyInvoice(t), nil, billing.MethodPix, at(t, "2027-04-02")); !errors.Is(err, shared.ErrInvalid) {
		t.Errorf("another invoice: %v", err)
	}
}

func must2(t testing.TB) func(*billing.Payment, error) *billing.Payment {
	return func(p *billing.Payment, err error) *billing.Payment {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
		return p
	}
}

func TestPayment_ForAPaidOrVoidInvoiceIsRefunded(t *testing.T) {
	t.Parallel()

	s := active(t, profissionalAnual, "2027-04-01", "2028-04-01")
	inv := invoice(t, s, billing.InvoiceRenewal, profissionalAnual, "2027-04-01", "2028-04-01", "")
	p := created(t, must2(t)(newPayment(t, inv, billing.PaymentOneOff, 1)))
	must(t)(s.ApplyPaid(cat(t), inv, nil, at(t, "2027-04-01")))
	pays, err := p.Confirm(inv, nil, billing.MethodBoleto, at(t, "2027-04-03"))
	if err != nil || pays || p.State() != billing.PaymentRefundDue {
		t.Errorf("for a paid invoice: pays %v, %v, %s", pays, err, p.State())
	}
}

func TestRestorePayment(t *testing.T) {
	t.Parallel()

	inv := yearlyInvoice(t)
	good := billing.PaymentRecord{
		Tenant: tenantID, ID: testkit.NextID(), Invoice: inv.ID(), Source: billing.PaymentInstallments, Installments: 12,
		Amount: testkit.BRL(t, 80_000), Surcharge: testkit.BRL(t, 834), State: billing.PaymentConfirmed, Method: billing.MethodCard,
		Asaas: billing.AsaasRef{PaymentID: "pay_1", InstallmentID: "ins_1", InvoiceURL: "u"}, CreatedAt: at(t, "2027-04-01"),
		ConfirmedAt: at(t, "2027-04-02"), Version: 2,
	}
	p, err := billing.RestorePayment(good)
	if err != nil || p.ID() != good.ID || p.Asaas() != good.Asaas || !p.ConfirmedAt().Equal(good.ConfirmedAt) {
		t.Fatalf("restore = %+v, %v", p, err)
	}
	cases := map[string]func(r *billing.PaymentRecord){
		"no id":                         func(r *billing.PaymentRecord) { r.ID = shared.ID{} },
		"no invoice":                    func(r *billing.PaymentRecord) { r.Invoice = shared.ID{} },
		"unknown state":                 func(r *billing.PaymentRecord) { r.State = "lost" },
		"confirmed with no time":        func(r *billing.PaymentRecord) { r.ConfirmedAt = time.Time{} },
		"pending with a method":         func(r *billing.PaymentRecord) { r.State, r.ConfirmedAt = billing.PaymentPending, time.Time{} },
		"one-off with a surcharge":      func(r *billing.PaymentRecord) { r.Source, r.Installments = billing.PaymentOneOff, 1 },
		"13 installments":               func(r *billing.PaymentRecord) { r.Installments = 13 },
		"pending with no Asaas payment": func(r *billing.PaymentRecord) { r.Asaas = billing.AsaasRef{} },
		"version 0":                     func(r *billing.PaymentRecord) { r.Version = 0 },
	}
	for name, breakIt := range cases {
		r := good
		breakIt(&r)
		if _, err := billing.RestorePayment(r); !errors.Is(err, billing.ErrInvalidRecord) {
			t.Errorf("%s: err = %v", name, err)
		}
	}
}
