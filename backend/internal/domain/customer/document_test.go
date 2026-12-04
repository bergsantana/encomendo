package customer_test

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/bergsantana/encomendo/backend/internal/domain/customer"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

func TestParseDocument(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name, kind, value  string
		wantKind           customer.DocumentKind
		wantChars          string
		wantField, wantMsg string
	}{
		{"cpf with punctuation", "cpf", "529.982.247-25", customer.DocumentCPF, "52998224725", "", ""},
		{"cpf digits", "cpf", " 52998224725 ", customer.DocumentCPF, "52998224725", "", ""},
		{"cnpj", "cnpj", "11.222.333/0001-81", customer.DocumentCNPJ, "11222333000181", "", ""},
		{"alphanumeric cnpj, lower case", "cnpj", "12.abc.345/01de-35", customer.DocumentCNPJ, "12ABC34501DE35", "", ""},
		{"nothing", "", "", "", "", "contact.document", "Informe o CPF ou o CNPJ."},
		{"kind without value", "cpf", "  ", "", "", "contact.document.value", "Informe o CPF ou o CNPJ."},
		{"value without kind", "", "52998224725", "", "", "contact.document.kind", "Escolha CPF ou CNPJ."},
		{"unknown kind", "rg", "123", "", "", "contact.document.kind", "Escolha CPF ou CNPJ."},
		{"cpf check digit", "cpf", "52998224726", "", "", "contact.document.value", "Confira o CPF."},
		{"cpf repeated", "cpf", "111.111.111-11", "", "", "contact.document.value", "Confira o CPF."},
		{"cnpj given as cpf", "cpf", "11222333000181", "", "", "contact.document.value", "Confira o CPF."},
		{"cpf given as cnpj", "cnpj", "52998224725", "", "", "contact.document.value", "Confira o CNPJ."},
		{"cnpj check digit", "cnpj", "11222333000182", "", "", "contact.document.value", "Confira o CNPJ."},
		{"letters in a cpf", "cpf", "529A8224725", "", "", "contact.document.value", "Confira o CPF."},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			d, err := customer.ParseDocument("contact.document", tt.kind, tt.value)
			if tt.wantField != "" {
				var ve *shared.ValidationError
				if !errors.As(err, &ve) || len(ve.Fields) != 1 || ve.Fields[0].Field != tt.wantField || ve.Fields[0].Message != tt.wantMsg {
					t.Fatalf("err = %v (%+v), want %s: %s", err, ve, tt.wantField, tt.wantMsg)
				}
				if !d.IsZero() {
					t.Errorf("a refused document is not zero")
				}
				return
			}
			if err != nil || d.Kind() != tt.wantKind || d.Reveal() != tt.wantChars {
				t.Fatalf("ParseDocument = %s %q, %v; want %s %q", d.Kind(), d.Reveal(), err, tt.wantKind, tt.wantChars)
			}
		})
	}
}

func TestDocument_Masked(t *testing.T) {
	t.Parallel()
	cpf, _ := customer.ParseDocument("document", "cpf", "12345678909")
	cnpj, _ := customer.ParseDocument("document", "cnpj", "12ABC34501DE35")
	if got := cpf.Masked(); got != "***.456.789-**" {
		t.Errorf("cpf masked = %q", got)
	}
	if got := cnpj.Masked(); got != "**.ABC.345/01DE-**" {
		t.Errorf("cnpj masked = %q", got)
	}
	if got := (customer.Document{}).Masked(); got != "" {
		t.Errorf("none masked = %q", got)
	}
}

// Personal data never reaches a log line or a JSON body by accident.
func TestDocument_NeverPrintsItself(t *testing.T) {
	t.Parallel()
	d, _ := customer.ParseDocument("document", "cpf", "52998224725")
	b, _ := json.Marshal(struct{ D customer.Document }{d})
	text, _ := d.MarshalText()
	for _, s := range []string{fmt.Sprint(d), fmt.Sprintf("%v %+v %#v %s %q %d", d, d, d, d, d, d), d.String(), d.GoString(), string(b), string(text)} {
		if strings.Contains(s, "52998224725") || strings.Contains(s, "529") {
			t.Errorf("the document leaked: %s", s)
		}
	}
}

func TestRestoreDocument(t *testing.T) {
	t.Parallel()
	d, err := customer.RestoreDocument(customer.DocumentCNPJ, "12ABC34501DE35")
	if err != nil || d.Reveal() != "12ABC34501DE35" {
		t.Fatalf("RestoreDocument = %q, %v", d.Reveal(), err)
	}
	for _, bad := range []struct {
		kind  customer.DocumentKind
		chars string
	}{{customer.DocumentCPF, "529.982.247-25"}, {customer.DocumentCPF, "52998224726"}, {"rg", "1"}, {customer.DocumentCNPJ, "12abc34501de35"}} {
		if _, err := customer.RestoreDocument(bad.kind, bad.chars); !errors.Is(err, customer.ErrInvalidCustomer) {
			t.Errorf("RestoreDocument(%s, %q) err = %v, want ErrInvalidCustomer", bad.kind, bad.chars, err)
		}
	}
}

func TestDocument_Equal(t *testing.T) {
	t.Parallel()
	a, _ := customer.ParseDocument("document", "cpf", "529.982.247-25")
	b, _ := customer.ParseDocument("document", "cpf", "52998224725")
	c, _ := customer.ParseDocument("document", "cnpj", "11222333000181")
	if !a.Equal(b) || a.Equal(c) || a.Equal(customer.Document{}) {
		t.Error("Equal compares kind and characters")
	}
}

func FuzzParseDocument(f *testing.F) {
	for _, seed := range [][2]string{{"cpf", "529.982.247-25"}, {"cnpj", "12.ABC.345/01DE-35"}, {"cnpj", "11222333000181"}, {"cpf", ""}, {"x", "1"}} {
		f.Add(seed[0], seed[1])
	}
	f.Fuzz(func(t *testing.T, kind, value string) {
		d, err := customer.ParseDocument("document", kind, value)
		if err != nil {
			if !errors.Is(err, shared.ErrInvalid) {
				t.Fatalf("a refusal is not a ValidationError: %v", err)
			}
			return
		}
		back, err := customer.RestoreDocument(d.Kind(), d.Reveal())
		if err != nil || !back.Equal(d) {
			t.Fatalf("a parsed document does not restore: %v", err)
		}
		if m := d.Masked(); m == "" || strings.Contains(m, d.Reveal()) {
			t.Fatalf("masked %q of a %s", m, d.Kind())
		}
	})
}
