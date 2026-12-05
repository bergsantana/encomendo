package audit

import (
	"strings"
	"testing"
)

// The plan and its invoices of ADR 0049 in Atividade: the plan and its dates
// for every reader, the Dados de cobrança and the amounts for the owner
// alone, and never an Asaas id or the worker's next step.

func TestExplain_SubscriptionPlanForAllDetailsForTheOwner(t *testing.T) {
	t.Parallel()
	before := data(t, "id", "s1", "state", "trialing", "plan_key", "profissional", "plan_cycle", "monthly",
		"trial_ends_on", "2026-12-19", "asaas_customer_id", "cus_123", "next_action_at", "2026-12-19T03:00:00Z")
	after := data(t, "id", "s1", "state", "trialing", "plan_key", "profissional", "plan_cycle", "monthly",
		"trial_ends_on", "2026-12-19", "pending_plan_key", "avancado", "pending_plan_cycle", "yearly",
		"pending_effective_on", "2026-12-19", "billing_name", "Alta RPM Ltda", "billing_email", "dono@altarpm.com.br",
		"billing_document_masked", "**.345.678/0001-**", "asaas_customer_id", "cus_123",
		"next_action_at", "2026-12-19T03:00:00Z")
	rows := []Row{row(1, 10, "subscriptions", RowUpdate, before, after)}

	got := Explain(rows, owner)
	if len(got) != 1 || got[0].Area != AreaSettings || got[0].Subject.Kind != SubjectSettings {
		t.Fatalf("owner entries = %+v", got)
	}
	if f := strings.Join(fields(got[0]), " "); f != "subscriptions.pending_plan_key subscriptions.pending_plan_cycle "+
		"subscriptions.pending_effective_on subscriptions.billing_name subscriptions.billing_email subscriptions.billing_document_masked" {
		t.Errorf("the owner reads %s", f)
	}
	if c := got[0].Changes[0]; c.Label != "Muda para o plano" || string(c.To) != `"Avançado"` {
		t.Errorf("change = %+v", c)
	}
	adminSees := Explain(rows, admin)
	if f := strings.Join(fields(adminSees[0]), " "); f != "subscriptions.pending_plan_key subscriptions.pending_plan_cycle subscriptions.pending_effective_on" {
		t.Errorf("the admin reads %s", f)
	}
	for _, e := range append(got, adminSees...) {
		for _, c := range e.Changes {
			if strings.Contains(string(c.From)+string(c.To), "cus_123") || strings.Contains(c.Field, "next_action") {
				t.Errorf("a change shows an Asaas id or the next step: %+v", c)
			}
		}
	}
}

func TestExplain_InvoiceAmountIsTheOwnersAlone(t *testing.T) {
	t.Parallel()
	open := data(t, "id", "i1", "kind", "proration", "plan_key", "avancado", "plan_cycle", "monthly",
		"period_start", "2026-12-05", "period_end", "2027-01-05", "amount_cents", 4000, "currency", "BRL",
		"due_date", "2026-12-05", "state", "open")
	paid := data(t, "id", "i1", "kind", "proration", "plan_key", "avancado", "plan_cycle", "monthly",
		"period_start", "2026-12-05", "period_end", "2027-01-05", "amount_cents", 4000, "currency", "BRL",
		"due_date", "2026-12-05", "state", "paid", "paid_at", "2026-12-05T13:00:00Z")
	rows := []Row{row(1, 10, "billing_invoices", RowUpdate, open, paid)}

	got := Explain(rows, owner)
	if len(got) != 1 || got[0].Changes[0].Part != "Fatura da mudança de plano" {
		t.Fatalf("owner entries = %+v", got)
	}
	if f := strings.Join(fields(got[0]), " "); f != "billing_invoices.state billing_invoices.paid_at" {
		t.Errorf("the owner reads %s", f)
	}
	created := Explain([]Row{row(2, 11, "billing_invoices", RowInsert, nil, open)}, admin)
	for _, c := range created[0].Changes {
		if c.Field == "amount_cents" || c.Field == "paid_at" {
			t.Errorf("the admin reads the invoice's %s: %+v", c.Field, c)
		}
	}
}
