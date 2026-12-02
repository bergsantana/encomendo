package audit

import "testing"

// The appearance settings (ADR 0037) are documents and a storage key: an
// entry names what changed with words, and never shows a colour, a link, a
// phone or a key.
func TestExplain_StorefrontAppearance(t *testing.T) {
	t.Parallel()
	theme := map[string]any{"preset": "garagem", "colours": map[string]string{"ground": "#0B0B0C"}}
	other := map[string]any{"preset": "noite", "colours": map[string]string{"ground": "#12161C"}}
	footer := map[string]any{"visible": true, "phone": "11987654321", "email": "a@b.com"}
	key := "t/x/portal/footer/0193"
	update := row(1, 30, "storefronts", RowUpdate,
		data(t, "theme", nil, "header", map[string]any{"brand": "logo"}, "strip", map[string]any{"visible": true},
			"catalog_display", nil, "footer", footer, "footer_key", nil, "hero_label", nil, "hero_cta", "kits",
			"hero_shade", nil, "hero_panel", false),
		data(t, "theme", theme, "header", map[string]any{"brand": "name"}, "strip", nil,
			"catalog_display", map[string]any{"priority": "cash"}, "footer", footer, "footer_key", key, "hero_label", "Ver",
			"hero_cta", "about", "hero_shade", 40, "hero_panel", true))
	got := Explain([]Row{update}, owner)
	if len(got) != 1 {
		t.Fatalf("entries = %+v", got)
	}
	want := map[string][3]string{
		"theme":           {"Cores da loja", `"Automática"`, `"Personalizadas"`},
		"header":          {"Cabeçalho", `"Personalizado"`, `"Alterado"`},
		"strip":           {"Faixa", `"Personalizada"`, `"Sem faixa"`},
		"catalog_display": {"Exibição de preços", `"Padrão"`, `"Personalizada"`},
		"footer_key":      {"Foto do rodapé", `"Sem foto"`, `"Enviada"`},
		"hero_label":      {"Texto do botão da capa", `null`, `"Ver"`},
		"hero_cta":        {"Botão da capa", `"Ver kits prontos"`, `"Sobre a loja"`},
	}
	if len(got[0].Changes) != len(want) {
		t.Fatalf("changes = %v, want %d: an unchanged footer, the shade and the panel are not listed", fields(got[0]), len(want))
	}
	for _, c := range got[0].Changes {
		w, ok := want[c.Field]
		if !ok || c.Label != w[0] || string(c.From) != w[1] || string(c.To) != w[2] || c.Kind != KindText {
			t.Errorf("%s = %q %s -> %s, want %v", c.Field, c.Label, c.From, c.To, w)
		}
	}

	again := row(2, 31, "storefronts", RowUpdate, data(t, "theme", theme, "footer_key", key), data(t, "theme", other, "footer_key", "t/x/portal/footer/0194"))
	for _, c := range Explain([]Row{again}, owner)[0].Changes {
		if c.Field == "theme" && (string(c.From) != `"Personalizadas"` || string(c.To) != `"Alteradas"`) ||
			c.Field == "footer_key" && (string(c.From) != `"Enviada"` || string(c.To) != `"Trocada"`) {
			t.Errorf("%s = %s -> %s", c.Field, c.From, c.To)
		}
	}
	inserted := row(3, 32, "storefronts", RowInsert, nil, data(t, "footer", footer))
	if c := Explain([]Row{inserted}, owner)[0].Changes[0]; c.Field != "footer" || string(c.To) != `"Personalizado"` {
		t.Errorf("an inserted footer = %+v", c)
	}
}
