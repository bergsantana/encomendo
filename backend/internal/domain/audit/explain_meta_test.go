package audit

import (
	"strings"
	"testing"
)

// "Conectar a Meta" in Atividade (ADR 0043): explained in pt-BR by the
// names the Dono picked, and never a token, a key id or a Meta id.
func TestExplain_MetaConnectionShowsNamesOnly(t *testing.T) {
	t.Parallel()
	before := data(t, "state", "choosing", "business_id", "4242",
		// What audit_row keeps out of the log.
		"token_ciphertext", "AAAA", "token_key_id", "k1")
	after := data(t, "state", "connected", "business_id", "4242", "page_id", "100200300", "page_name", "Alta RPM",
		"ad_account_id", "act_555", "ad_account_name", "Conta Alta RPM", "dataset_id", "777", "dataset_name", "Conjunto")
	rows := []Row{row(1, 10, "meta_connections", RowUpdate, before, after)}

	for _, reader := range []string{"owner", "admin"} {
		who := owner
		if reader == "admin" {
			who = admin
		}
		got := Explain(rows, who)
		if len(got) != 1 || got[0].Area != AreaSettings || got[0].Subject.Kind != SubjectSettings {
			t.Fatalf("%s entries = %+v", reader, got)
		}
		if f := strings.Join(fields(got[0]), " "); f != "meta_connections.state meta_connections.page_name meta_connections.ad_account_name meta_connections.dataset_name" {
			t.Errorf("%s reads %s", reader, f)
		}
		if c := got[0].Changes[0]; c.Label != "Meta" || string(c.From) != `"Escolhendo a página e a conta"` || string(c.To) != `"Conectada"` {
			t.Errorf("change = %+v", c)
		}
		for _, c := range got[0].Changes {
			for _, secret := range []string{"AAAA", "k1", "4242", "100200300", "act_555", "777"} {
				if strings.Contains(string(c.From)+string(c.To)+c.Label, secret) {
					t.Errorf("a change shows %q: %+v", secret, c)
				}
			}
		}
	}
}

// An ad in Atividade (ADR 0043, phase 2): its status and budget in pt-BR,
// under Anúncios, named by its own label, and never one of Meta's ids.
func TestExplain_AdShowsStatusAndBudget(t *testing.T) {
	t.Parallel()
	before := data(t, "id", "a1", "name", "Kit Natal", "status", "active", "daily_budget_cents", 2000, "currency", "BRL",
		"meta_ad_id", "238000123")
	after := data(t, "id", "a1", "name", "Kit Natal", "status", "paused", "daily_budget_cents", 3000, "currency", "BRL",
		"meta_ad_id", "238000123")
	got := Explain([]Row{row(1, 10, "ads", RowUpdate, before, after)}, owner)
	if len(got) != 1 || got[0].Area != AreaAds || got[0].Subject.Kind != SubjectAd || got[0].Subject.Label != "Kit Natal" {
		t.Fatalf("entries = %+v", got)
	}
	if f := strings.Join(fields(got[0]), " "); f != "ads.status ads.daily_budget_cents" {
		t.Errorf("fields = %s", f)
	}
	for _, c := range got[0].Changes {
		if strings.Contains(string(c.From)+string(c.To), "238000123") {
			t.Errorf("a change shows Meta's id: %+v", c)
		}
	}
	if c := got[0].Changes[0]; string(c.From) != `"Ativo"` || string(c.To) != `"Pausado"` {
		t.Errorf("status change = %+v", c)
	}
}
