package audit

import (
	"strings"
	"testing"
)

// The client's CPF or CNPJ (ADR 0042) is never shown in Atividade, not even
// masked: the entry says it was given or changed, for every role.
func TestExplain_ClientDocumentIsNeverShown(t *testing.T) {
	t.Parallel()
	before := data(t, "name", "Ana", "document_kind", "cpf", "document_set_at", "2026-12-01T10:00:00Z")
	after := data(t, "name", "Ana", "document_kind", "cnpj", "document_set_at", "2026-12-04T10:00:00Z")
	inserted := data(t, "number", 231, "currency", "BRL", "document_kind", "cpf")
	for _, reader := range []Viewer{owner, admin} {
		got := Explain([]Row{
			row(1, 10, "customers", RowUpdate, before, after),
			row(2, 11, "orders", RowInsert, nil, inserted),
		}, reader)
		saw := map[string]string{}
		for _, e := range got {
			for _, c := range e.Changes {
				text := string(c.From) + string(c.To)
				if strings.Contains(text, "cpf") || strings.Contains(text, "cnpj") || strings.Contains(text, "2026-12") {
					t.Errorf("a change shows the document: %+v", c)
				}
				if c.Field == "document_set_at" || c.Field == "document_kind" {
					saw[string(e.Subject.Kind)] = string(c.To)
				}
			}
		}
		if len(saw) != 2 {
			t.Errorf("document changes = %v, want one for the customer and one for the order", saw)
		}
		for subject, to := range saw {
			if want := map[string]string{"customer": `"alterado"`, "order": `"informado"`}[subject]; to != want && want != "" {
				t.Errorf("%s document = %s, want %s", subject, to, want)
			}
		}
	}
}
