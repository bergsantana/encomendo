package storefront_test

import (
	"reflect"
	"strings"
	"testing"
	"time"

	appcatalog "github.com/bergsantana/encomendo/backend/internal/app/catalog"
	apporder "github.com/bergsantana/encomendo/backend/internal/app/order"
	"github.com/bergsantana/encomendo/backend/internal/app/storefront"
	"github.com/bergsantana/encomendo/backend/internal/domain/portal"
	"github.com/bergsantana/encomendo/backend/internal/testkit"
)

// forbidden are the words no client-facing field or tag may hold
// (docs/architecture.md section 2, rule 7).
var forbidden = []string{"cost", "margin", "supplier", "alert", "expected", "safety", "assembly", "createdby", "history", "customer", "staff", "author", "note"}

// offences lists every field of typ, and of the types it holds, whose name
// or JSON tag holds a forbidden word.
func offences(path string, typ reflect.Type, seen map[reflect.Type]bool) []string {
	for typ.Kind() == reflect.Pointer || typ.Kind() == reflect.Slice || typ.Kind() == reflect.Array {
		typ = typ.Elem()
	}
	if typ.Kind() == reflect.Map {
		return offences(path, typ.Elem(), seen)
	}
	if typ.Kind() != reflect.Struct || seen[typ] || typ == reflect.TypeOf(time.Time{}) {
		return nil
	}
	seen[typ] = true
	var out []string
	for i := 0; i < typ.NumField(); i++ {
		f := typ.Field(i)
		here := path + "." + f.Name
		// The template's own word for the niche's "Montagem" or
		// "Instalação" is a label the store page shows, not the days.
		if typ != reflect.TypeOf(portal.Words{}) || f.Name != "Assembly" {
			name := strings.ToLower(f.Name + " " + f.Tag.Get("json"))
			for _, word := range forbidden {
				if strings.Contains(name, word) {
					out = append(out, here+" holds "+word)
				}
			}
		}
		out = append(out, offences(here, f.Type, seen)...)
	}
	return out
}

func TestViews_HaveNoInternalFields(t *testing.T) {
	t.Parallel()
	for name, v := range map[string]any{
		"PageView":          storefront.PageView{},
		"StoreCatalog":      appcatalog.StoreCatalog{},
		"StoreKit":          appcatalog.StoreKit{},
		"StoreQuoteView":    apporder.StoreQuoteView{},
		"PlacedView":        storefront.PlacedView{},
		"TrackingView":      storefront.TrackingView{},
		"HeadView":          storefront.HeadView{},
		"ClaimResult":       apporder.ClaimResult{},
		"ConfirmationFacts": storefront.ConfirmationFacts{},
		"OrderConfirmation": storefront.OrderConfirmation{},
		"PixView":           storefront.PixView{},
	} {
		for _, o := range offences(name, reflect.TypeOf(v), map[reflect.Type]bool{}) {
			t.Error(o)
		}
	}
}

// The walk itself must see a forbidden field at any depth, in a name or in
// a JSON tag, or the test above proves nothing.
func TestViews_WalkFindsForbiddenFields(t *testing.T) {
	t.Parallel()
	type inner struct{ SupplierName string }
	type outer struct {
		Items []*inner
		Note  string `json:"expectedDate"`
	}
	got := strings.Join(offences("outer", reflect.TypeOf(outer{}), map[reflect.Type]bool{}), "; ")
	for _, want := range []string{"outer.Note holds expected", "outer.Items.SupplierName holds supplier"} {
		if !strings.Contains(got, want) {
			t.Errorf("offences = %q, missing %q", got, want)
		}
	}
}

func TestBuildConfirmation_Text(t *testing.T) {
	t.Parallel()
	subject, body := storefront.BuildConfirmation(storefront.ConfirmationFacts{
		Store: "Alta RPM", Number: "P-0231",
		Lines: []apporder.StoreQuoteLine{
			{Kit: &apporder.StoreKitRef{Name: "Kit Scrambler"}, Items: []apporder.StoreQuoteItem{
				{Name: "Banco", Quantity: 1, Options: []string{"Cor: Preto", "Costura: Vermelha"}},
				{Name: "Pedaleira", Quantity: 2},
			}},
			{Items: []apporder.StoreQuoteItem{{Name: "Capa", Quantity: 1}}},
		},
		Total: testkit.BRL(t, 123456), Deposit: testkit.BRL(t, 37037),
		Pix:         &storefront.PixView{Kind: portal.PixCPF, Key: "52998224725", Receiver: "Ana Lima"},
		TrackingURL: "https://altarpm.encomendo.com.br/p/abc", ReadyBy: testkit.Date(t, "2026-12-10"),
	})
	if subject != "Pedido P-0231 na Alta RPM" {
		t.Errorf("subject = %q", subject)
	}
	want := `Recebemos seu pedido P-0231 na Alta RPM.

Kit Kit Scrambler
  - 1× Banco (Cor: Preto; Costura: Vermelha)
  - 2× Pedaleira
- 1× Capa

Total R$ 1.234,56
Sinal para confirmar R$ 370,37

Chave PIX (CPF): 52998224725
Nome: Ana Lima

Acompanhe seu pedido: https://altarpm.encomendo.com.br/p/abc

Pronto até 10/12/2026, se o sinal for pago hoje. A data é confirmada quando a loja recebe o sinal.
`
	if body != want {
		t.Errorf("body:\n%s\nwant:\n%s", body, want)
	}
}

func TestBuildConfirmation_NoPixNoReceiver(t *testing.T) {
	t.Parallel()
	_, body := storefront.BuildConfirmation(storefront.ConfirmationFacts{
		Store: "Alta RPM", Number: "P-0001", Total: testkit.BRL(t, 100), Deposit: testkit.BRL(t, 30),
		TrackingURL: "https://x/p/1",
	})
	for _, absent := range []string{"PIX", "Nome:", "Pronto até"} {
		if strings.Contains(body, absent) {
			t.Errorf("body holds %q:\n%s", absent, body)
		}
	}
}

// A store or item name with a line break must not start a new header or a
// new paragraph of the email.
func TestBuildConfirmation_OneLineNames(t *testing.T) {
	t.Parallel()
	subject, body := storefront.BuildConfirmation(storefront.ConfirmationFacts{
		Store: "Alta\r\nBcc: x@y.z", Number: "P-0001", Total: testkit.BRL(t, 100), Deposit: testkit.BRL(t, 30),
		Lines: []apporder.StoreQuoteLine{{Items: []apporder.StoreQuoteItem{{Name: "Banco\nPreto", Quantity: 1}}}},
	})
	if strings.ContainsAny(subject, "\r\n") {
		t.Errorf("subject has a line break: %q", subject)
	}
	if !strings.Contains(body, "- 1× Banco Preto\n") {
		t.Errorf("body = %s", body)
	}
}

func TestBuildConfirmation_HoldsNoInternalWord(t *testing.T) {
	t.Parallel()
	_, body := storefront.BuildConfirmation(storefront.ConfirmationFacts{
		Store: "Alta RPM", Number: "P-0231", Total: testkit.BRL(t, 100), Deposit: testkit.BRL(t, 30),
		TrackingURL: "https://x/p/1", ReadyBy: testkit.Date(t, "2026-12-10"),
	})
	for _, w := range []string{"fornecedor", "custo", "margem", "Pode atrasar", "Atrasada"} {
		if strings.Contains(strings.ToLower(body), strings.ToLower(w)) {
			t.Errorf("body holds %q", w)
		}
	}
}
