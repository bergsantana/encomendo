package billing_test

import (
	"errors"
	"slices"
	"testing"

	appbilling "github.com/bergsantana/encomendo/backend/internal/app/billing"
	"github.com/bergsantana/encomendo/backend/internal/domain/billing"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// trialSub stores a subscription on its trial, ending 2027-03-20, with no
// Dados de cobrança.
func (w *world) trialSub() *billing.Subscription {
	return w.subscription(billing.SubscriptionRecord{
		State: billing.StateTrialing, Plan: profissionalMensal, TrialEndsOn: day(w.t, "2027-03-20"),
	})
}

func TestSetDetails_CreatesTheCustomerThenUpdatesIt(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	s := w.trialSub()
	v := must[appbilling.View](t)(w.svc.SetDetails(w.as(w.owner), detailsRequest("k1")))
	stored := w.sub()
	if stored.AsaasCustomer == "" || stored.Details.Document != "***.982.247-**" || stored.Details.Name != "Alta RPM Ltda" ||
		stored.Terms.Version != appbilling.TermsVersion || stored.Terms.By != w.owner.UserID() {
		t.Fatalf("stored = %+v", stored)
	}
	if v.Details == nil || v.Details.Document != "***.982.247-**" || v.Version != 2 {
		t.Errorf("view = %+v", v)
	}
	sent, ok := w.asaas.Customer(stored.AsaasCustomer)
	if !ok || sent.ExternalReference != s.ID().String() || sent.Document.Reveal() != "52998224725" || sent.Email != "dono@altarpm.example" {
		t.Errorf("customer at Asaas = %+v", sent)
	}

	calls := len(w.asaas.Calls())
	must[appbilling.View](t)(w.svc.SetDetails(w.as(w.owner), detailsRequest("k1")))
	if len(w.asaas.Calls()) != calls || w.sub().Version != stored.Version {
		t.Errorf("a replay called Asaas or wrote: calls %v", w.asaas.Calls()[calls:])
	}

	again := detailsRequest("k2")
	again.Details.Email = "financeiro@altarpm.example"
	must[appbilling.View](t)(w.svc.SetDetails(w.as(w.owner), again))
	if got := w.asaas.Calls()[len(w.asaas.Calls())-1]; got != "UpdateCustomer" {
		t.Errorf("second save called %s, want UpdateCustomer", got)
	}
	if after := w.sub(); after.AsaasCustomer != stored.AsaasCustomer || after.Details.Email != "financeiro@altarpm.example" {
		t.Errorf("after the update = %+v", after)
	}
}

// TestSetDetails_AcceptsTheCurrentTerms: a Dono who accepted version 1 sees
// the view's termsAccepted below termsVersion, and saving the Dados de
// cobrança again records the current version (ADR 0049 C18).
func TestSetDetails_AcceptsTheCurrentTerms(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.activePaid(profissionalMensal, "2027-03-01", "2027-04-01")
	before := must[appbilling.View](t)(w.svc.Billing(w.as(w.owner)))
	if before.TermsAccepted != 1 || before.TermsVersion != appbilling.TermsVersion || appbilling.TermsVersion != 2 {
		t.Fatalf("before: accepted %d of %d", before.TermsAccepted, before.TermsVersion)
	}
	after := must[appbilling.View](t)(w.svc.SetDetails(w.as(w.owner), detailsRequest("k1")))
	if after.TermsAccepted != 2 || w.sub().Terms.Version != 2 || w.sub().Terms.By != w.owner.UserID() {
		t.Errorf("after: view accepted %d, stored %+v", after.TermsAccepted, w.sub().Terms)
	}
}

func TestSetDetails_Refusals(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.trialSub()
	noTerms := detailsRequest("k1")
	noTerms.AcceptedTerms = false
	_, err := w.svc.SetDetails(w.as(w.owner), noTerms)
	wantField(t, err, "acceptedTerms")
	bad := detailsRequest("k2")
	bad.Details.DocumentValue = "111.111.111-11"
	_, err = w.svc.SetDetails(w.as(w.owner), bad)
	wantField(t, err, "document.value")
	noKey := detailsRequest("")
	_, err = w.svc.SetDetails(w.as(w.owner), noKey)
	wantErr(t, err, appbilling.ErrIdempotencyKeyRequired)
	if len(w.asaas.Calls()) != 0 {
		t.Errorf("Asaas called on refused forms: %v", w.asaas.Calls())
	}

	w.asaas.Fail("CreateCustomer", &appbilling.RefusedError{Reasons: []string{"CPF inválido"}})
	_, err = w.svc.SetDetails(w.as(w.owner), detailsRequest("k3"))
	var refused *appbilling.RefusedError
	if !errors.As(err, &refused) || refused.Message() != "O Asaas recusou estes dados: CPF inválido." {
		t.Fatalf("err = %v, want Asaas's refusal", err)
	}
	if s := w.sub(); !s.Details.IsZero() || s.AsaasCustomer != "" {
		t.Errorf("a refused form was stored: %+v", s)
	}
}

// An upgrade applies at once, with its proration (ADR 0049 section 4):
// Básico → Profissional on 2027-03-10 of [03-01, 04-01) is 6000 × 22 ÷ 31.
func TestChangePlan_Upgrade(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.activePaid(basicoMensal, "2027-03-01", "2027-04-01")
	pv := must[appbilling.ChangePreviewView](t)(w.svc.PreviewChange(w.as(w.owner), profissionalMensal))
	if pv.Effective != billing.EffectiveNow || pv.Charge.Cents() != 4258 || pv.FeeBasisPoints != 70 || pv.Waived {
		t.Fatalf("preview = %+v", pv)
	}
	v := must[appbilling.View](t)(w.svc.ChangePlan(w.as(w.owner), appbilling.ChangeRequest{To: profissionalMensal, Key: key("up")}))
	if v.Plan != profissionalMensal || len(v.OpenInvoices) != 1 || v.OpenInvoices[0].Kind != billing.InvoiceProration ||
		v.OpenInvoices[0].Amount.Cents() != 4258 || v.OpenInvoices[0].Due != day(t, "2027-03-10") {
		t.Fatalf("view = %+v", v)
	}
	names := w.names()
	if want := []string{"billing.invoice_issued", "billing.plan_changed", "billing.subscription_changed"}; !slices.Equal(names, want) {
		t.Errorf("events = %v, want %v (subscription_changed last)", names, want)
	}

	must[appbilling.View](t)(w.svc.ChangePlan(w.as(w.owner), appbilling.ChangeRequest{To: profissionalMensal, Key: key("up")}))
	if n := len(w.invoicesOf(billing.InvoiceProration)); n != 1 || len(w.names()) != 3 {
		t.Errorf("a replay issued %d prorations, events %v", n, w.names())
	}
	_, err := w.svc.ChangePlan(w.as(w.owner), appbilling.ChangeRequest{To: avancadoMensal, Key: key("up2")})
	wantErr(t, err, billing.ErrProrationOpen)
	_, err = w.svc.ChangePlan(w.as(w.owner), appbilling.ChangeRequest{To: avancadoMensal})
	wantErr(t, err, appbilling.ErrIdempotencyKeyRequired)
}

// A downgrade is pending until the paid period ends, and "Manter o plano
// atual" withdraws it.
func TestChangePlan_DowngradeAndWithdraw(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.activePaid(avancadoMensal, "2027-03-01", "2027-04-01")
	pv := must[appbilling.ChangePreviewView](t)(w.svc.PreviewChange(w.as(w.owner), basicoMensal))
	if pv.Effective != billing.EffectivePeriodEnd || pv.EffectiveOn != day(t, "2027-04-01") || !pv.Charge.IsZero() ||
		!slices.Equal(pv.RemovesFeatures, billing.AllFeatures()) {
		t.Fatalf("preview = %+v", pv)
	}
	v := must[appbilling.View](t)(w.svc.ChangePlan(w.as(w.owner), appbilling.ChangeRequest{To: basicoMensal, Key: key("down")}))
	if v.Plan != avancadoMensal || v.Pending == nil || v.Pending.Plan != basicoMensal || v.Pending.EffectiveOn != day(t, "2027-04-01") ||
		len(v.OpenInvoices) != 0 || !slices.Equal(v.Features, billing.AllFeatures()) {
		t.Fatalf("view = %+v", v)
	}
	if _, err := w.svc.CancelChange(w.as(w.owner), v.Version-1); !errors.Is(err, shared.ErrVersionConflict) {
		t.Errorf("CancelChange at a stale version: err = %v", err)
	}
	kept := must[appbilling.View](t)(w.svc.CancelChange(w.as(w.owner), v.Version))
	if kept.Pending != nil || kept.Version != v.Version+1 {
		t.Errorf("after CancelChange = %+v", kept)
	}
	again := must[appbilling.View](t)(w.svc.CancelChange(w.as(w.owner), 1))
	if again.Version != kept.Version {
		t.Errorf("a CancelChange with nothing pending wrote: %+v", again)
	}
}

func TestChangePlan_DuringTheTrialAndBeforeTheDetails(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.trialSub()
	_, err := w.svc.ChangePlan(w.as(w.owner), appbilling.ChangeRequest{To: basicoMensal, Key: key("k")})
	wantErr(t, err, billing.ErrDetailsRequired)
	must[appbilling.View](t)(w.svc.SetDetails(w.as(w.owner), detailsRequest("d")))
	v := must[appbilling.View](t)(w.svc.ChangePlan(w.as(w.owner), appbilling.ChangeRequest{To: basicoMensal, Key: key("k2")}))
	if v.State != billing.StateTrialing || v.Plan != profissionalMensal || v.Pending == nil || v.Pending.EffectiveOn != day(t, "2027-03-20") {
		t.Errorf("view = %+v", v)
	}
}

// The plan chosen after a cancel issues the one reactivation invoice.
func TestChangePlan_Reactivation(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.subscription(billing.SubscriptionRecord{
		State: billing.StateCancelled, Plan: profissionalMensal, TrialEndsOn: day(t, "2027-01-16"),
		PeriodStart: day(t, "2027-02-01"), PeriodEnd: day(t, "2027-03-01"),
		Cancel: &billing.CancelFact{EffectiveOn: day(t, "2027-03-01"), By: w.owner.UserID(), At: at(t, "2027-02-20")},
	})
	v := must[appbilling.View](t)(w.svc.ChangePlan(w.as(w.owner), appbilling.ChangeRequest{To: basicoMensal, Key: key("re")}))
	if len(v.OpenInvoices) != 1 || v.OpenInvoices[0].Kind != billing.InvoiceReactivation || v.OpenInvoices[0].Amount.Cents() != 5000 ||
		v.Pending == nil || v.Pending.Plan != basicoMensal || v.State != billing.StateCancelled {
		t.Errorf("view = %+v", v)
	}
}

// "Cancelar assinatura" in each state (ADR 0049 section 5, C21).
func TestRequestCancel_InEachState(t *testing.T) {
	t.Parallel()
	t.Run("the trial: at its end", func(t *testing.T) {
		t.Parallel()
		w := newWorld(t)
		w.trialSub()
		v := must[appbilling.View](t)(w.svc.RequestCancel(w.as(w.owner), 1))
		if v.CancelOn != day(t, "2027-03-20") || v.State != billing.StateTrialing {
			t.Errorf("view = %+v", v)
		}
	})
	t.Run("a paid period: at its end, repeatable, withdrawn", func(t *testing.T) {
		t.Parallel()
		w := newWorld(t)
		w.activePaid(profissionalMensal, "2027-03-01", "2027-04-01")
		v := must[appbilling.View](t)(w.svc.RequestCancel(w.as(w.owner), 1))
		if v.CancelOn != day(t, "2027-04-01") || v.State != billing.StateActive || v.CancelOutcome == nil {
			t.Fatalf("view = %+v", v)
		}
		w.wantEvents("billing.cancel_requested", "billing.subscription_changed")
		repeat := must[appbilling.View](t)(w.svc.RequestCancel(w.as(w.owner), 1))
		if repeat.Version != v.Version {
			t.Errorf("a repeat wrote: %+v", repeat)
		}
		if _, err := w.svc.WithdrawCancel(w.as(w.owner), 1); !errors.Is(err, shared.ErrVersionConflict) {
			t.Errorf("WithdrawCancel at a stale version: %v", err)
		}
		kept := must[appbilling.View](t)(w.svc.WithdrawCancel(w.as(w.owner), v.Version))
		if !kept.CancelOn.IsZero() {
			t.Errorf("after WithdrawCancel = %+v", kept)
		}
		w.wantEvents("billing.cancel_withdrawn")
	})
	t.Run("an unpaid period: at once", func(t *testing.T) {
		t.Parallel()
		w := newWorld(t)
		id := w.ids.NewID()
		first := w.invoiceFor(id, billing.InvoiceFirst, basicoMensal, "2027-03-10", "2027-04-10", "")
		w.subscription(billing.SubscriptionRecord{
			ID: id, State: billing.StateActive, Plan: basicoMensal, TrialEndsOn: day(t, "2027-03-10"),
			PeriodStart: day(t, "2027-03-10"), PeriodEnd: day(t, "2027-04-10"),
		}, first)
		v := must[appbilling.View](t)(w.svc.RequestCancel(w.as(w.owner), 1))
		if v.State != billing.StateCancelled || v.CancelOn != day(t, "2027-03-10") || v.CancelOutcome != nil {
			t.Errorf("view = %+v", v)
		}
		w.wantEvents("billing.cancel_requested", "billing.store_suspended")
	})
	t.Run("suspended: refused", func(t *testing.T) {
		t.Parallel()
		w := newWorld(t)
		w.subscription(billing.SubscriptionRecord{
			State: billing.StateSuspended, Plan: profissionalMensal, TrialEndsOn: day(t, "2027-01-16"),
			PeriodStart: day(t, "2027-02-01"), PeriodEnd: day(t, "2027-03-01"), SuspendedAt: at(t, "2027-02-09"),
		})
		_, err := w.svc.RequestCancel(w.as(w.owner), 1)
		wantErr(t, err, billing.ErrNotCancellable)
	})
	t.Run("a proration open: refused", func(t *testing.T) {
		t.Parallel()
		w := newWorld(t)
		s, paid := w.activePaid(basicoMensal, "2027-03-01", "2027-04-01")
		w.store.Seed(s, s.NextActionAt(nil), paid, w.invoice(s, billing.InvoiceProration, profissionalMensal, "2027-03-05", "2027-04-01", ""))
		_, err := w.svc.RequestCancel(w.as(w.owner), 1)
		wantErr(t, err, billing.ErrProrationOpen)
	})
}
