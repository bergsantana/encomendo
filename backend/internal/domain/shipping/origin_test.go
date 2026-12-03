package shipping

import (
	"strings"
	"testing"
)

func goodOrigin() OriginInput {
	return OriginInput{
		Name: "Alta RPM Motos", Document: "529.982.247-25", Phone: "(11) 91234-5678", Email: "dono@altarpm.com.br",
		PostalCode: "01310-100", Street: "Avenida Paulista", Number: "1000", Complement: "sala 2",
		District: "Bela Vista", City: "São Paulo", State: "SP",
	}
}

func TestNewOrigin_Valid(t *testing.T) {
	t.Parallel()

	o, err := NewOrigin(goodOrigin())
	if err != nil {
		t.Fatal(err)
	}
	if o.Document != "52998224725" || o.DocumentKind != DocumentCPF || o.Phone != "11912345678" || o.PostalCode != "01310100" || o.State != "SP" {
		t.Errorf("origin = %+v, want normalized digits", o)
	}
	in := goodOrigin()
	in.Document, in.Complement, in.State, in.Name = "11.222.333/0001-81", "", " sp ", "  Loja  "
	o, err = NewOrigin(in)
	if err != nil || o.DocumentKind != DocumentCNPJ || o.Complement != "" || o.State != "SP" || o.Name != "Loja" {
		t.Errorf("CNPJ origin = %+v, %v", o, err)
	}
	// A store opened since July 2026 may have an alphanumeric CNPJ (IN RFB
	// 2229/2024), typed in lower case or with its punctuation.
	in.Document = "12.abc.345/01de-35"
	o, err = NewOrigin(in)
	if err != nil || o.Document != "12ABC34501DE35" || o.DocumentKind != DocumentCNPJ {
		t.Errorf("alphanumeric CNPJ origin = %+v, %v", o, err)
	}
	in.Document = "12ABC34501DE3A"
	if _, err := NewOrigin(in); err == nil {
		t.Error("a letter in a check digit was accepted")
	}
}

func TestNewOrigin_Messages(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		mutate  func(*OriginInput)
		field   string
		message string
	}{
		{"name empty", func(i *OriginInput) { i.Name = " " }, "origin.name", "Informe o nome de quem envia."},
		{"name long", func(i *OriginInput) { i.Name = strings.Repeat("a", 101) }, "origin.name", "Use um nome de até 100 caracteres."},
		{"document wrong digit", func(i *OriginInput) { i.Document = "529.982.247-24" }, "origin.document", "Confira o CPF ou CNPJ."},
		{"document empty", func(i *OriginInput) { i.Document = "" }, "origin.document", "Confira o CPF ou CNPJ."},
		{"document 12 digits", func(i *OriginInput) { i.Document = "529982247250" }, "origin.document", "Confira o CPF ou CNPJ."},
		{"cnpj wrong digit", func(i *OriginInput) { i.Document = "11222333000182" }, "origin.document", "Confira o CPF ou CNPJ."},
		{"phone short", func(i *OriginInput) { i.Phone = "1234567" }, "origin.phone", "Confira o telefone: use DDD e 8 ou 9 dígitos."},
		{"phone long", func(i *OriginInput) { i.Phone = "119123456789" }, "origin.phone", "Confira o telefone: use DDD e 8 ou 9 dígitos."},
		{"email", func(i *OriginInput) { i.Email = "dono@loja" }, "origin.email", "Confira o e-mail."},
		{"email non ascii", func(i *OriginInput) { i.Email = "joão@loja.com" }, "origin.email", "Confira o e-mail."},
		{"cep short", func(i *OriginInput) { i.PostalCode = "0131010" }, "origin.postalCode", "Confira o CEP: use 8 dígitos."},
		{"street empty", func(i *OriginInput) { i.Street = "" }, "origin.street", "Informe a rua."},
		{"street long", func(i *OriginInput) { i.Street = strings.Repeat("a", 201) }, "origin.street", "Use uma rua de até 200 caracteres."},
		{"number empty", func(i *OriginInput) { i.Number = "" }, "origin.number", "Informe o número (ou S/N)."},
		{"number long", func(i *OriginInput) { i.Number = strings.Repeat("1", 21) }, "origin.number", "Use um número de até 20 caracteres."},
		{"complement long", func(i *OriginInput) { i.Complement = strings.Repeat("a", 101) }, "origin.complement", "Use um complemento de até 100 caracteres."},
		{"district empty", func(i *OriginInput) { i.District = "" }, "origin.district", "Informe o bairro."},
		{"district long", func(i *OriginInput) { i.District = strings.Repeat("a", 101) }, "origin.district", "Use um bairro de até 100 caracteres."},
		{"city empty", func(i *OriginInput) { i.City = "" }, "origin.city", "Informe a cidade."},
		{"city long", func(i *OriginInput) { i.City = strings.Repeat("a", 101) }, "origin.city", "Use uma cidade de até 100 caracteres."},
		{"state unknown", func(i *OriginInput) { i.State = "XX" }, "origin.state", "Escolha a UF."},
		{"state empty", func(i *OriginInput) { i.State = "" }, "origin.state", "Escolha a UF."},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			in := goodOrigin()
			tt.mutate(&in)
			_, err := NewOrigin(in)
			assertField(t, err, tt.field, tt.message)
		})
	}
}

func TestNewOrigin_ListsEveryBadField(t *testing.T) {
	t.Parallel()

	_, err := NewOrigin(OriginInput{})
	got := fieldMessages(t, err)
	if len(got) != 10 { // everything but the optional complement
		t.Errorf("%d fields reported, want 10: %v", len(got), got)
	}
}
