package portal

import (
	"strings"

	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// Limits of the hero, in characters (ADR 0036, The hero).
const (
	maxHeroTitle = 60
	maxHeroText  = 160
	maxFocal     = 100
)

const (
	msgHeroTitleTooLong = "Use um título de até 60 caracteres."
	msgHeroTextTooLong  = "Use um texto de até 160 caracteres."
	msgHeroCTA          = "Escolha um destino da lista."
	msgHeroFocal        = "Escolha um ponto da foto de capa."
)

// CTATarget is where the hero button leads. The label is fixed per target
// and the owner picks only the target (ADR 0036). The empty target means no
// button.
type CTATarget string

// The targets of the hero button.
const (
	CTAKits  CTATarget = "kits"  // "Ver kits prontos"
	CTABuild CTATarget = "build" // "Monte o seu"
	CTAFit   CTATarget = "fit"   // the store's fit question
)

// FocalPoint is the point of the cover photo that stays in view when the
// page crops it, in percent of each axis, 0 to 100.
type FocalPoint struct {
	X, Y int
}

// Hero is the "Capa" text over the cover photo. Its zero value means none:
// an empty Title shows the store name, an empty Text the store description
// and an empty CTA no button. A nil Focal means the centre.
type Hero struct {
	Title string
	Text  string
	CTA   CTATarget
	Focal *FocalPoint
}

// NormalizeHero returns h trimmed and checked, or a ValidationError that
// lists every field that breaks a rule, named "hero.title" (one line, at
// most 60 characters), "hero.text" (one line, at most 160), "hero.cta" (empty
// or one of CTAKits, CTABuild, CTAFit) and "hero.focalPoint" (both axes 0
// to 100). Empty title and text are fine: they mean the store's defaults.
// The result shares nothing with h.
func NormalizeHero(h Hero) (Hero, error) {
	out := h.copy()
	out.Title = strings.TrimSpace(h.Title)
	out.Text = strings.TrimSpace(h.Text)
	if err := shared.MergeValidation(
		checkLine("hero.title", out.Title, maxHeroTitle, msgHeroTitleTooLong),
		checkLine("hero.text", out.Text, maxHeroText, msgHeroTextTooLong),
		checkCTA(out.CTA),
		checkFocal(out.Focal),
	); err != nil {
		return Hero{}, err
	}
	return out, nil
}

func checkCTA(c CTATarget) error {
	switch c {
	case "", CTAKits, CTABuild, CTAFit:
		return nil
	}
	return fieldError("hero.cta", msgHeroCTA)
}

func checkFocal(f *FocalPoint) error {
	if f == nil {
		return nil
	}
	if f.X < 0 || f.X > maxFocal || f.Y < 0 || f.Y > maxFocal {
		return fieldError("hero.focalPoint", msgHeroFocal)
	}
	return nil
}

// copy returns h with its own Focal, so a caller cannot reach the stored one.
func (h Hero) copy() Hero {
	if h.Focal != nil {
		f := *h.Focal
		h.Focal = &f
	}
	return h
}

// storedHeroIsNormal reports whether normalizing h changes nothing, which is
// what every saved Hero satisfies.
func storedHeroIsNormal(h Hero) bool {
	n, err := NormalizeHero(h)
	if err != nil {
		return false
	}
	// NormalizeHero copies the focal point and checks its range, so only the text
	// and the target can differ from a stored hero that is not in normal form.
	return n.Title == h.Title && n.Text == h.Text && n.CTA == h.CTA
}
