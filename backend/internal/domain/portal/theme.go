package portal

import (
	"math"
	"regexp"
	"strconv"
	"strings"

	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// ThemePreset is the ready-made combination a theme started from ("Cores da
// loja", ADR 0037). The web app holds each preset's colours; the server
// stores the thirteen colours themselves, so a change to a preset never
// repaints a store, and knows only the keys. A web test reads the constants
// below with the pattern ThemePreset = "…", so keep each on its own line.
type ThemePreset string

// The presets, in the order the editor shows them.
const (
	ThemeClaro   ThemePreset = "claro"
	ThemeAreia   ThemePreset = "areia"
	ThemeOceano  ThemePreset = "oceano"
	ThemeNoite   ThemePreset = "noite"
	ThemeGaragem ThemePreset = "garagem"
)

// Valid reports whether p is one of the preset keys.
func (p ThemePreset) Valid() bool {
	switch p {
	case ThemeClaro, ThemeAreia, ThemeOceano, ThemeNoite, ThemeGaragem:
		return true
	}
	return false
}

// ThemeColours are the thirteen colour roles of a store page, each
// "#RRGGBB" in upper case once normalized. The role names in the API and in
// the error fields are the lower camel case of the field names ("buttonText").
type ThemeColours struct {
	Ground, Section, Surface string
	Text, Muted, Accent      string
	Button, ButtonText, Link string
	Header, HeaderText       string
	Footer, FooterText       string
}

// Theme is "Cores da loja": the preset it started from and the colours. The
// zero Theme is "Automática", the style's own colours and the "Cor da loja"
// swatch; a stored theme always has a preset.
type Theme struct {
	Preset  ThemePreset
	Colours ThemeColours
}

// IsZero reports whether t is "Automática".
func (t Theme) IsZero() bool { return t == Theme{} }

// themeRole is one colour role: its API name, its pt-BR name in the editor,
// and where it lives in ThemeColours.
type themeRole struct {
	name  string
	label string
	at    func(*ThemeColours) *string
}

// themeRoles are the roles in the editor's order, with the names of
// themeRoles in web/packages/storefront/src/appearance/theme.ts.
func themeRoles() []themeRole {
	return []themeRole{
		{"ground", "Fundo da loja", func(c *ThemeColours) *string { return &c.Ground }},
		{"section", "Fundo das seções", func(c *ThemeColours) *string { return &c.Section }},
		{"surface", "Produtos e formulários", func(c *ThemeColours) *string { return &c.Surface }},
		{"text", "Texto principal", func(c *ThemeColours) *string { return &c.Text }},
		{"muted", "Texto secundário", func(c *ThemeColours) *string { return &c.Muted }},
		{"accent", "Destaque", func(c *ThemeColours) *string { return &c.Accent }},
		{"button", "Fundo dos botões", func(c *ThemeColours) *string { return &c.Button }},
		{"buttonText", "Texto dos botões", func(c *ThemeColours) *string { return &c.ButtonText }},
		{"link", "Ícones e links", func(c *ThemeColours) *string { return &c.Link }},
		{"header", "Fundo do cabeçalho", func(c *ThemeColours) *string { return &c.Header }},
		{"headerText", "Textos e ícones do cabeçalho", func(c *ThemeColours) *string { return &c.HeaderText }},
		{"footer", "Fundo do rodapé", func(c *ThemeColours) *string { return &c.Footer }},
		{"footerText", "Textos do rodapé", func(c *ThemeColours) *string { return &c.FooterText }},
	}
}

func roleNamed(name string) themeRole {
	for _, r := range themeRoles() {
		if r.name == name {
			return r
		}
	}
	return themeRole{name: name, label: name, at: func(*ThemeColours) *string { return new(string) }}
}

// contrastRule is a pair a theme must keep apart: fg on bg, at least min.
type contrastRule struct {
	fg, bg string
	min    float64
}

// Minimum contrast ratios (WCAG 2.1 AA): normal text, and controls, rules
// and large text.
const (
	minTextContrast    = 4.5
	minControlContrast = 3
)

// contrastRules are ADR 0037's pairs in the order the editor reports them.
// Keep them equal to contrastRules in
// web/packages/storefront/src/appearance/theme.ts.
func contrastRules() []contrastRule {
	var out []contrastRule
	for _, fg := range []string{"text", "muted", "link"} {
		for _, bg := range []string{"ground", "section", "surface"} {
			out = append(out, contrastRule{fg, bg, minTextContrast})
		}
	}
	out = append(out,
		contrastRule{"buttonText", "button", minTextContrast},
		contrastRule{"headerText", "header", minTextContrast},
		contrastRule{"footerText", "footer", minTextContrast},
	)
	for _, fg := range []string{"button", "accent"} {
		for _, bg := range []string{"ground", "surface"} {
			out = append(out, contrastRule{fg, bg, minControlContrast})
		}
	}
	return out
}

// contrastIssue is a rule a set of colours breaks, with the ratio it has.
type contrastIssue struct {
	contrastRule
	ratio float64
}

// message is the pt-BR sentence of the issue, as the editor words it:
// "Texto principal sobre Fundo da loja: 3,2:1 (mínimo 4,5:1)."
func (i contrastIssue) message() string {
	return roleNamed(i.fg).label + " sobre " + roleNamed(i.bg).label + ": " +
		formatRatio(i.ratio) + " (mínimo " + formatRatio(i.min) + ")."
}

// contrastIssues lists every rule c breaks, in rule order. Every colour of c
// must already be "#RRGGBB".
func contrastIssues(c ThemeColours) []contrastIssue {
	var out []contrastIssue
	for _, r := range contrastRules() {
		ratio := contrast(*roleNamed(r.fg).at(&c), *roleNamed(r.bg).at(&c))
		if ratio < r.min {
			out = append(out, contrastIssue{contrastRule: r, ratio: ratio})
		}
	}
	return out
}

// formatRatio writes a ratio as "4,5:1". The ratio is cut to one decimal,
// never rounded up, so 4,49 never reads as passing.
func formatRatio(ratio float64) string {
	cut := math.Floor(ratio*10) / 10
	return strings.Replace(strconv.FormatFloat(cut, 'f', 1, 64), ".", ",", 1) + ":1"
}

// contrast is the WCAG contrast ratio of two "#RRGGBB" colours, 1 to 21,
// whatever their order.
func contrast(a, b string) float64 {
	la, lb := luminance(a), luminance(b)
	return (max(la, lb) + 0.05) / (min(la, lb) + 0.05)
}

// luminance is the WCAG relative luminance of a "#RRGGBB" colour, 0 to 1.
func luminance(hex string) float64 {
	return 0.2126*channel(hex[1:3]) + 0.7152*channel(hex[3:5]) + 0.0722*channel(hex[5:7])
}

func channel(pair string) float64 {
	n, err := strconv.ParseUint(pair, 16, 8)
	if err != nil {
		return 0 // unreachable: callers pass only colours hexPattern accepted
	}
	v := float64(n) / 255
	if v <= 0.04045 {
		return v / 12.92
	}
	return math.Pow((v+0.055)/1.055, 2.4)
}

var hexPattern = regexp.MustCompile(`^#[0-9A-F]{6}$`)

const (
	msgThemePreset = "Escolha uma combinação da lista."
	msgThemeColour = "Use uma cor no formato #RRGGBB."
)

// NormalizeTheme returns t with every colour in upper case, or a
// ValidationError that lists every field that breaks a rule:
// "theme.preset" (one of the ThemePreset keys), "theme.colours.{role}" for
// a colour that is not "#RRGGBB" in either case ("#rgb" is refused), and,
// once every colour is one, "theme.colours.{fg}" for each contrast pair
// below its minimum, with the pair and the ratio in the message (ADR 0037).
// The zero Theme is not a theme: the caller clears instead.
func NormalizeTheme(t Theme) (Theme, error) {
	out := Theme{Preset: t.Preset}
	var errs []error
	if !t.Preset.Valid() {
		errs = append(errs, fieldError("theme.preset", msgThemePreset))
	}
	colours := t.Colours
	for _, r := range themeRoles() {
		at := r.at(&out.Colours)
		*at = strings.ToUpper(strings.TrimSpace(*r.at(&colours)))
		if !hexPattern.MatchString(*at) {
			errs = append(errs, fieldError("theme.colours."+r.name, msgThemeColour))
		}
	}
	if len(errs) == 0 {
		for _, issue := range contrastIssues(out.Colours) {
			errs = append(errs, fieldError("theme.colours."+issue.fg, issue.message()))
		}
	}
	if err := shared.MergeValidation(errs...); err != nil {
		return Theme{}, err
	}
	return out, nil
}

// storedThemeIsNormal reports whether t is "Automática" or a theme that
// normalizing leaves as it is.
func storedThemeIsNormal(t Theme) bool {
	if t.IsZero() {
		return true
	}
	n, err := NormalizeTheme(t)
	return err == nil && n == t
}
