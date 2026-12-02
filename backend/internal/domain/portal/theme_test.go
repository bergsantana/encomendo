package portal

import (
	"encoding/json"
	"errors"
	"math"
	"os"
	"slices"
	"testing"

	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// garagem is the "Garagem" preset of theme.ts, which passes every rule.
func garagem() ThemeColours {
	return ThemeColours{
		Ground: "#0B0B0C", Section: "#141416", Surface: "#1E1F22", Text: "#F5F5F5", Muted: "#B8BBC2",
		Accent: "#E53935", Button: "#D32F2F", ButtonText: "#FFFFFF", Link: "#FF8A80",
		Header: "#000000", HeaderText: "#FFFFFF", Footer: "#0B0B0C", FooterText: "#E6E6E6",
	}
}

// coloursFrom builds ThemeColours from a role-to-colour map, the shape of
// the API and of testdata/theme_contrast.json.
func coloursFrom(t *testing.T, m map[string]string) ThemeColours {
	t.Helper()
	var c ThemeColours
	for _, r := range themeRoles() {
		v, ok := m[r.name]
		if !ok {
			t.Fatalf("no colour for role %s", r.name)
		}
		*r.at(&c) = v
	}
	if len(m) != len(themeRoles()) {
		t.Fatalf("%d colours, want %d", len(m), len(themeRoles()))
	}
	return c
}

// TestContrast_SharedCases reads the cases the TypeScript side reads too
// (theme.test.ts), so the two implementations cannot drift apart.
func TestContrast_SharedCases(t *testing.T) {
	t.Parallel()
	raw, err := os.ReadFile("testdata/theme_contrast.json")
	if err != nil {
		t.Fatal(err)
	}
	var cases []struct {
		Name    string            `json:"name"`
		Colours map[string]string `json:"colours"`
		Failing []string          `json:"failing"`
	}
	if err := json.Unmarshal(raw, &cases); err != nil {
		t.Fatal(err)
	}
	if len(cases) == 0 {
		t.Fatal("no cases")
	}
	for _, c := range cases {
		t.Run(c.Name, func(t *testing.T) {
			t.Parallel()
			colours := coloursFrom(t, c.Colours)
			var got []string
			for _, issue := range contrastIssues(colours) {
				got = append(got, issue.fg+"/"+issue.bg)
			}
			if !slices.Equal(got, c.Failing) {
				t.Errorf("failing = %v, want %v", got, c.Failing)
			}
			_, err := NormalizeTheme(Theme{Preset: ThemeGaragem, Colours: colours})
			if (err == nil) != (len(c.Failing) == 0) {
				t.Errorf("NormalizeTheme = %v, want an error only when a pair fails", err)
			}
		})
	}
}

func TestContrast_WCAG(t *testing.T) {
	t.Parallel()
	tests := []struct {
		a, b string
		want float64
	}{
		{"#000000", "#FFFFFF", 21},
		{"#FFFFFF", "#000000", 21},
		{"#777777", "#777777", 1},
		{"#767676", "#FFFFFF", 4.54},
		{"#777777", "#FFFFFF", 4.48},
	}
	for _, tt := range tests {
		if got := contrast(tt.a, tt.b); math.Abs(got-tt.want) > 0.01 {
			t.Errorf("contrast(%s, %s) = %.3f, want %.2f", tt.a, tt.b, got, tt.want)
		}
	}
}

func TestFormatRatio_CutsNeverRoundsUp(t *testing.T) {
	t.Parallel()
	for in, want := range map[float64]string{4.49: "4,4:1", 4.5: "4,5:1", 3: "3,0:1", 21: "21,0:1", 1.06: "1,0:1"} {
		if got := formatRatio(in); got != want {
			t.Errorf("formatRatio(%v) = %q, want %q", in, got, want)
		}
	}
}

func TestContrastRules_OrderOfTheEditor(t *testing.T) {
	t.Parallel()
	var got []string
	for _, r := range contrastRules() {
		got = append(got, r.fg+"/"+r.bg)
	}
	want := []string{
		"text/ground", "text/section", "text/surface", "muted/ground", "muted/section", "muted/surface",
		"link/ground", "link/section", "link/surface", "buttonText/button", "headerText/header", "footerText/footer",
		"button/ground", "button/surface", "accent/ground", "accent/surface",
	}
	if !slices.Equal(got, want) {
		t.Errorf("rules = %v, want %v", got, want)
	}
}

func TestNormalizeTheme(t *testing.T) {
	t.Parallel()
	lower := garagem()
	lower.Ground, lower.Accent = "#0b0b0c", " #e53935 "
	tests := []struct {
		name   string
		theme  Theme
		fields map[string]string // nil: valid
	}{
		{name: "a preset as it is", theme: Theme{Preset: ThemeGaragem, Colours: garagem()}},
		{name: "lower case is accepted", theme: Theme{Preset: ThemeNoite, Colours: lower}},
		{name: "unknown preset", theme: Theme{Preset: "iron", Colours: garagem()},
			fields: map[string]string{"theme.preset": "Escolha uma combinação da lista."}},
		{name: "no preset", theme: Theme{Colours: garagem()},
			fields: map[string]string{"theme.preset": "Escolha uma combinação da lista."}},
		{name: "short hex is refused", theme: Theme{Preset: ThemeClaro, Colours: with(garagem(), "ground", "#000")},
			fields: map[string]string{"theme.colours.ground": "Use uma cor no formato #RRGGBB."}},
		{name: "a colour name", theme: Theme{Preset: ThemeClaro, Colours: with(garagem(), "link", "red")},
			fields: map[string]string{"theme.colours.link": "Use uma cor no formato #RRGGBB."}},
		{name: "a style injection", theme: Theme{Preset: ThemeClaro, Colours: with(garagem(), "text", "#FFF;x:y")},
			fields: map[string]string{"theme.colours.text": "Use uma cor no formato #RRGGBB."}},
		{name: "red on a red button", theme: Theme{Preset: ThemeGaragem, Colours: with(garagem(), "buttonText", "#E53935")},
			fields: map[string]string{"theme.colours.buttonText": "Texto dos botões sobre Fundo dos botões: 1,1:1 (mínimo 4,5:1)."}},
		{name: "a button lost in the ground", theme: Theme{Preset: ThemeGaragem, Colours: with(garagem(), "button", "#151515")},
			fields: map[string]string{"theme.colours.button": "Fundo dos botões sobre Fundo da loja: 1,0:1 (mínimo 3,0:1)."}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			got, err := NormalizeTheme(tt.theme)
			if tt.fields == nil {
				if err != nil {
					t.Fatalf("NormalizeTheme = %v", err)
				}
				for _, r := range themeRoles() {
					if v := *r.at(&got.Colours); !hexPattern.MatchString(v) {
						t.Errorf("%s = %q, not upper-case #RRGGBB", r.name, v)
					}
				}
				return
			}
			for field, msg := range tt.fields {
				if got := messagesOn(t, err, field); !slices.Contains(got, msg) {
					t.Errorf("%s = %q, want %q among them", field, got, msg)
				}
			}
		})
	}
}

func TestNormalizeTheme_EveryFailingPairIsNamed(t *testing.T) {
	t.Parallel()
	c := garagem()
	c.Section = "#FFFFFF"
	_, err := NormalizeTheme(Theme{Preset: ThemeGaragem, Colours: c})
	var ve []string
	for field, msg := range fieldsOf(t, err) {
		ve = append(ve, field+" "+msg)
	}
	// fieldsOf keeps one message per field; the three pairs on the section
	// fail on three different foregrounds.
	if len(ve) != 3 {
		t.Errorf("errors = %v, want text, muted and link on the section", ve)
	}
	wantField(t, err, "theme.colours.text", "Texto principal sobre Fundo das seções: 1,0:1 (mínimo 4,5:1).")
}

func TestStoredThemeIsNormal(t *testing.T) {
	t.Parallel()
	if !storedThemeIsNormal(Theme{}) || !storedThemeIsNormal(Theme{Preset: ThemeGaragem, Colours: garagem()}) {
		t.Error("Automática and a valid theme must be normal")
	}
	if storedThemeIsNormal(Theme{Preset: ThemeGaragem, Colours: with(garagem(), "ground", "#0b0b0c")}) {
		t.Error("a lower-case colour is not normal form")
	}
}

func TestThemePreset_Valid(t *testing.T) {
	t.Parallel()
	for _, p := range []ThemePreset{ThemeClaro, ThemeAreia, ThemeOceano, ThemeNoite, ThemeGaragem} {
		if !p.Valid() {
			t.Errorf("%s is not valid", p)
		}
	}
	if ThemePreset("").Valid() || ThemePreset("Claro").Valid() {
		t.Error("an empty or capitalised preset is valid")
	}
}

// messagesOn returns every message err has on field.
func messagesOn(t *testing.T, err error, field string) []string {
	t.Helper()
	var ve *shared.ValidationError
	if !errors.As(err, &ve) {
		t.Fatalf("error = %v, want a *shared.ValidationError", err)
	}
	var out []string
	for _, f := range ve.Fields {
		if f.Field == field {
			out = append(out, f.Message)
		}
	}
	return out
}

// with returns c with role set to v.
func with(c ThemeColours, role, v string) ThemeColours {
	*roleNamed(role).at(&c) = v
	return c
}
