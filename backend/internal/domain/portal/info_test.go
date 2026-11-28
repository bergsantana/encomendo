package portal

import (
	"strings"
	"testing"
)

func TestInfo_Limits(t *testing.T) {
	t.Parallel()

	rep := func(n int) string { return strings.Repeat("ç", n) }
	extra := func(n int) []InfoField {
		out := make([]InfoField, n)
		for i := range out {
			out[i] = InfoField{Title: "Título", Text: "Texto"}
		}
		return out
	}
	tests := []struct {
		name    string
		in      Info
		field   string // "" when valid
		message string
	}{
		{name: "empty", in: Info{}},
		{name: "everything at its limit", in: Info{
			Description: rep(160), Hours: rep(120), PickupAddress: rep(200),
			Extra: []InfoField{{Title: rep(30), Text: rep(300)}, {Title: "b", Text: "b"}, {Title: "c", Text: "c"}, {Title: "d", Text: "d"}, {Title: "e", Text: "e"}},
		}},
		{name: "description over", in: Info{Description: rep(161)}, field: "info.description", message: "Use até 160 caracteres."},
		{name: "hours over", in: Info{Hours: rep(121)}, field: "info.hours", message: "Use até 120 caracteres."},
		{name: "address over", in: Info{PickupAddress: rep(201)}, field: "info.pickupAddress", message: "Use um endereço de até 200 caracteres."},
		{name: "description with a line break", in: Info{Description: "a\nb"}, field: "info.description", message: "Escreva em uma linha só, sem quebras de linha."},
		{name: "hours with a tab", in: Info{Hours: "a\tb"}, field: "info.hours", message: "Escreva em uma linha só, sem quebras de linha."},
		{name: "six extras", in: Info{Extra: extra(6)}, field: "info.extra", message: "Use até 5 informações."},
		{name: "title missing", in: Info{Extra: []InfoField{{Title: "  ", Text: "x"}}}, field: "info.extra[0].title", message: "Informe o título."},
		{name: "title over", in: Info{Extra: []InfoField{{Title: rep(31), Text: "x"}}}, field: "info.extra[0].title", message: "Use um título de até 30 caracteres."},
		{name: "title with a line break", in: Info{Extra: []InfoField{{Title: "a\nb", Text: "x"}}}, field: "info.extra[0].title", message: "Escreva em uma linha só, sem quebras de linha."},
		{name: "text missing", in: Info{Extra: []InfoField{{Title: "t", Text: ""}}}, field: "info.extra[0].text", message: "Informe o texto."},
		{name: "text over", in: Info{Extra: []InfoField{{Title: "t", Text: "ok"}, {Title: "t", Text: rep(301)}}}, field: "info.extra[1].text", message: "Use um texto de até 300 caracteres."},
		{name: "text with a control character", in: Info{Extra: []InfoField{{Title: "t", Text: "a\x00b"}}}, field: "info.extra[0].text", message: "Use só texto, sem caracteres de controle."},
		{name: "text with invalid utf-8", in: Info{Extra: []InfoField{{Title: "t", Text: "a\xffb"}}}, field: "info.extra[0].text", message: "Use só texto, sem caracteres de controle."},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			_, err := NormalizeInfo(tt.in)
			if tt.field == "" {
				if err != nil {
					t.Fatalf("NormalizeInfo: %v", err)
				}
				return
			}
			wantField(t, err, tt.field, tt.message)
		})
	}
}

func TestInfo_TrimsAndKeepsTextLineBreaks(t *testing.T) {
	t.Parallel()

	in := Info{
		Description: "  Peças sob encomenda  ", Hours: " Seg a sex ", PickupAddress: "\tRua A, 1 ",
		Extra: []InfoField{{Title: " Frete ", Text: " Linha 1\r\nLinha 2 "}},
	}
	got, err := NormalizeInfo(in)
	if err != nil {
		t.Fatalf("NormalizeInfo: %v", err)
	}
	want := Info{
		Description: "Peças sob encomenda", Hours: "Seg a sex", PickupAddress: "Rua A, 1",
		Extra: []InfoField{{Title: "Frete", Text: "Linha 1\nLinha 2"}},
	}
	if got.Description != want.Description || got.Hours != want.Hours || got.PickupAddress != want.PickupAddress ||
		len(got.Extra) != 1 || got.Extra[0] != want.Extra[0] {
		t.Errorf("got %+v, want %+v", got, want)
	}
	if in.Extra[0].Title != " Frete " {
		t.Error("NormalizeInfo changed its input")
	}
}

func TestInfo_ListsEveryBadField(t *testing.T) {
	t.Parallel()

	_, err := NormalizeInfo(Info{Description: strings.Repeat("a", 161), Hours: strings.Repeat("a", 121), Extra: []InfoField{{}}})
	got := fieldsOf(t, err)
	for _, f := range []string{"info.description", "info.hours", "info.extra[0].title", "info.extra[0].text"} {
		if got[f] == "" {
			t.Errorf("no error on %s: %v", f, got)
		}
	}
}
