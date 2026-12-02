package audit

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

var (
	t0    = time.Date(2026, 12, 1, 15, 0, 0, 0, time.UTC)
	ana   = shared.UserID(shared.NewV7(t0.UnixMilli(), [10]byte{7}))
	store = shared.TenantID(shared.NewV7(t0.UnixMilli(), [10]byte{8}))
	other = shared.TenantID(shared.NewV7(t0.UnixMilli(), [10]byte{9}))
	owner = Viewer{Store: store, SeesCosts: true}
	admin = Viewer{Store: store, SeesCosts: false}
)

// data builds a row's columns from Go values.
func data(t *testing.T, kv ...any) RowData {
	t.Helper()
	out := RowData{}
	for i := 0; i+1 < len(kv); i += 2 {
		b, err := json.Marshal(kv[i+1])
		if err != nil {
			t.Fatal(err)
		}
		out[kv[i].(string)] = b
	}
	return out
}

func row(id int64, xact uint64, table string, action RowAction, old, new RowData) Row {
	return Row{Tenant: store, ID: id, Xact: xact, At: t0, Table: table, Action: action, Actor: ana, ActorKind: ActorMember, Old: old, New: new}
}

func fields(e Entry) []string {
	var out []string
	for _, c := range e.Changes {
		out = append(out, c.Table+"."+c.Field)
	}
	return out
}

func TestExplain_OneEntryPerSubjectAndTransaction(t *testing.T) {
	t.Parallel()
	order := "0190a7a0-0000-7000-8000-000000000001"
	rows := []Row{
		row(10, 500, "orders", RowUpdate,
			data(t, "id", order, "number", 231, "freight_cents", 0, "currency", "BRL", "version", 1),
			data(t, "id", order, "number", 231, "freight_cents", 2_500, "currency", "BRL", "version", 2)),
		row(11, 500, "payments", RowInsert, nil,
			data(t, "id", "p1", "order_id", order, "kind", "deposit", "amount_cents", 30_000, "method", "pix", "currency", "BRL")),
		row(12, 501, "customers", RowUpdate, data(t, "id", "c1", "name", "João"), data(t, "id", "c1", "name", "João Silva")),
	}
	got := Explain(rows, admin)
	if len(got) != 2 {
		t.Fatalf("entries = %+v, want one per transaction and subject", got)
	}
	// Newest first: same instant, so the later transaction first.
	if got[0].Subject.Kind != SubjectCustomer || got[0].Subject.Label != "João Silva" || got[0].Action != ActionChanged {
		t.Errorf("first entry = %+v, want the customer's change", got[0])
	}
	o := got[1]
	if o.Subject != (Subject{Kind: SubjectOrder, ID: order, Label: "P-0231"}) || o.Area != AreaOrders || o.Action != ActionChanged || o.FirstRow != 10 {
		t.Errorf("order entry = %+v", o)
	}
	if f := strings.Join(fields(o), " "); f != "orders.freight_cents payments.kind payments.amount_cents payments.method" {
		t.Errorf("order changes = %s", f)
	}
	pay := o.Changes[1]
	if pay.Part != "Pagamento de R$ 300,00 (Pix)" || string(pay.To) != `"Sinal"` || pay.From != nil || pay.Row != RowInsert {
		t.Errorf("payment change = %+v (to %s)", pay, pay.To)
	}
	if freight := o.Changes[0]; string(freight.From) != "0" || string(freight.To) != "2500" || freight.Currency != "BRL" || freight.Part != "" {
		t.Errorf("freight change = %+v", freight)
	}
}

func TestExplain_ChildOnlyEntryHasNoLabelAndTheChildArea(t *testing.T) {
	t.Parallel()
	item := "0190a7a0-0000-7000-8000-0000000000aa"
	rows := []Row{row(1, 7, "supplier_items", RowUpdate,
		data(t, "item_id", item, "role", "main", "lead_days", 10, "cost_cents", 40_000, "currency", "BRL"),
		data(t, "item_id", item, "role", "main", "lead_days", 12, "cost_cents", 45_000, "currency", "BRL"))}
	got := Explain(rows, owner)
	if len(got) != 1 || got[0].Subject != (Subject{Kind: SubjectItem, ID: item}) || got[0].Area != AreaCatalog {
		t.Fatalf("entries = %+v, want one for the item, its label left to the app", got)
	}
	if f := strings.Join(fields(got[0]), " "); f != "supplier_items.lead_days supplier_items.cost_cents" || got[0].Changes[0].Part != "Fornecedor principal" {
		t.Errorf("owner's changes = %s (part %q)", f, got[0].Changes[0].Part)
	}
}

func TestExplain_CostsOnlyForTheOwner(t *testing.T) {
	t.Parallel()
	item := "0190a7a0-0000-7000-8000-0000000000bb"
	line := "0190a7a0-0000-7000-8000-0000000000cc"
	rows := []Row{
		row(1, 9, "supplier_items", RowUpdate,
			data(t, "item_id", item, "role", "main", "lead_days", 10, "cost_cents", 40_000),
			data(t, "item_id", item, "role", "main", "lead_days", 12, "cost_cents", 45_000)),
		row(2, 9, "item_costs", RowInsert, nil, data(t, "item_id", item, "cost_cents", 9_900, "currency", "BRL")),
		row(3, 9, "purchase_line_costs", RowUpdate,
			data(t, "line_id", line, "cost_cents", 40_000, "paid_cost_cents", nil),
			data(t, "line_id", line, "cost_cents", 40_000, "paid_cost_cents", 38_000)),
	}
	asAdmin := Explain(rows, admin)
	if len(asAdmin) != 1 || strings.Join(fields(asAdmin[0]), " ") != "supplier_items.lead_days" {
		t.Errorf("admin = %+v, want only the lead time, and no entry made of costs alone", asAdmin)
	}
	b, err := json.Marshal(asAdmin)
	if err != nil {
		t.Fatal(err)
	}
	for _, amount := range []string{"40000", "45000", "9900", "38000", "400,00", "99,00", "380,00"} {
		if strings.Contains(string(b), amount) {
			t.Errorf("the admin's entries hold the cost %s: %s", amount, b)
		}
	}
	asOwner := Explain(rows, owner)
	if len(asOwner) != 2 {
		t.Fatalf("owner = %+v, want the item and the purchase line", asOwner)
	}
	if f := strings.Join(fields(asOwner[0]), " "); f != "supplier_items.lead_days supplier_items.cost_cents item_costs.cost_cents" {
		t.Errorf("owner's item changes = %s", f)
	}
	if paid := asOwner[1].Changes[0]; paid.Field != "paid_cost_cents" || string(paid.From) != "null" || string(paid.To) != "38000" {
		t.Errorf("owner's price paid = %+v", paid)
	}
}

func TestExplain_DropsUnlistedColumnsAndTables(t *testing.T) {
	t.Parallel()
	rows := []Row{
		row(1, 3, "customers", RowUpdate,
			data(t, "id", "c1", "name", "Ana", "version", 1, "client_account_id", nil, "secret_hash", "x"),
			data(t, "id", "c1", "name", "Ana", "version", 2, "client_account_id", "acc", "secret_hash", "y")),
		row(2, 3, "idempotency_keys", RowInsert, nil, data(t, "key", "k")),
	}
	if got := Explain(rows, owner); len(got) != 0 {
		t.Errorf("entries = %+v, want none: nothing listed changed", got)
	}
}

func TestExplain_InsertsShowToAndDeletesShowFrom(t *testing.T) {
	t.Parallel()
	rows := []Row{
		row(1, 4, "categories", RowInsert, nil, data(t, "id", "k1", "name", "Bancos", "position", 2)),
		row(2, 5, "categories", RowDelete, data(t, "id", "k2", "name", "Rodas", "position", 3), nil),
		row(3, 6, "invitations", RowInsert, nil, data(t, "id", "i1", "email", "bia@loja.com", "role", "staff", "accepted_at", nil)),
	}
	got := Explain(rows, owner)
	if len(got) != 3 {
		t.Fatalf("entries = %+v", got)
	}
	created, deleted, invited := got[2], got[1], got[0]
	if created.Action != ActionCreated || created.Subject.Label != "Bancos" || created.Changes[0].From != nil || string(created.Changes[0].To) != `"Bancos"` {
		t.Errorf("created = %+v", created)
	}
	if deleted.Action != ActionDeleted || deleted.Subject.Label != "Rodas" || deleted.Changes[0].To != nil || string(deleted.Changes[0].From) != `"Rodas"` {
		t.Errorf("deleted = %+v", deleted)
	}
	if f := strings.Join(fields(invited), " "); f != "invitations.email invitations.role" || string(invited.Changes[1].To) != `"Funcionário"` {
		t.Errorf("invitation = %s %s: null fields left out, the role named", f, invited.Changes[1].To)
	}
}

func TestExplain_StoreWideSubjectsAndOldRows(t *testing.T) {
	t.Parallel()
	rows := []Row{
		// Two stages saved in one transaction: one entry, a part per stage.
		row(1, 8, "production_stages", RowInsert, nil, data(t, "id", "s1", "name", "Corte", "position", 1)),
		row(2, 8, "production_stages", RowInsert, nil, data(t, "id", "s2", "name", "Pintura", "position", 2)),
		// Two rows written before 0023: no transaction, an entry each.
		row(3, 0, "tenant_settings", RowUpdate, data(t, "deposit_percent", 50), data(t, "deposit_percent", 40)),
		row(4, 0, "tenant_settings", RowUpdate, data(t, "assembly_days", 3), data(t, "assembly_days", 2)),
	}
	got := Explain(rows, owner)
	if len(got) != 3 {
		t.Fatalf("entries = %+v, want the stages and two old settings rows", got)
	}
	stages := got[0]
	if stages.Subject != (Subject{Kind: SubjectProductionStages}) || len(stages.Changes) != 4 || stages.Changes[0].Part != "Etapa Corte" || stages.Changes[2].Part != "Etapa Pintura" {
		t.Errorf("stages = %+v", stages)
	}
	if got[1].Subject.Kind != SubjectSettings || got[2].Subject.Kind != SubjectSettings || got[1].FirstRow == got[2].FirstRow {
		t.Errorf("old rows = %+v / %+v, want an entry each", got[1], got[2])
	}
	if got[1].Changes[0].Label != "Dias de {Montagem}" && got[2].Changes[0].Label != "Dias de {Montagem}" {
		t.Error("the assembly days label lost its {Montagem} token")
	}
}

func TestExplain_KeepsTheActor(t *testing.T) {
	t.Parallel()
	for _, kind := range []ActorKind{ActorMember, ActorSystem, ActorStore, ActorClient, ActorAnonymous} {
		r := row(1, 2, "customers", RowInsert, nil, data(t, "id", "c1", "name", "Ana"))
		r.ActorKind = kind
		if kind != ActorMember {
			r.Actor = shared.UserID{}
		}
		got := Explain([]Row{r}, owner)
		if len(got) != 1 || got[0].ActorKind != kind || (kind != ActorMember && !got[0].Actor.IsZero()) {
			t.Errorf("%s: entries = %+v", kind, got)
		}
	}
}

func TestExplain_DropsValuesOfTheWrongShape(t *testing.T) {
	t.Parallel()
	// An object where text is expected never leaves the package.
	rows := []Row{row(1, 2, "customers", RowUpdate,
		data(t, "id", "c1", "name", "Ana"),
		data(t, "id", "c1", "name", map[string]any{"first": "Ana"}))}
	if got := Explain(rows, owner); len(got) != 0 {
		t.Errorf("entries = %+v, want none", got)
	}
}

func FuzzExplain(f *testing.F) {
	f.Add("orders", "update", `{"id":"o","number":1,"freight_cents":0}`, `{"id":"o","number":1,"freight_cents":10}`)
	f.Add("payments", "insert", `{}`, `{"order_id":"o","amount_cents":5,"method":"pix"}`)
	f.Add("customer_addresses", "delete", `{"customer_id":"c","label":"Casa"}`, `null`)
	f.Add("tenant_settings", "update", `{"time_zone":"America/Manaus"}`, `{"time_zone":[1,2]}`)
	f.Fuzz(func(t *testing.T, table, action, oldJSON, newJSON string) {
		var old, new RowData
		_ = json.Unmarshal([]byte(oldJSON), &old) // invalid JSON is a nil row: Explain must cope
		_ = json.Unmarshal([]byte(newJSON), &new)
		for _, v := range []Viewer{owner, admin} {
			for _, e := range Explain([]Row{{Tenant: store, ID: 1, Xact: 1, Table: table, Action: RowAction(action), Old: old, New: new}}, v) {
				for _, c := range e.Changes {
					if !v.SeesCosts && strings.Contains(c.Field, "cost") {
						t.Errorf("a cost field reached a viewer without costs: %+v", c)
					}
					for _, raw := range []json.RawMessage{c.From, c.To} {
						if len(raw) > 0 && (raw[0] == '{') {
							t.Errorf("an object value left the package: %s", raw)
						}
					}
				}
			}
		}
	})
}

func TestExplain_NewestFirstAndValueShapes(t *testing.T) {
	t.Parallel()
	older := row(1, 20, "customers", RowUpdate, data(t, "id", "c1", "name", "A"), data(t, "id", "c1", "name", "B"))
	newer := row(2, 10, "kits", RowUpdate,
		data(t, "id", "k1", "name", "Kit", "published", false, "archived_at", nil, "price_cents", 100),
		data(t, "id", "k1", "name", "Kit", "published", true, "archived_at", "2026-12-02T10:00:00Z", "price_cents", 1.5))
	newer.At = t0.Add(time.Hour)
	got := Explain([]Row{older, newer}, owner)
	if len(got) != 2 || got[0].Subject.Kind != SubjectKit {
		t.Fatalf("entries = %+v, want the later one first, whatever its transaction number", got)
	}
	// A fractional amount is not money in cents: that field is dropped.
	if f := strings.Join(fields(got[0]), " "); f != "kits.published kits.archived_at" {
		t.Errorf("kit changes = %s", f)
	}
	if b := got[0].Changes[0]; string(b.From) != "false" || string(b.To) != "true" {
		t.Errorf("published = %s -> %s", b.From, b.To)
	}
	// A bool where a date is expected is dropped too, and spacing never makes a change.
	odd := row(3, 30, "kits", RowUpdate,
		data(t, "id", "k1", "archived_at", true, "name", "Kit"),
		RowData{"id": json.RawMessage(`"k1"`), "archived_at": json.RawMessage(`false`), "name": json.RawMessage(` "Kit" `)})
	if got := Explain([]Row{odd}, owner); len(got) != 0 {
		t.Errorf("entries = %+v, want none", got)
	}
}

func TestExplain_OnlyTheReadersStore(t *testing.T) {
	t.Parallel()
	// A client deleting their account writes, in one transaction, the rows
	// of every store they bought from.
	mine := row(1, 40, "orders", RowUpdate, data(t, "id", "o1", "number", 7, "freight_cents", 0), data(t, "id", "o1", "number", 7, "freight_cents", 5))
	theirs := row(2, 40, "orders", RowUpdate, data(t, "id", "o2", "number", 9, "freight_cents", 0), data(t, "id", "o2", "number", 9, "freight_cents", 5))
	theirs.Tenant = other
	got := Explain([]Row{mine, theirs}, owner)
	if len(got) != 1 || got[0].Subject.ID != "o1" {
		t.Errorf("entries = %+v, want only the reader's store's order", got)
	}
	if got := Explain([]Row{mine}, Viewer{SeesCosts: true}); len(got) != 0 {
		t.Errorf("a viewer with no store got %+v, want nothing", got)
	}
}

func TestExplain_StorefrontStyleAndHero(t *testing.T) {
	t.Parallel()
	style := row(1, 20, "storefronts", RowUpdate,
		data(t, "presentation_key", nil, "hero_title", nil, "hero_text", "Antigo", "hero_cta", nil, "cover_focal_x", nil),
		data(t, "presentation_key", "motos_sport", "hero_title", "Sua moto, do seu jeito", "hero_text", nil, "hero_cta", "fit", "cover_focal_x", 40))
	got := Explain([]Row{style}, admin)
	if len(got) != 1 || got[0].Subject.Kind != SubjectStorefront {
		t.Fatalf("entries = %+v, want one storefront entry", got)
	}
	want := map[string][2]string{
		"presentation_key": {`"Padrão"`, `"Esportiva"`},
		"hero_title":       {`null`, `"Sua moto, do seu jeito"`},
		"hero_text":        {`"Antigo"`, `null`},
		"hero_cta":         {`null`, `"Pergunta da página"`},
	}
	labels := map[string]string{
		"presentation_key": "Estilo da página", "hero_title": "Título da capa", "hero_text": "Texto da capa", "hero_cta": "Botão da capa",
	}
	if len(got[0].Changes) != len(want) {
		t.Fatalf("changes = %v, want the four listed fields (the focal point is not listed)", fields(got[0]))
	}
	for _, c := range got[0].Changes {
		w, ok := want[c.Field]
		if !ok || string(c.From) != w[0] || string(c.To) != w[1] || c.Label != labels[c.Field] {
			t.Errorf("%s = %s -> %s label %q, want %v %q", c.Field, c.From, c.To, c.Label, w, labels[c.Field])
		}
	}
}

func TestExplain_StorefrontStyleBackToDefaultAndRetiredKey(t *testing.T) {
	t.Parallel()
	back := row(1, 21, "storefronts", RowUpdate, data(t, "presentation_key", "motos_cruiser_1"), data(t, "presentation_key", nil))
	retired := row(2, 22, "storefronts", RowUpdate, data(t, "presentation_key", "motos_old"), data(t, "presentation_key", "motos_cruiser_2"))
	got := Explain([]Row{back, retired}, owner)
	if len(got) != 2 {
		t.Fatalf("entries = %+v", got)
	}
	if c := got[1].Changes[0]; string(c.From) != `"Custom"` || string(c.To) != `"Padrão"` {
		t.Errorf("back to Padrão = %s -> %s", c.From, c.To)
	}
	if c := got[0].Changes[0]; string(c.From) != `"motos_old"` || string(c.To) != `"Clássica"` {
		t.Errorf("retired key = %s -> %s, want the stored key shown raw", c.From, c.To)
	}
}

func TestExplain_StorefrontOnlyHeroButtonChangeAppears(t *testing.T) {
	t.Parallel()
	only := row(1, 23, "storefronts", RowUpdate,
		data(t, "hero_cta", "kits", "colour", "#123456", "cover_focal_x", 10, "cover_focal_y", 10),
		data(t, "hero_cta", "build", "colour", "#123456", "cover_focal_x", 50, "cover_focal_y", 50))
	got := Explain([]Row{only}, admin)
	if len(got) != 1 || len(got[0].Changes) != 1 {
		t.Fatalf("entries = %+v, want one change", got)
	}
	if c := got[0].Changes[0]; c.Field != "hero_cta" || string(c.From) != `"Ver kits prontos"` || string(c.To) != `"Monte o seu"` {
		t.Errorf("change = %+v", c)
	}
	focalOnly := row(2, 24, "storefronts", RowUpdate, data(t, "cover_focal_x", 10), data(t, "cover_focal_x", 50))
	if got := Explain([]Row{focalOnly}, admin); len(got) != 0 {
		t.Errorf("entries = %+v, want none: the focal point is not listed", got)
	}
}
