package audit

import (
	"strings"
	"testing"
)

// The tables of ADR 0038 in Atividade: explained in pt-BR, the owner's
// connection and the label's cost for the owner alone, and no token, key id
// or document anywhere.

const shippingOrder = "0190a7a0-0000-7000-8000-000000000001"

func TestExplain_ConnectionIsTheOwnersAlone(t *testing.T) {
	t.Parallel()
	before := data(t, "state", "connected", "account_email", "dono@loja.com.br", "account_name", "Dono da Loja",
		// What audit_row keeps out of the log.
		"access_token_ciphertext", "AAAA", "token_key_id", "k1", "connected_by", ana.String())
	after := data(t, "state", "needs_reconnect", "account_email", "dono@loja.com.br", "account_name", "Dono da Loja")
	rows := []Row{row(1, 10, "shipping_connections", RowUpdate, before, after)}

	got := Explain(rows, owner)
	if len(got) != 1 || got[0].Area != AreaSettings || got[0].Subject.Kind != SubjectSettings {
		t.Fatalf("owner entries = %+v", got)
	}
	if c := got[0].Changes[0]; c.Label != "Melhor Envio" || string(c.From) != `"Conectado"` || string(c.To) != `"Precisa reconectar"` {
		t.Errorf("change = %+v", c)
	}
	for _, e := range got {
		for _, c := range e.Changes {
			for _, secret := range []string{"AAAA", "k1", ana.String(), "Dono da Loja"} {
				if strings.Contains(string(c.From)+string(c.To)+c.Label, secret) {
					t.Errorf("a change shows %q: %+v", secret, c)
				}
			}
		}
	}
}

func TestExplain_ConnectionAccountEmailNeverReachesAnAdmin(t *testing.T) {
	t.Parallel()
	connected := data(t, "state", "connected", "account_email", "dono@loja.com.br")
	rows := []Row{row(1, 10, "shipping_connections", RowInsert, nil, connected)}

	if f := strings.Join(fields(Explain(rows, owner)[0]), " "); f != "shipping_connections.state shipping_connections.account_email" {
		t.Errorf("the owner reads %s", f)
	}
	for _, e := range Explain(rows, admin) {
		for _, c := range e.Changes {
			if strings.Contains(string(c.From)+string(c.To), "dono@loja") || c.Field == "account_email" {
				t.Errorf("the admin reads the account's email: %+v", c)
			}
		}
	}
}

func TestExplain_SenderDocumentIsNeverShown(t *testing.T) {
	t.Parallel()
	before := data(t, "origin_name", "Alta RPM", "origin_document", "52998224725", "origin_postal_code", "01310100", "declare_value", true)
	after := data(t, "origin_name", "Alta RPM", "origin_document", "11222333000181", "origin_postal_code", "01310100", "declare_value", false)
	got := Explain([]Row{row(1, 10, "shipping_settings", RowUpdate, before, after)}, admin)
	if len(got) != 1 {
		t.Fatalf("entries = %+v", got)
	}
	var sawDocument, sawSwitch bool
	for _, c := range got[0].Changes {
		if strings.Contains(string(c.From)+string(c.To), "52998224725") || strings.Contains(string(c.From)+string(c.To), "11222333000181") {
			t.Errorf("a change shows the document: %+v", c)
		}
		switch c.Field {
		case "origin_document":
			sawDocument = string(c.To) == `"alterado"`
		case "declare_value":
			sawSwitch = c.Label == "Declarar o valor dos produtos"
		}
	}
	if !sawDocument || !sawSwitch {
		t.Errorf("changes = %+v, want the document as \"alterado\" and the switch", got[0].Changes)
	}
}

func TestExplain_RuleOfTheTabelaDeFrete(t *testing.T) {
	t.Parallel()
	rule := data(t, "label", "Entrega local", "region", "states", "price_cents", 1_500, "currency", "BRL", "days", 2,
		"free_above_cents", 30_000, "states", []string{"SP"}, "cep_ranges", []string{}, "position", 0)
	got := Explain([]Row{row(1, 10, "shipping_rules", RowInsert, nil, rule)}, admin)
	if len(got) != 1 || got[0].Area != AreaSettings || got[0].Subject.Kind != SubjectSettings {
		t.Fatalf("entries = %+v", got)
	}
	if f := strings.Join(fields(got[0]), " "); f != "shipping_rules.label shipping_rules.region shipping_rules.price_cents shipping_rules.days shipping_rules.free_above_cents" {
		t.Errorf("lists %s, want no array column", f)
	}
	if got[0].Changes[0].Part != "Regra Entrega local" {
		t.Errorf("part = %q", got[0].Changes[0].Part)
	}
}

func TestExplain_ShipmentLabelCostIsTheOwnersAlone(t *testing.T) {
	t.Parallel()
	label := data(t, "order_id", shippingOrder, "kind", "label", "state", "cart", "carrier", "correios", "tracking_code", nil,
		"service_name", "PAC", "label_cost_cents", 2_345, "currency", "BRL", "provider_order_id", "ME-1", "lease_until", nil)
	rows := []Row{row(1, 10, "shipments", RowInsert, nil, label)}

	ownerEntries := Explain(rows, owner)
	if len(ownerEntries) != 1 || ownerEntries[0].Subject.Kind != SubjectOrder || ownerEntries[0].Changes[0].Part != "Envio Correios" {
		t.Fatalf("owner entries = %+v", ownerEntries)
	}
	if f := strings.Join(fields(ownerEntries[0]), " "); !strings.Contains(f, "shipments.label_cost_cents") || strings.Contains(f, "provider_order_id") || strings.Contains(f, "lease") {
		t.Errorf("the owner reads %s", f)
	}
	for _, e := range Explain(rows, admin) {
		for _, c := range e.Changes {
			if c.Field == "label_cost_cents" || strings.Contains(string(c.To), "2345") {
				t.Errorf("the admin reads the label's cost: %+v", c)
			}
		}
	}
}

func TestExplain_TypedCodeOfAnOrder(t *testing.T) {
	t.Parallel()
	typed := data(t, "order_id", shippingOrder, "kind", "typed", "state", "posted", "carrier", "other", "carrier_name", "Rápido Sul",
		"tracking_code", "RS12345", "currency", "BRL")
	got := Explain([]Row{row(1, 10, "shipments", RowInsert, nil, typed)}, admin)
	if len(got) != 1 || got[0].Changes[0].Part != "Envio Rápido Sul" {
		t.Fatalf("entries = %+v", got)
	}
}

func TestExplain_SupplierOrderCarrier(t *testing.T) {
	t.Parallel()
	before := data(t, "number", 12, "supplier_name", "Moto Peças", "carrier", nil, "carrier_name", nil, "tracking_code", nil)
	after := data(t, "number", 12, "supplier_name", "Moto Peças", "carrier", "jet", "carrier_name", nil, "tracking_code", "JT123456")
	got := Explain([]Row{row(1, 10, "supplier_orders", RowUpdate, before, after)}, admin)
	if len(got) != 1 {
		t.Fatalf("entries = %+v", got)
	}
	var carrier, code bool
	for _, c := range got[0].Changes {
		carrier = carrier || (c.Field == "carrier" && string(c.To) == `"J\u0026T Express"`)
		code = code || (c.Field == "tracking_code" && string(c.To) == `"JT123456"`)
	}
	if !carrier || !code {
		t.Errorf("changes = %+v", got[0].Changes)
	}
}

func TestExplain_OrderQuotedFreightAndPackage(t *testing.T) {
	t.Parallel()
	before := data(t, "number", 231, "currency", "BRL", "shipping_service_name", nil, "shipping_price_cents", nil, "carrier_posted_at", nil,
		"carrier_delivered_at", nil)
	after := data(t, "number", 231, "currency", "BRL", "shipping_service_name", "PAC", "shipping_price_cents", 2_490, "carrier_posted_at", "2026-12-05T10:00:00Z",
		"carrier_delivered_at", "2026-12-08T10:00:00Z")
	got := Explain([]Row{row(1, 10, "orders", RowUpdate, before, after)}, admin)
	if len(got) != 1 || len(got[0].Changes) != 4 {
		t.Fatalf("entries = %+v", got)
	}
	pkgBefore := data(t, "name", "Banco", "package_weight_g", nil)
	pkgAfter := data(t, "name", "Banco", "package_weight_g", 1200, "package_height_cm", 10)
	items := Explain([]Row{row(2, 11, "items", RowUpdate, pkgBefore, pkgAfter)}, admin)
	if len(items) != 1 || items[0].Changes[0].Label != "Peso (g)" {
		t.Errorf("item entries = %+v", items)
	}
}

// ADR 0040: the store's "Remuneração por postagem" is a setting the owner and
// the admin read, the percent shown as basis points of kind percent; the fee
// inside an order's frete is the owner's alone.
func TestExplain_PostingFeeSettingsForOwnerAndAdmin(t *testing.T) {
	t.Parallel()
	before := data(t, "posting_fee_basis_points", 0, "posting_fee_fixed_cents", 0, "declare_value", true)
	after := data(t, "posting_fee_basis_points", 1250, "posting_fee_fixed_cents", 200, "declare_value", true)
	rows := []Row{row(1, 10, "shipping_settings", RowUpdate, before, after)}
	for name, v := range map[string]Viewer{"owner": owner, "admin": admin} {
		got := Explain(rows, v)
		if len(got) != 1 || len(got[0].Changes) != 2 {
			t.Fatalf("%s entries = %+v", name, got)
		}
		pct, fixed := got[0].Changes[0], got[0].Changes[1]
		if pct.Field != "posting_fee_basis_points" || pct.Kind != KindPercent || string(pct.From) != "0" || string(pct.To) != "1250" ||
			pct.Label != "Remuneração por postagem (porcentagem)" {
			t.Errorf("%s percent change = %+v", name, pct)
		}
		if fixed.Field != "posting_fee_fixed_cents" || fixed.Kind != KindMoney || string(fixed.To) != "200" || fixed.Currency != "BRL" {
			t.Errorf("%s fixed change = %+v", name, fixed)
		}
	}
}

func TestExplain_OrderPostingFeeIsTheOwnersAlone(t *testing.T) {
	t.Parallel()
	before := data(t, "number", 231, "currency", "BRL", "freight_cents", 0, "shipping_price_cents", nil, "shipping_fee_cents", nil)
	after := data(t, "number", 231, "currency", "BRL", "freight_cents", 3_500, "shipping_price_cents", 3_500, "shipping_fee_cents", 500)
	rows := []Row{row(1, 10, "orders", RowUpdate, before, after)}
	if f := strings.Join(fields(Explain(rows, owner)[0]), " "); !strings.Contains(f, "orders.shipping_fee_cents") {
		t.Errorf("the owner reads %s", f)
	}
	for _, e := range Explain(rows, admin) {
		for _, c := range e.Changes {
			if c.Field == "shipping_fee_cents" {
				t.Errorf("the admin reads the posting fee of an order: %+v", c)
			}
		}
	}
}
