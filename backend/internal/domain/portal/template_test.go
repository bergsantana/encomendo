package portal

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

// The four seed documents of migration 0020 (step 7.5 keeps them equal).
func TestParseTemplate_Seeds(t *testing.T) {
	t.Parallel()

	tests := []struct {
		file, name string
		words      Words
		field      string
		workflow   string
	}{
		{"generico", "Genérico", Words{Item: "item", Items: "Itens", Assembly: "Montagem"}, "", "encomenda_montagem"},
		{"motos", "Motos", Words{Item: "peça", Items: "Peças", Assembly: "Montagem", Fits: "Moto", FitsQuestion: "Qual a sua moto?"}, "Moto", "encomenda_montagem"},
		{"solar", "Energia solar", Words{Item: "módulo", Items: "Módulos", Assembly: "Instalação", Fits: "Telhado", FitsQuestion: "Qual o seu telhado?"}, "Telhado", "orcamento_primeiro"},
		{"moveis", "Móveis planejados", Words{Item: "módulo", Items: "Módulos", Assembly: "Montagem", Fits: "Ambiente", FitsQuestion: "Qual o ambiente?"}, "Ambiente", "orcamento_primeiro"},
	}
	for _, tt := range tests {
		t.Run(tt.file, func(t *testing.T) {
			t.Parallel()

			data, err := os.ReadFile(filepath.Join("testdata", tt.file+".json"))
			if err != nil {
				t.Fatal(err)
			}
			got, err := ParseTemplate(tt.file, tt.name, data)
			if err != nil {
				t.Fatalf("ParseTemplate: %v", err)
			}
			if got.Key != TemplateKey(tt.file) || got.Name != tt.name {
				t.Errorf("key, name = %q, %q", got.Key, got.Name)
			}
			if got.Words != tt.words {
				t.Errorf("words = %+v, want %+v", got.Words, tt.words)
			}
			if got.SuggestedWorkflow != tt.workflow {
				t.Errorf("suggested workflow = %q, want %q", got.SuggestedWorkflow, tt.workflow)
			}
			if len(got.Categories) == 0 {
				t.Error("no categories")
			}
			if tt.field == "" {
				if got.Field != nil {
					t.Errorf("field = %+v, want none", got.Field)
				}
				return
			}
			if got.Field == nil || got.Field.Name != tt.field || len(got.Field.Values) == 0 {
				t.Errorf("field = %+v, want %s with values", got.Field, tt.field)
			}
		})
	}
}

func TestGenericWords_MatchTheGenericSeed(t *testing.T) {
	t.Parallel()

	data, err := os.ReadFile(filepath.Join("testdata", "generico.json"))
	if err != nil {
		t.Fatal(err)
	}
	tpl, err := ParseTemplate(string(GenericKey), "Genérico", data)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(tpl.Words, GenericWords()) {
		t.Errorf("seed words %+v differ from GenericWords %+v", tpl.Words, GenericWords())
	}
}

func TestParseTemplate_Refuses(t *testing.T) {
	t.Parallel()

	const words = `"words":{"item":"peça","items":"Peças","assembly":"Montagem","fits":"Moto","fits_question":"Qual a sua moto?"}`
	const field = `"field":{"name":"Moto","values":["CG 160","CB 300F"]}`
	doc := func(parts ...string) string { return "{" + strings.Join(parts, ",") + "}" }
	names := func(n int) string {
		out := make([]string, n)
		for i := range out {
			out[i] = fmt.Sprintf("%q", fmt.Sprintf("Nome %d", i))
		}
		return "[" + strings.Join(out, ",") + "]"
	}
	const wf = `"suggested_workflow":"encomenda_montagem"`
	tests := []struct {
		name, key, tplName, data string
	}{
		{"bad key", "Motos", "Motos", doc(words, `"categories":[]`, field, wf)},
		{"empty name", "motos", "", doc(words, `"categories":[]`, field, wf)},
		{"untrimmed name", "motos", " Motos", doc(words, `"categories":[]`, field, wf)},
		{"long name", "motos", strings.Repeat("a", 61), doc(words, `"categories":[]`, field, wf)},
		{"not json", "motos", "Motos", `{`},
		{"unknown key", "motos", "Motos", doc(words, `"categories":[]`, field, wf, `"extra":1`)},
		{"empty item word", "motos", "Motos", doc(`"words":{"item":"","items":"Peças","assembly":"Montagem","fits":"Moto","fits_question":"Qual?"}`, `"categories":[]`, field, wf)},
		{"long word", "motos", "Motos", doc(`"words":{"item":"`+strings.Repeat("a", 31)+`","items":"Peças","assembly":"Montagem","fits":"Moto","fits_question":"Qual?"}`, `"categories":[]`, field, wf)},
		{"fits without field", "motos", "Motos", doc(words, `"categories":[]`, `"field":null`, wf)},
		{"field without fits", "motos", "Motos", doc(`"words":{"item":"peça","items":"Peças","assembly":"Montagem","fits":null,"fits_question":null}`, `"categories":[]`, field, wf)},
		{"fits without question", "motos", "Motos", doc(`"words":{"item":"peça","items":"Peças","assembly":"Montagem","fits":"Moto","fits_question":null}`, `"categories":[]`, field, wf)},
		{"field named other than fits", "motos", "Motos", doc(words, `"categories":[]`, `"field":{"name":"Modelo","values":["a"]}`, wf)},
		{"empty fits", "motos", "Motos", doc(`"words":{"item":"peça","items":"Peças","assembly":"Montagem","fits":" ","fits_question":"Qual?"}`, `"categories":[]`, `"field":{"name":" ","values":[]}`, wf)},
		{"long question", "motos", "Motos", doc(`"words":{"item":"peça","items":"Peças","assembly":"Montagem","fits":"Moto","fits_question":"`+strings.Repeat("a", 81)+`"}`, `"categories":[]`, field, wf)},
		{"31 categories", "motos", "Motos", doc(words, `"categories":`+names(31), field, wf)},
		{"30 categories repeat", "motos", "Motos", doc(words, `"categories":["Motor","motor"]`, field, wf)},
		{"empty category", "motos", "Motos", doc(words, `"categories":[""]`, field, wf)},
		{"101 values", "motos", "Motos", doc(words, `"categories":[]`, `"field":{"name":"Moto","values":`+names(101)+`}`, wf)},
		{"values repeat", "motos", "Motos", doc(words, `"categories":[]`, `"field":{"name":"Moto","values":["CG 160","cg 160"]}`, wf)},
		{"no workflow", "motos", "Motos", doc(words, `"categories":[]`, field)},
		{"bad workflow", "motos", "Motos", doc(words, `"categories":[]`, field, `"suggested_workflow":"Encomenda Montagem"`)},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			_, err := ParseTemplate(tt.key, tt.tplName, []byte(tt.data))
			if !errors.Is(err, ErrInvalidTemplate) {
				t.Errorf("err = %v, want ErrInvalidTemplate", err)
			}
		})
	}
}

func TestParseTemplate_AcceptsTheLimits(t *testing.T) {
	t.Parallel()

	names := func(n int) string {
		out := make([]string, n)
		for i := range out {
			out[i] = fmt.Sprintf("%q", fmt.Sprintf("Nome %d", i))
		}
		return "[" + strings.Join(out, ",") + "]"
	}
	data := `{"words":{"item":"a","items":"B","assembly":"C","fits":"Moto","fits_question":"Qual?"},` +
		`"categories":` + names(30) + `,"field":{"name":"Moto","values":` + names(100) + `},"suggested_workflow":"pronta_entrega"}`
	got, err := ParseTemplate("motos", "Motos", []byte(data))
	if err != nil {
		t.Fatalf("ParseTemplate: %v", err)
	}
	if len(got.Categories) != 30 || len(got.Field.Values) != 100 {
		t.Errorf("got %d categories and %d values", len(got.Categories), len(got.Field.Values))
	}
}

func TestParseTemplateKey(t *testing.T) {
	t.Parallel()

	for _, ok := range []string{"generico", "motos", "ab", "a1_b2", "solar"} {
		if k, err := ParseTemplateKey(ok); err != nil || k.String() != ok {
			t.Errorf("ParseTemplateKey(%q) = %q, %v", ok, k, err)
		}
	}
	for _, bad := range []string{"", "a", "1ab", "Motos", "a-b", " ab", strings.Repeat("a", 64)} {
		if _, err := ParseTemplateKey(bad); !errors.Is(err, ErrInvalidTemplate) {
			t.Errorf("ParseTemplateKey(%q) err = %v, want ErrInvalidTemplate", bad, err)
		}
	}
}
