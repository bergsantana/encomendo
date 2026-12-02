package portal

import (
	"reflect"
	"strings"
	"testing"
	"unicode/utf8"
)

func repeat(s string, n int) string { return strings.Repeat(s, n) }

func TestNormalizeHero_Limits(t *testing.T) {
	t.Parallel()

	const (
		titleMsg = "Use um título de até 60 caracteres."
		textMsg  = "Use um texto de até 160 caracteres."
		lineMsg  = "Escreva em uma linha só, sem quebras de linha."
	)
	tests := []struct {
		name  string
		hero  Hero
		field string
		want  string // empty: valid
	}{
		{"title at 60", Hero{Title: repeat("é", 60)}, "hero.title", ""},
		{"title at 61", Hero{Title: repeat("é", 61)}, "hero.title", titleMsg},
		{"title at 61 after trim stays 60", Hero{Title: " " + repeat("é", 60) + " "}, "hero.title", ""},
		{"title with newline", Hero{Title: "a\nb"}, "hero.title", lineMsg},
		{"title with line separator", Hero{Title: "a b"}, "hero.title", lineMsg},
		{"title with tab", Hero{Title: "a\tb"}, "hero.title", lineMsg},
		{"title with bad UTF-8", Hero{Title: "a\xffb"}, "hero.title", lineMsg},
		{"empty title", Hero{Title: ""}, "hero.title", ""},
		{"blank title is empty", Hero{Title: "  "}, "hero.title", ""},
		{"text at 160", Hero{Text: repeat("ã", 160)}, "hero.text", ""},
		{"text at 161", Hero{Text: repeat("ã", 161)}, "hero.text", textMsg},
		{"text with newline", Hero{Text: "a\nb"}, "hero.text", lineMsg},
		{"text with paragraph separator", Hero{Text: "a b"}, "hero.text", lineMsg},
		{"empty text", Hero{Text: ""}, "hero.text", ""},
		{"no cta", Hero{CTA: ""}, "hero.cta", ""},
		{"cta kits", Hero{CTA: CTAKits}, "hero.cta", ""},
		{"cta build", Hero{CTA: CTABuild}, "hero.cta", ""},
		{"cta fit", Hero{CTA: CTAFit}, "hero.cta", ""},
		{"cta unknown", Hero{CTA: "shop"}, "hero.cta", "Escolha um destino da lista."},
		{"cta in capitals", Hero{CTA: "KITS"}, "hero.cta", "Escolha um destino da lista."},
		{"focal 0,0", Hero{Focal: &FocalPoint{0, 0}}, "hero.focalPoint", ""},
		{"focal 100,100", Hero{Focal: &FocalPoint{100, 100}}, "hero.focalPoint", ""},
		{"focal x -1", Hero{Focal: &FocalPoint{-1, 50}}, "hero.focalPoint", "Escolha um ponto da foto de capa."},
		{"focal x 101", Hero{Focal: &FocalPoint{101, 50}}, "hero.focalPoint", "Escolha um ponto da foto de capa."},
		{"focal y -1", Hero{Focal: &FocalPoint{50, -1}}, "hero.focalPoint", "Escolha um ponto da foto de capa."},
		{"focal y 101", Hero{Focal: &FocalPoint{50, 101}}, "hero.focalPoint", "Escolha um ponto da foto de capa."},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			_, err := NormalizeHero(tt.hero)
			if tt.want == "" {
				if err != nil {
					t.Fatalf("NormalizeHero = %v, want ok", err)
				}
				return
			}
			wantField(t, err, tt.field, tt.want)
		})
	}
}

func TestNormalizeHero_TrimsAndCopies(t *testing.T) {
	t.Parallel()

	focal := &FocalPoint{20, 80}
	got, err := NormalizeHero(Hero{Title: "  Peças para a sua moto \t", Text: "\n Entrega rápida ", CTA: CTAFit, Focal: focal})
	if err != nil {
		t.Fatal(err)
	}
	want := Hero{Title: "Peças para a sua moto", Text: "Entrega rápida", CTA: CTAFit, Focal: &FocalPoint{20, 80}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %+v, want %+v", got, want)
	}
	focal.X = 99
	if got.Focal.X != 20 {
		t.Error("the result shares its focal point with the input")
	}
	if zero, err := NormalizeHero(Hero{}); err != nil || !reflect.DeepEqual(zero, Hero{}) {
		t.Errorf("the zero hero = %+v, %v; want it back unchanged", zero, err)
	}
}

func TestNormalizeHero_ListsEveryBadField(t *testing.T) {
	t.Parallel()

	_, err := NormalizeHero(Hero{
		Title: repeat("a", 61), Text: "a\nb", CTA: "x", Focal: &FocalPoint{X: 200},
	})
	got := fieldsOf(t, err)
	for _, f := range []string{"hero.title", "hero.text", "hero.cta", "hero.focalPoint"} {
		if got[f] == "" {
			t.Errorf("no error on %s: %v", f, got)
		}
	}
	if len(got) != 4 {
		t.Errorf("fields = %v, want exactly the four", got)
	}
}

func FuzzNormalizeHero(f *testing.F) {
	f.Add("Título", "Texto", "kits", 10, 90)
	f.Add("  a\n", " ", "x", -1, 101)
	f.Add("\xff", repeat("é", 161), "", 0, 100)
	f.Fuzz(func(t *testing.T, title, text, cta string, x, y int) {
		h := Hero{Title: title, Text: text, CTA: CTATarget(cta), Focal: &FocalPoint{x, y}}
		n, err := NormalizeHero(h)
		if err != nil {
			return
		}
		// Whatever it accepts is already in normal form and within limits.
		again, err := NormalizeHero(n)
		if err != nil || !reflect.DeepEqual(again, n) {
			t.Fatalf("not idempotent: %+v -> %+v (%v)", n, again, err)
		}
		if utf8.RuneCountInString(n.Title) > 60 || utf8.RuneCountInString(n.Text) > 160 ||
			hasControl(n.Title) || hasControl(n.Text) || n.Title != strings.TrimSpace(n.Title) {
			t.Fatalf("accepted a bad hero: %+v", n)
		}
		if n.Focal == nil || n.Focal.X < 0 || n.Focal.X > 100 || n.Focal.Y < 0 || n.Focal.Y > 100 {
			t.Fatalf("accepted a bad focal point: %+v", n.Focal)
		}
	})
}
