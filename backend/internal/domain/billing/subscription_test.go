package billing_test

import (
	"errors"
	"reflect"
	"testing"

	"github.com/bergsantana/encomendo/backend/internal/domain/billing"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
	"github.com/bergsantana/encomendo/backend/internal/testkit"
)

func TestParseDetails(t *testing.T) {
	t.Parallel()

	d := details(t)
	m := d.Masked()
	if d.Name() != "Alta RPM Ltda" || d.Email().String() != "dono@altarpm.com.br" || d.Document().Reveal() != "52998224725" {
		t.Errorf("details = %q %q", d.Name(), d.Email())
	}
	if m != (billing.MaskedDetails{Name: "Alta RPM Ltda", Email: "dono@altarpm.com.br", Document: "***.982.247-**"}) {
		t.Errorf("Masked = %+v", m)
	}
	cnpj, err := billing.ParseDetails(billing.DetailsInput{Name: " Loja ", DocumentKind: "cnpj", DocumentValue: "11.222.333/0001-81", Email: "a@b.co"})
	if err != nil || cnpj.Masked().Document != "**.222.333/0001-**" || cnpj.Name() != "Loja" {
		t.Errorf("CNPJ: %+v, %v", cnpj.Masked(), err)
	}
	_, err = billing.ParseDetails(billing.DetailsInput{Name: "", DocumentKind: "cpf", DocumentValue: "111.111.111-11", Email: "não é e-mail"})
	var ve *shared.ValidationError
	if !errors.As(err, &ve) {
		t.Fatalf("err = %v", err)
	}
	got := map[string]string{}
	for _, f := range ve.Fields {
		got[f.Field] = f.Message
	}
	want := map[string]string{"name": "Informe o nome ou a razão social.", "document.value": "Confira o CPF.", "email": "Confira o e-mail."}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("fields = %v, want %v", got, want)
	}
	for _, name := range []string{"Loja\x00", stringOf(101)} {
		_, err := billing.ParseDetails(billing.DetailsInput{Name: name, DocumentKind: "cpf", DocumentValue: "52998224725", Email: "a@b.co"})
		wantField(t, err, "name", "Use um nome de até 100 caracteres, sem caracteres especiais.")
	}
}

func stringOf(n int) string {
	b := make([]byte, n)
	for i := range b {
		b[i] = 'a'
	}
	return string(b)
}

func TestSubscription_DetailsTermsAndAsaas(t *testing.T) {
	t.Parallel()

	s, err := billing.New(tenantID, testkit.NextID(), cat(t))
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := s.Details(); ok {
		t.Error("a new subscription has details")
	}
	wantErr(t, s.SetDetails(billing.Details{}, terms(t)), shared.ErrInvalid)
	wantErr(t, s.SetDetails(details(t), billing.Terms{Version: 0, By: dono, At: at(t, "2026-12-01")}), shared.ErrInvalid)
	withDetails(t, s)
	if m, ok := s.Details(); !ok || m.Document != "***.982.247-**" || s.Terms().Version != 2 || s.Terms().By != dono || !s.Terms().At.Equal(terms(t).At) {
		t.Errorf("details %+v, terms %+v", m, s.Terms())
	}
	if err := s.SetAsaasCustomer("cus_1"); err != nil || s.AsaasCustomer() != "cus_1" {
		t.Errorf("SetAsaasCustomer: %v", err)
	}
	wantErr(t, s.SetAsaasCustomer("cus_2"), shared.ErrInvalid)
	wantErr(t, s.SetAsaasCustomer(""), shared.ErrInvalid)
	if err := s.SetAsaasCustomer("cus_1"); err != nil {
		t.Errorf("the same customer again: %v", err)
	}
	s.SetAsaasSubscription("sub_1")
	if s.AsaasSubscription() != "sub_1" {
		t.Error("SetAsaasSubscription")
	}
	s.SetAsaasSubscription("")
	if s.AsaasSubscription() != "" {
		t.Error("clearing the Asaas subscription")
	}
	if !reflect.DeepEqual(s.Features(cat(t)), billing.AllFeatures()) || !s.Includes(cat(t), billing.FeatureCampaigns) {
		t.Errorf("the trial's features = %v", s.Features(cat(t)))
	}
	b := active(t, basicoMensal, "2027-04-01", "2027-05-01")
	if b.Includes(cat(t), billing.FeatureAds) || len(b.Features(cat(t))) != 0 {
		t.Error("Básico includes a feature")
	}
	odd := restore(t, billing.SubscriptionRecord{
		State: billing.StateActive, Plan: billing.PlanRef{Key: billing.PlanBasico, Cycle: billing.CycleMonthly, Version: 9},
		PeriodStart: day(t, "2027-04-01"), PeriodEnd: day(t, "2027-05-01"),
	})
	if odd.Features(cat(t)) != nil {
		t.Error("a plan missing from the catalogue has features")
	}
}

func TestRestoreSubscription(t *testing.T) {
	t.Parallel()

	period := func(r billing.SubscriptionRecord) billing.SubscriptionRecord {
		r.PeriodStart, r.PeriodEnd = day(t, "2027-04-01"), day(t, "2027-05-01")
		return r
	}
	cancel := &billing.CancelFact{EffectiveOn: day(t, "2027-05-01"), By: dono, At: at(t, "2027-04-10")}
	pending := &billing.PendingChange{Plan: basicoMensal, EffectiveOn: day(t, "2027-05-01")}
	good := map[string]billing.SubscriptionRecord{
		"trial not started": {State: billing.StateTrialing, Plan: profissionalMensal},
		"trial with a choice": {State: billing.StateTrialing, Plan: profissionalMensal, TrialEndsOn: day(t, "2026-12-15"),
			Pending: &billing.PendingChange{Plan: basicoMensal, EffectiveOn: day(t, "2026-12-15")}},
		"active with a cancel":  period(billing.SubscriptionRecord{State: billing.StateActive, Plan: basicoMensal, Cancel: cancel}),
		"active with a change":  period(billing.SubscriptionRecord{State: billing.StateActive, Plan: avancadoMensal, Pending: pending}),
		"past due":              period(billing.SubscriptionRecord{State: billing.StatePastDue, Plan: basicoMensal, GraceEndsOn: day(t, "2027-04-09")}),
		"suspended":             period(billing.SubscriptionRecord{State: billing.StateSuspended, Plan: basicoMensal, SuspendedAt: at(t, "2027-04-09")}),
		"cancelled with choice": {State: billing.StateCancelled, Plan: basicoMensal, Cancel: cancel, Pending: &billing.PendingChange{Plan: avancadoAnual}},
	}
	for name, r := range good {
		s := restore(t, r)
		if s.State() != r.State {
			t.Errorf("%s: state %s", name, s.State())
		}
	}
	s := restore(t, good["active with a cancel"])
	if c, ok := s.Cancel(); !ok || c != *cancel || !s.CancelPending() {
		t.Errorf("cancel = %+v", c)
	}
	bad := map[string]billing.SubscriptionRecord{
		"unknown state":            {State: "closed", Plan: basicoMensal},
		"unknown plan":             {State: billing.StateTrialing, Plan: billing.PlanRef{Key: "ouro", Cycle: billing.CycleMonthly, Version: 1}},
		"trial with a period":      period(billing.SubscriptionRecord{State: billing.StateTrialing, Plan: profissionalMensal}),
		"unstarted with a choice":  {State: billing.StateTrialing, Plan: profissionalMensal, Pending: pending},
		"active with no period":    {State: billing.StateActive, Plan: basicoMensal},
		"active with a grace":      period(billing.SubscriptionRecord{State: billing.StateActive, Plan: basicoMensal, GraceEndsOn: day(t, "2027-04-09")}),
		"active with both pending": period(billing.SubscriptionRecord{State: billing.StateActive, Plan: basicoMensal, Pending: pending, Cancel: cancel}),
		"past due with no grace":   period(billing.SubscriptionRecord{State: billing.StatePastDue, Plan: basicoMensal}),
		"past due with a cancel":   period(billing.SubscriptionRecord{State: billing.StatePastDue, Plan: basicoMensal, GraceEndsOn: day(t, "2027-04-09"), Cancel: cancel}),
		"suspended with no time":   period(billing.SubscriptionRecord{State: billing.StateSuspended, Plan: basicoMensal}),
		"cancelled with no cancel": {State: billing.StateCancelled, Plan: basicoMensal},
		"a half cancel":            period(billing.SubscriptionRecord{State: billing.StateActive, Plan: basicoMensal, Cancel: &billing.CancelFact{EffectiveOn: day(t, "2027-05-01")}}),
		"trial change on another day": {State: billing.StateTrialing, Plan: profissionalMensal, TrialEndsOn: day(t, "2026-12-15"),
			Pending: &billing.PendingChange{Plan: basicoMensal, EffectiveOn: day(t, "2026-12-16")}},
		"trial cancel on another day": {State: billing.StateTrialing, Plan: profissionalMensal, TrialEndsOn: day(t, "2026-12-15"),
			Cancel: &billing.CancelFact{EffectiveOn: day(t, "2026-12-16"), By: dono, At: at(t, "2026-12-02")}},
		"active change with no day":    period(billing.SubscriptionRecord{State: billing.StateActive, Plan: avancadoMensal, Pending: &billing.PendingChange{Plan: basicoMensal}}),
		"active change before the end": period(billing.SubscriptionRecord{State: billing.StateActive, Plan: avancadoMensal, Pending: &billing.PendingChange{Plan: basicoMensal, EffectiveOn: day(t, "2027-04-20")}}),
		"past due change with no day":  period(billing.SubscriptionRecord{State: billing.StatePastDue, Plan: avancadoMensal, GraceEndsOn: day(t, "2027-04-09"), Pending: &billing.PendingChange{Plan: basicoMensal}}),
		"active cancel at its start":   period(billing.SubscriptionRecord{State: billing.StateActive, Plan: basicoMensal, Cancel: &billing.CancelFact{EffectiveOn: day(t, "2027-04-01"), By: dono, At: at(t, "2027-04-01")}}),
		"cancelled choice with a day":  {State: billing.StateCancelled, Plan: basicoMensal, Cancel: cancel, Pending: pending},
		"half details":                 {State: billing.StateTrialing, Plan: profissionalMensal, Details: billing.MaskedDetails{Name: "x"}, Terms: terms(t)},
	}
	for name, r := range bad {
		r.Tenant, r.ID, r.Version = tenantID, testkit.NextID(), 1
		if r.Details.IsZero() {
			r.Details, r.Terms = details(t).Masked(), terms(t)
		}
		if _, err := billing.RestoreSubscription(r); !errors.Is(err, billing.ErrInvalidRecord) {
			t.Errorf("%s: err = %v", name, err)
		}
	}
	if _, err := billing.RestoreSubscription(billing.SubscriptionRecord{ID: testkit.NextID(), State: billing.StateTrialing, Plan: profissionalMensal, Version: 1}); !errors.Is(err, billing.ErrInvalidRecord) {
		t.Errorf("no tenant: %v", err)
	}
}

func TestEvents_Names(t *testing.T) {
	t.Parallel()

	want := []struct {
		e    billing.Event
		name string
	}{
		{billing.TrialStarted{}, "billing.trial_started"},
		{billing.PlanChanged{}, "billing.plan_changed"},
		{billing.FeaturesRemoved{}, "billing.features_removed"},
		{billing.StoreSuspended{}, "billing.store_suspended"},
		{billing.StoreReactivated{}, "billing.store_reactivated"},
		{billing.InvoiceIssued{}, "billing.invoice_issued"},
		{billing.InvoicePaid{}, "billing.invoice_paid"},
		{billing.CancelRequested{}, "billing.cancel_requested"},
		{billing.CancelWithdrawn{}, "billing.cancel_withdrawn"},
		{billing.SubscriptionChanged{}, "billing.subscription_changed"},
	}
	for _, w := range want {
		if w.e.EventName() != w.name {
			t.Errorf("%T = %q, want %q", w.e, w.e.EventName(), w.name)
		}
	}
}

func TestErrors_MatchTheirSentinels(t *testing.T) {
	t.Parallel()

	cases := map[error]error{
		billing.ErrPlanNotFound:     shared.ErrNotFound,
		billing.ErrPlanUnchanged:    shared.ErrConflict,
		billing.ErrProrationOpen:    shared.ErrConflict,
		billing.ErrCancelPending:    shared.ErrConflict,
		billing.ErrNotCancellable:   shared.ErrConflict,
		billing.ErrDetailsRequired:  shared.ErrConflict,
		billing.ErrInvoiceNotOpen:   shared.ErrConflict,
		billing.ErrTrialNotStarted:  shared.ErrConflict,
		billing.ErrInvalidMove:      shared.ErrConflict,
		billing.ErrNotDue:           shared.ErrConflict,
		billing.ErrFeatureNotInPlan: shared.ErrForbidden,
	}
	for err, sentinel := range cases {
		if !errors.Is(err, sentinel) {
			t.Errorf("%v does not match %v", err, sentinel)
		}
	}
	for _, bug := range []error{billing.ErrInvalidCatalogue, billing.ErrInvalidRecord} {
		for _, s := range []error{shared.ErrNotFound, shared.ErrConflict, shared.ErrForbidden, shared.ErrInvalid} {
			if errors.Is(bug, s) {
				t.Errorf("%v matches %v; a bug answers 500", bug, s)
			}
		}
	}
}
