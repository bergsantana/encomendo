package audit

import (
	"strings"
	"testing"
)

// The Asaas account and the Cobranças of ADR 0039 in Atividade: explained
// in pt-BR, the installment setting for the owner only, and neither the
// account's secrets nor a charge attempt's fee anywhere.

func accountRow(t *testing.T, action RowAction, old, new RowData) Row {
	t.Helper()
	return row(40, 900, "payment_accounts", action, old, new)
}

func TestExplain_PaymentAccountOpenedAndApproved(t *testing.T) {
	t.Parallel()
	opened := data(t, "id", "a1", "state", "awaiting_documents", "anticipation", false, "installment_cost", "store",
		"terms_version", "2026-12-02", "terms_accepted_at", "2026-12-02T10:00:00Z",
		// What audit_row keeps out, and what the catalogue lists no column for.
		"provider_account_id", "acc_123", "wallet_id", "wallet_9", "api_key_key_id", "k1", "account_ref", "ref-secret-0123456789abcd",
		"terms_accepted_by", "0190a7a0-0000-7000-8000-000000000001", "version", 1)
	approved := data(t, "id", "a1", "state", "approved", "anticipation", false, "installment_cost", "store",
		"terms_version", "2026-12-02", "terms_accepted_at", "2026-12-02T10:00:00Z", "version", 2)

	got := Explain([]Row{
		accountRow(t, RowInsert, nil, opened),
		row(41, 901, "payment_accounts", RowUpdate, opened, approved),
	}, owner)
	if len(got) != 2 {
		t.Fatalf("entries = %+v", got)
	}
	state := got[0].Changes[0] // newest first: the approval
	if got[0].Area != AreaSettings || got[0].Subject.Kind != SubjectPaymentAccount || got[0].Action != ActionChanged ||
		state.Label != "Conta de recebimento" || string(state.From) != `"Envie os documentos"` || string(state.To) != `"Aprovada"` {
		t.Errorf("approval = %+v", got[0])
	}
	if got[1].Action != ActionCreated {
		t.Errorf("opening action = %q, want the account created", got[1].Action)
	}
	if f := strings.Join(fields(got[1]), " "); f != "payment_accounts.state payment_accounts.anticipation payment_accounts.installment_cost payment_accounts.terms_version payment_accounts.terms_accepted_at" {
		t.Errorf("opening lists %s", f)
	}
	for _, e := range got {
		for _, c := range e.Changes {
			for _, secret := range []string{"acc_123", "wallet_9", "k1", "ref-secret", "000000000001"} {
				if strings.Contains(string(c.From)+string(c.To)+c.Label, secret) {
					t.Errorf("a change shows %q: %+v", secret, c)
				}
			}
		}
	}
}

// Who pays the installments is the owner's setting: the admin reads that the
// account changed, not that field.
func TestExplain_InstallmentCostIsTheOwnersAlone(t *testing.T) {
	t.Parallel()
	before := data(t, "id", "a1", "state", "approved", "anticipation", false, "installment_cost", "store")
	after := data(t, "id", "a1", "state", "approved", "anticipation", true, "installment_cost", "client")
	rows := []Row{accountRow(t, RowUpdate, before, after)}

	if f := strings.Join(fields(Explain(rows, owner)[0]), " "); f != "payment_accounts.anticipation payment_accounts.installment_cost" {
		t.Errorf("the owner reads %s", f)
	}
	adminEntry := Explain(rows, admin)
	if len(adminEntry) != 1 {
		t.Fatalf("admin entries = %+v", adminEntry)
	}
	if f := strings.Join(fields(adminEntry[0]), " "); f != "payment_accounts.anticipation" {
		t.Errorf("the admin reads %s, want the anticipation only", f)
	}
	for _, c := range Explain(rows, owner)[0].Changes {
		if c.Field == "installment_cost" && (string(c.From) != `"A loja paga"` || string(c.To) != `"O cliente paga"`) {
			t.Errorf("installment cost = %s -> %s", c.From, c.To)
		}
	}
}

// Who pays anticipation ("Taxa de antecipação", ADR 0048 choice H) is the
// owner's alone too: the admin reads only that the account changed.
func TestExplain_AnticipationPayerIsTheOwnersAlone(t *testing.T) {
	t.Parallel()
	before := data(t, "id", "a1", "state", "approved", "anticipation", true, "anticipation_payer", "store", "installment_cost", "store")
	after := data(t, "id", "a1", "state", "approved", "anticipation", true, "anticipation_payer", "client", "installment_cost", "store")
	rows := []Row{accountRow(t, RowUpdate, before, after)}

	got := Explain(rows, owner)
	if len(got) != 1 || len(got[0].Changes) != 1 {
		t.Fatalf("owner entries = %+v", got)
	}
	if c := got[0].Changes[0]; c.Field != "anticipation_payer" || c.Label != "Taxa de antecipação" ||
		string(c.From) != `"A loja paga"` || string(c.To) != `"O cliente paga"` {
		t.Errorf("the owner reads %+v", c)
	}
	for _, e := range Explain(rows, admin) {
		for _, c := range e.Changes {
			if c.Field == "anticipation_payer" {
				t.Errorf("the admin reads who pays anticipation: %+v", c)
			}
		}
	}
}

func TestExplain_ChargesOfAnOrder(t *testing.T) {
	t.Parallel()
	order := "0190a7a0-0000-7000-8000-000000000001"
	open := data(t, "id", "c1", "order_id", order, "kind", "deposit", "amount_cents", 15_000, "currency", "BRL",
		"origin", "staff", "state", "open", "expires_at", "2026-12-05T10:00:00Z", "created_by", ana.String())
	cancelled := data(t, "id", "c1", "order_id", order, "kind", "deposit", "amount_cents", 15_000, "currency", "BRL",
		"origin", "staff", "state", "cancelled", "expires_at", "2026-12-05T10:00:00Z", "created_by", ana.String())
	rows := []Row{
		row(1, 10, "charges", RowInsert, nil, open),
		row(2, 11, "charges", RowUpdate, open, cancelled),
	}
	for name, v := range map[string]Viewer{"owner": owner, "admin": admin} {
		got := Explain(rows, v)
		if len(got) != 2 {
			t.Fatalf("%s: entries = %+v", name, got)
		}
		cancel := got[0]
		if cancel.Subject.Kind != SubjectOrder || cancel.Subject.ID != order || cancel.Area != AreaOrders || len(cancel.Changes) != 1 {
			t.Fatalf("%s: cancellation = %+v", name, cancel)
		}
		c := cancel.Changes[0]
		if c.Part != "Cobrança de R$ 150,00" || c.Label != "Situação" || string(c.From) != `"Aberta"` || string(c.To) != `"Cancelada"` {
			t.Errorf("%s: change = %+v", name, c)
		}
		created := got[1]
		if f := strings.Join(fields(created), " "); f != "charges.kind charges.amount_cents charges.origin charges.state charges.expires_at" {
			t.Errorf("%s: creation lists %s", name, f)
		}
	}
}

// A payment made through Asaas is named as such, a payment by hand as before;
// the card surcharge stays with the owner.
func TestExplain_OnlinePaymentIsNamedAsaas(t *testing.T) {
	t.Parallel()
	order := "0190a7a0-0000-7000-8000-000000000001"
	online := data(t, "id", "p1", "order_id", order, "kind", "deposit", "amount_cents", 30_000, "method", "cartao_credito",
		"currency", "BRL", "card_cost_cents", 1_250, "refunded_cents", 0, "charge_attempt_id", "0190a7a0-0000-7000-8000-0000000000bb")
	byHand := data(t, "id", "p2", "order_id", order, "kind", "balance", "amount_cents", 10_000, "method", "pix",
		"currency", "BRL", "charge_attempt_id", nil)
	for want, rows := range map[string][]Row{
		"Pagamento de R$ 300,00 (Cartão de crédito, Asaas)": {row(1, 1, "payments", RowInsert, nil, online)},
		"Pagamento de R$ 100,00 (Pix)":                      {row(2, 2, "payments", RowInsert, nil, byHand)},
	} {
		got := Explain(rows, admin)
		if len(got) != 1 || got[0].Changes[0].Part != want {
			t.Errorf("entry = %+v, want the part %q", got, want)
		}
		for _, c := range got[0].Changes {
			if c.Field == "card_cost_cents" {
				t.Errorf("the admin reads the card surcharge: %+v", c)
			}
			if strings.Contains(string(c.To), "000000000bb") {
				t.Errorf("a change shows the attempt id: %+v", c)
			}
		}
	}
	if f := strings.Join(fields(Explain([]Row{row(1, 1, "payments", RowInsert, nil, online)}, owner)[0]), " "); !strings.Contains(f, "payments.card_cost_cents") {
		t.Errorf("the owner reads %s, want the card surcharge", f)
	}
}

// ADR 0047: unlinking deletes the row, which reads as the account's own
// subject deleted ("Conta do Asaas desvinculada"), with its last state; the
// installment setting stays the owner's and no secret is shown.
func TestExplain_PaymentAccountUnlinked(t *testing.T) {
	t.Parallel()
	last := data(t, "id", "a1", "state", "approved", "anticipation", true, "installment_cost", "client",
		"terms_version", "2026-12-02", "terms_accepted_at", "2026-12-02T10:00:00Z",
		"provider_account_id", "acc_123", "wallet_id", "wallet_9", "api_key_key_id", "k1", "version", 3)
	rows := []Row{accountRow(t, RowDelete, last, nil)}
	got := Explain(rows, owner)
	if len(got) != 1 || got[0].Action != ActionDeleted || got[0].Subject.Kind != SubjectPaymentAccount || got[0].Area != AreaSettings {
		t.Fatalf("entries = %+v", got)
	}
	if f := strings.Join(fields(got[0]), " "); f != "payment_accounts.state payment_accounts.anticipation payment_accounts.installment_cost payment_accounts.terms_version payment_accounts.terms_accepted_at" {
		t.Errorf("the owner reads %s", f)
	}
	if state := got[0].Changes[0]; string(state.From) != `"Aprovada"` || state.To != nil {
		t.Errorf("state = %s -> %s, want the last state only", state.From, state.To)
	}
	adminEntry := Explain(rows, admin)
	if len(adminEntry) != 1 || strings.Contains(strings.Join(fields(adminEntry[0]), " "), "installment_cost") {
		t.Errorf("the admin reads %+v", adminEntry)
	}
	for _, c := range got[0].Changes {
		for _, secret := range []string{"acc_123", "wallet_9", "k1"} {
			if strings.Contains(string(c.From)+string(c.To), secret) {
				t.Errorf("a change shows %q: %+v", secret, c)
			}
		}
	}
}
