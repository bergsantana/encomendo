package portal

import (
	"strings"

	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// HeaderBrand is what the header shows of the store: logo and name, only
// the logo (the name when there is no logo) or only the name.
type HeaderBrand string

// The brand choices. HeaderLogoName is today's header.
const (
	HeaderLogoName HeaderBrand = "logo_name"
	HeaderLogo     HeaderBrand = "logo"
	HeaderName     HeaderBrand = "name"
)

// CartDisplay is how the header shows the cart. CartNone keeps it out of
// the header, as today: the cart bar stays either way.
type CartDisplay string

// The cart displays.
const (
	CartNone     CartDisplay = ""
	CartIcon     CartDisplay = "icon"
	CartIconText CartDisplay = "icon_text"
	CartText     CartDisplay = "text"
)

// Limits of the header (ADR 0037, Header).
const (
	maxHeaderLinks  = 3
	maxLinkLabel    = 24
	maxCartLabel    = 20
	defaultCartWord = "Carrinho"
)

const (
	msgHeaderBrand   = "Escolha o que mostrar no cabeçalho."
	msgHeaderLinks   = "Use até 3 links."
	msgLinkLabel     = "Informe o texto do link."
	msgLinkLabelLong = "Use um texto de até 24 caracteres."
	msgHeaderCart    = "Escolha como mostrar o carrinho."
	msgCartLabelLong = "Use um texto de até 20 caracteres."
)

// The fields of a header's ValidationError.
const (
	fieldHeaderBrand     = "header.brand"
	fieldHeaderLinks     = "header.links"
	fieldHeaderCart      = "header.cart"
	fieldHeaderCartLabel = "header.cartLabel"
)

// HeaderLink is one link of the header: its words and the section it leads
// to.
type HeaderLink struct {
	Label  string
	Target SectionTarget
}

// Header is "Cabeçalho". The zero Header is today's header (logo and name,
// no links, no cart); a stored header always has a Brand and a CartLabel.
type Header struct {
	Brand     HeaderBrand
	Links     []HeaderLink
	Cart      CartDisplay
	CartLabel string
}

// IsZero reports whether h is today's header, which is stored as none.
func (h Header) IsZero() bool {
	return h.Brand == "" && len(h.Links) == 0 && h.Cart == CartNone && h.CartLabel == ""
}

// copy returns h with its own Links.
func (h Header) copy() Header {
	h.Links = cloneOrNil(h.Links)
	return h
}

// NormalizeHeader returns h trimmed and checked, or a ValidationError that
// lists every field that breaks a rule: "header.brand" (empty is
// HeaderLogoName), "header.links" (at most 3), "header.links[i].label" (one
// line, 1 to 24 characters), "header.links[i].target" (a SectionTarget),
// "header.cart" and "header.cartLabel" (one line, at most 20; empty is
// "Carrinho"). The result shares nothing with h.
func NormalizeHeader(h Header) (Header, error) {
	out := Header{Brand: h.Brand, Cart: h.Cart, CartLabel: strings.TrimSpace(h.CartLabel)}
	if out.Brand == "" {
		out.Brand = HeaderLogoName
	}
	if out.CartLabel == "" {
		out.CartLabel = defaultCartWord
	}
	errs := []error{
		checkBrand(out.Brand), checkCart(out.Cart),
		checkLine(fieldHeaderCartLabel, out.CartLabel, maxCartLabel, msgCartLabelLong),
	}
	if len(h.Links) > maxHeaderLinks {
		errs = append(errs, fieldError(fieldHeaderLinks, msgHeaderLinks))
	}
	for i, l := range h.Links {
		link := HeaderLink{Label: strings.TrimSpace(l.Label), Target: l.Target}
		errs = append(errs, checkLink(at(fieldHeaderLinks, i), link))
		out.Links = append(out.Links, link)
	}
	if err := shared.MergeValidation(errs...); err != nil {
		return Header{}, err
	}
	return out, nil
}

func checkBrand(b HeaderBrand) error {
	switch b {
	case HeaderLogoName, HeaderLogo, HeaderName:
		return nil
	}
	return fieldError(fieldHeaderBrand, msgHeaderBrand)
}

func checkCart(c CartDisplay) error {
	switch c {
	case CartNone, CartIcon, CartIconText, CartText:
		return nil
	}
	return fieldError(fieldHeaderCart, msgHeaderCart)
}

func checkLink(path string, l HeaderLink) error {
	var errs []error
	if l.Label == "" {
		errs = append(errs, fieldError(path+".label", msgLinkLabel))
	} else {
		errs = append(errs, checkLine(path+".label", l.Label, maxLinkLabel, msgLinkLabelLong))
	}
	if !l.Target.Valid() {
		errs = append(errs, fieldError(path+".target", msgTarget))
	}
	return shared.MergeValidation(errs...)
}

// storedHeaderIsNormal reports whether h is today's header or a header that
// normalizing leaves as it is.
func storedHeaderIsNormal(h Header) bool {
	if h.IsZero() {
		return true
	}
	n, err := NormalizeHeader(h)
	if err != nil || len(n.Links) != len(h.Links) {
		return false
	}
	for i := range n.Links {
		if n.Links[i] != h.Links[i] {
			return false
		}
	}
	return n.Brand == h.Brand && n.Cart == h.Cart && n.CartLabel == h.CartLabel
}

// cloneOrNil returns a copy of s, nil when s is empty, so a stored value and
// its copies compare alike.
func cloneOrNil[T any](s []T) []T {
	if len(s) == 0 {
		return nil
	}
	return append([]T(nil), s...)
}
