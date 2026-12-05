package audit

import (
	"strings"
	"testing"

	"github.com/bergsantana/encomendo/backend/internal/domain/portal"
)

// neverShown are columns no catalogue entry may list (doc.go).
var neverShown = map[string]bool{"id": true, "tenant_id": true, "version": true, "created_at": true, "updated_at": true}

func TestCatalogue_NamesAreUniqueAndKnown(t *testing.T) {
	t.Parallel()
	seen := map[string]bool{}
	for _, tab := range Catalogue() {
		if seen[tab.Name] {
			t.Errorf("%s is in the catalogue twice", tab.Name)
		}
		seen[tab.Name] = true
		if !tab.Area.Valid() || tab.Subject == "" {
			t.Errorf("%s: area %q subject %q", tab.Name, tab.Area, tab.Subject)
		}
		if len(tab.Fields) == 0 {
			t.Errorf("%s lists no field", tab.Name)
		}
		for _, p := range tab.Parents {
			if p.Column == "" || p.Kind == "" {
				t.Errorf("%s: a parent without a column or kind", tab.Name)
			}
		}
	}
	// The tables audited before milestone 8, those 0023 adds (ADR 0034), those
	// 0029 adds (ADR 0039), those 0030 adds (ADR 0038) and 0034's (ADR 0043).
	// The migration test of step 8.5 compares this list with the triggers.
	for _, name := range strings.Fields(`memberships invitations tenant_settings categories attributes items item_costs
		kits suppliers supplier_items customers customer_addresses orders order_lines order_items payments
		supplier_orders purchase_lines purchase_line_costs stock_items stock_movements production_jobs
		production_stages storefronts payment_accounts charges shipping_settings shipping_connections shipping_rules
		shipments meta_connections ads ads_settings leads subscriptions billing_invoices`) {
		if !seen[name] {
			t.Errorf("%s has an audit trigger but no catalogue entry", name)
		}
	}
}

func TestCatalogue_NeverListsIdsVersionsOrHashes(t *testing.T) {
	t.Parallel()
	for _, tab := range Catalogue() {
		for _, f := range tab.Fields {
			if neverShown[f.Column] || strings.HasSuffix(f.Column, "_hash") || strings.HasSuffix(f.Column, "_id") {
				t.Errorf("%s.%s must never be shown", tab.Name, f.Column)
			}
			if f.Label == "" || !f.Kind.valid() {
				t.Errorf("%s.%s: label %q kind %q", tab.Name, f.Column, f.Label, f.Kind)
			}
		}
	}
}

func TestCatalogue_FlagsEveryCostColumn(t *testing.T) {
	t.Parallel()
	// The schema-driven check is step 8.5's TestCatalogue_CostColumnsFlagged;
	// this pins the names the catalogue lists today.
	for _, tab := range Catalogue() {
		for _, f := range tab.Fields {
			if (looksLikeCost(f.Column) || ownerOnly[tab.Name+"."+f.Column]) != f.Cost {
				t.Errorf("%s.%s: cost flag %v, want %v", tab.Name, f.Column, f.Cost, looksLikeCost(f.Column))
			}
		}
	}
}

// ownerOnly lists the columns flagged Cost though their names do not say
// cost, paid or margin: data only the owner sees. The account's email of the
// Melhor Envio link belongs to the owner's connection (code design section
// 11, M5). Step 11.4's schema test applies the same exception.
// The posting fee inside an order's frete is the store's pay, internal like a
// cost (ADR 0040). Who pays anticipation is the owner's card setting, like
// who pays the installments (ADR 0048 choice H).
var ownerOnly = map[string]bool{
	"shipping_connections.account_email": true, "orders.shipping_fee_cents": true, "payment_accounts.anticipation_payer": true,
	// The Dados de cobrança and the invoices' amounts are billing:manage's,
	// the owner's alone (ADR 0049).
	"subscriptions.billing_name": true, "subscriptions.billing_email": true,
	"subscriptions.billing_document_masked": true, "billing_invoices.amount_cents": true,
}

// looksLikeCost is the rule step 8.5's schema test applies to every column
// of an audited table: a cost, a price paid or a profit margin. "Margem de
// segurança" (safety_margin_days, that exact column) is days, not money.
func looksLikeCost(column string) bool {
	column = strings.ReplaceAll(column, "safety_margin_days", "")
	return strings.Contains(column, "cost") || strings.Contains(column, "paid") || strings.Contains(column, "margin")
}

func TestCatalogue_LabelsUseNoNicheWord(t *testing.T) {
	t.Parallel()
	// Niche words come from the store's template (CLAUDE.md, Language); the
	// assembly word is the {Montagem} token the screen fills in.
	niche := []string{"peça", "moto", "módulo", "telhado", "ambiente", "instalação", "montagem"}
	for _, tab := range Catalogue() {
		for _, f := range tab.Fields {
			label := strings.ToLower(strings.ReplaceAll(f.Label, "{Montagem}", ""))
			for _, w := range niche {
				if strings.Contains(label, w) {
					t.Errorf("%s.%s label %q holds the niche word %q", tab.Name, f.Column, f.Label, w)
				}
			}
		}
	}
}

func (k FieldKind) valid() bool {
	switch k {
	case KindText, KindMoney, KindDate, KindDateTime, KindNumber, KindBool, KindPercent:
		return true
	}
	return false
}

func TestFormatMoney(t *testing.T) {
	t.Parallel()
	for cents, want := range map[int64]string{0: "R$ 0,00", 5: "R$ 0,05", 30_000: "R$ 300,00", 123_456_789: "R$ 1.234.567,89", -1_050: "-R$ 10,50"} {
		if got := formatMoney(cents, "BRL"); got != want {
			t.Errorf("formatMoney(%d) = %q, want %q", cents, got, want)
		}
	}
	if got := formatMoney(100, "USD"); got != "USD 1,00" {
		t.Errorf("another currency = %q", got)
	}
}

func TestParts(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		part func(RowData) string
		row  RowData
		want string
	}{
		"kit line":             {lineName, data(t, "kit", map[string]any{"name": "Kit Scrambler"}), "Kit Scrambler"},
		"loose line":           {lineName, data(t, "kit", nil), "Item avulso"},
		"item":                 {itemName, data(t, "snapshot", map[string]any{"name": "Banco de couro"}), "Item Banco de couro"},
		"item no snapshot":     {itemName, RowData{}, "Item"},
		"payment no amount":    {paymentName, RowData{}, "Pagamento"},
		"payment other method": {paymentName, data(t, "amount_cents", 1_000, "method", "boleto"), "Pagamento de R$ 10,00"},
		"charge":               {chargeName, data(t, "amount_cents", 15_000, "currency", "BRL"), "Cobrança de R$ 150,00"},
		"charge no amount":     {chargeName, RowData{}, "Cobrança"},
		"unknown code kept":    {coded("kind", movementKinds), data(t, "kind", "gift"), "gift"},
		"no number":            {numbered("P-", "number"), data(t, "number", 0), ""},
		"five digits":          {numbered("C-", "number"), data(t, "number", 12_345), "C-12345"},
		"prefix alone":         {prefixed("Etapa", "name"), RowData{}, "Etapa"},
	} {
		if got := tc.part(tc.row); got != tc.want {
			t.Errorf("%s: %q, want %q", name, got, tc.want)
		}
	}
}

func TestValid(t *testing.T) {
	t.Parallel()
	for _, a := range Areas() {
		if !a.Valid() {
			t.Errorf("%s is not valid", a)
		}
	}
	for _, k := range []ActorKind{ActorMember, ActorSystem, ActorStore, ActorClient, ActorAnonymous} {
		if !k.Valid() {
			t.Errorf("%s is not valid", k)
		}
	}
	if Area("vendas").Valid() || ActorKind("robot").Valid() {
		t.Error("an unknown area or actor kind is valid")
	}
}

func TestLooksLikeCost(t *testing.T) {
	t.Parallel()
	for column, want := range map[string]bool{
		"cost_cents": true, "paid_cost_cents": true, "margin_cents": true, "safety_margin_days": false,
		"safety_margin_cost_cents": true, "price_cents": false,
	} {
		if got := looksLikeCost(column); got != want {
			t.Errorf("looksLikeCost(%s) = %v, want %v", column, got, want)
		}
	}
}

func TestCatalogue_StyleNamesComeFromThePortalRegistry(t *testing.T) {
	t.Parallel()
	tab, ok := tableNamed("storefronts")
	if !ok {
		t.Fatal("storefronts is not in the catalogue")
	}
	for _, f := range tab.Fields {
		if f.Column != "presentation_key" {
			continue
		}
		if f.Null != "Padrão" || len(f.Values) != len(portal.Presentations()) {
			t.Errorf("presentation_key null %q values %v", f.Null, f.Values)
		}
		for _, p := range portal.Presentations() {
			if f.Values[p.Key.String()] != p.Name {
				t.Errorf("style %s is %q, want %q", p.Key, f.Values[p.Key.String()], p.Name)
			}
		}
		return
	}
	t.Error("storefronts does not list presentation_key")
}
