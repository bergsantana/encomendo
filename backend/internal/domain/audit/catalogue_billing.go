package audit

// The plan and its invoices in Atividade (ADR 0049, 0045_billing), in the
// settings area: Configurações › Plano. Every role reads the plan, its
// state and its dates (GET /admin/plan is settings:read), so those are
// shown to the admin too. The Dados de cobrança and every amount are the
// owner's alone, as billing:manage is, so they are flagged Cost. The Asaas
// ids, the plan versions, who asked a cancel (the entry's actor says it) and
// the worker's next step are never listed.

var planNames = map[string]string{"basico": "Básico", "profissional": "Profissional", "avancado": "Avançado"}

var cycleNames = map[string]string{"monthly": "Mensal", "yearly": "Anual"}

// billingTables returns the subscription and its invoices.
func billingTables() []Table {
	return []Table{subscriptionTable(), invoiceTable()}
}

func subscriptionTable() Table {
	return Table{Name: "subscriptions", Area: AreaSettings, Subject: SubjectSettings, Fields: []Field{
		{Column: "state", Label: "Assinatura", Kind: KindText, Values: map[string]string{
			"trialing": "Teste grátis", "active": "Ativa", "past_due": "Fatura vencida",
			"suspended": "Suspensa por falta de pagamento", "cancelled": "Cancelada",
		}},
		{Column: "plan_key", Label: "Plano", Kind: KindText, Values: planNames},
		{Column: "plan_cycle", Label: "Ciclo do plano", Kind: KindText, Values: cycleNames},
		{Column: "trial_ends_on", Label: "Teste grátis até", Kind: KindDate},
		{Column: "period_start", Label: "Início do período", Kind: KindDate},
		{Column: "period_end", Label: "Fim do período", Kind: KindDate},
		{Column: "pending_plan_key", Label: "Muda para o plano", Kind: KindText, Values: planNames},
		{Column: "pending_plan_cycle", Label: "Muda para o ciclo", Kind: KindText, Values: cycleNames},
		{Column: "pending_effective_on", Label: "Mudança de plano em", Kind: KindDate},
		{Column: "cancel_effective_on", Label: "Cancelamento em", Kind: KindDate},
		{Column: "grace_ends_on", Label: "Pagar até", Kind: KindDate},
		{Column: "suspended_at", Label: "Suspensa em", Kind: KindDateTime},
		{Column: "billing_name", Label: "Nome ou razão social", Kind: KindText, Cost: true},
		{Column: "billing_email", Label: "E-mail para as faturas", Kind: KindText, Cost: true},
		{Column: "billing_document_masked", Label: "CPF ou CNPJ", Kind: KindText, Cost: true},
		{Column: "terms_version", Label: "Versão dos termos", Kind: KindText},
		{Column: "terms_accepted_at", Label: "Termos aceitos em", Kind: KindDateTime},
	}}
}

var invoiceKinds = map[string]string{
	"first": "Primeira fatura", "renewal": "Renovação", "proration": "Mudança de plano", "reactivation": "Reativação",
}

// invoiceParts name an invoice by its kind, as the screens do ("Há uma
// fatura da mudança de plano em aberto").
var invoiceParts = map[string]string{
	"first": "Primeira fatura", "renewal": "Fatura de renovação", "proration": "Fatura da mudança de plano",
	"reactivation": "Fatura de reativação",
}

// invoiceTable is one Fatura, named by its kind; its amount and the day it
// was paid are the owner's.
func invoiceTable() Table {
	return Table{Name: "billing_invoices", Area: AreaSettings, Subject: SubjectSettings,
		Part: coded("kind", invoiceParts), CurrencyColumn: "currency",
		Fields: []Field{
			{Column: "kind", Label: "Tipo da fatura", Kind: KindText, Values: invoiceKinds},
			{Column: "plan_key", Label: "Plano", Kind: KindText, Values: planNames},
			{Column: "plan_cycle", Label: "Ciclo do plano", Kind: KindText, Values: cycleNames},
			{Column: "period_start", Label: "Início do período", Kind: KindDate},
			{Column: "period_end", Label: "Fim do período", Kind: KindDate},
			{Column: "amount_cents", Label: "Valor", Kind: KindMoney, Cost: true},
			{Column: "due_date", Label: "Vencimento", Kind: KindDate},
			{Column: "state", Label: "Situação", Kind: KindText, Values: map[string]string{
				"open": "Em aberto", "paid": "Paga", "void": "Cancelada",
			}},
			{Column: "paid_at", Label: "Paga em", Kind: KindDateTime, Cost: true},
			{Column: "void_reason", Label: "Motivo do cancelamento", Kind: KindText, Values: map[string]string{
				"reissued": "Emitida de novo", "cancelled": "Assinatura cancelada", "superseded": "Substituída",
			}},
		}}
}
