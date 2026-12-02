package portal

import (
	"strings"

	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// Limits of the hero, in characters (ADR 0036, The hero).
const (
	maxHeroTitle = 60
	maxHeroText  = 160
	maxHeroLabel = 30
	maxFocal     = 100
	maxHeroShade = 80
)

const (
	msgHeroTitleTooLong = "Use um título de até 60 caracteres."
	msgHeroTextTooLong  = "Use um texto de até 160 caracteres."
	msgHeroCTA          = "Escolha um destino da lista."
	msgHeroFocal        = "Escolha um ponto da foto de capa."
	msgHeroLabelTooLong = "Use um texto de até 30 caracteres."
	msgHeroShade        = "Escolha quanto escurecer a foto, de 0 a 80 %."
)

// CTATarget is where the hero button leads: a SectionTarget, or the store's
// fit question. The empty target means no button. The button reads the
// owner's Hero.Label, or the target's default words without one (ADR 0037,
// Banner, which replaces ADR 0036's fixed label).
type CTATarget string

// The targets of the hero button.
const (
	CTAKits     CTATarget = "kits"     // "Ver kits prontos"
	CTABuild    CTATarget = "build"    // "Monte o seu"
	CTAFit      CTATarget = "fit"      // the store's fit question
	CTATracking CTATarget = "tracking" // "Acompanhar pedido"
	CTAAbout    CTATarget = "about"    // "Conheça a loja"
	CTAFooter   CTATarget = "footer"   // "Fale com a loja"
)

// FocalPoint is the point of the cover photo that stays in view when the
// page crops it, in percent of each axis, 0 to 100.
type FocalPoint struct {
	X, Y int
}

// Hero is the "Capa" text over the cover photo. Its zero value means none:
// an empty Title shows the store name, an empty Text the store description,
// an empty CTA no button and an empty Label the target's default words. A nil
// Focal means the centre, a nil Shade the style's own darkening of the photo
// (0 to 80 percent of black otherwise), and Panel puts a solid area behind
// the text (ADR 0037, Banner).
type Hero struct {
	Title string
	Text  string
	CTA   CTATarget
	Focal *FocalPoint
	Label string
	Shade *int
	Panel bool
}

// NormalizeHero returns h trimmed and checked, or a ValidationError that
// lists every field that breaks a rule, named "hero.title" (one line, at
// most 60 characters), "hero.text" (one line, at most 160), "hero.cta" (empty
// or one of the CTATarget constants), "hero.focalPoint" (both axes 0 to
// 100), "hero.label" (one line, at most 30) and "hero.shade" (0 to 80).
// Empty title, text and label are fine: they mean the store's defaults.
// The result shares nothing with h.
func NormalizeHero(h Hero) (Hero, error) {
	out := h.copy()
	out.Title = strings.TrimSpace(h.Title)
	out.Text = strings.TrimSpace(h.Text)
	out.Label = strings.TrimSpace(h.Label)
	if err := shared.MergeValidation(
		checkLine("hero.title", out.Title, maxHeroTitle, msgHeroTitleTooLong),
		checkLine("hero.text", out.Text, maxHeroText, msgHeroTextTooLong),
		checkCTA(out.CTA),
		checkFocal("hero.focalPoint", out.Focal, msgHeroFocal),
		checkLine("hero.label", out.Label, maxHeroLabel, msgHeroLabelTooLong),
		checkPercent("hero.shade", out.Shade, 0, maxHeroShade, msgHeroShade),
	); err != nil {
		return Hero{}, err
	}
	return out, nil
}

func checkCTA(c CTATarget) error {
	switch c {
	case "", CTAFit:
		return nil
	}
	if SectionTarget(c).Valid() {
		return nil
	}
	return fieldError("hero.cta", msgHeroCTA)
}

// checkFocal accepts no focal point, or one with both axes 0 to 100.
func checkFocal(field string, f *FocalPoint, msg string) error {
	if f == nil {
		return nil
	}
	if f.X < 0 || f.X > maxFocal || f.Y < 0 || f.Y > maxFocal {
		return fieldError(field, msg)
	}
	return nil
}

// checkPercent accepts no value, or one from lowest to highest.
func checkPercent(field string, p *int, lowest, highest int, msg string) error {
	if p != nil && (*p < lowest || *p > highest) {
		return fieldError(field, msg)
	}
	return nil
}

// copy returns h with its own Focal and Shade, so a caller cannot reach the
// stored ones.
func (h Hero) copy() Hero {
	h.Focal = copyFocal(h.Focal)
	h.Shade = copyInt(h.Shade)
	return h
}

func copyFocal(f *FocalPoint) *FocalPoint {
	if f == nil {
		return nil
	}
	c := *f
	return &c
}

func copyInt(p *int) *int {
	if p == nil {
		return nil
	}
	c := *p
	return &c
}

// storedHeroIsNormal reports whether normalizing h changes nothing, which is
// what every saved Hero satisfies.
func storedHeroIsNormal(h Hero) bool {
	n, err := NormalizeHero(h)
	if err != nil {
		return false
	}
	// NormalizeHero copies the focal point and the shade and checks their
	// ranges, so only the texts can differ from a stored hero that is not in
	// normal form.
	return n.Title == h.Title && n.Text == h.Text && n.Label == h.Label
}
