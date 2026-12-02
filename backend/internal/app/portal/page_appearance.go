package portal

import (
	"slices"
	"strings"

	"github.com/bergsantana/encomendo/backend/internal/domain/portal"
)

// pageHeader is the stored header as the page facts carry it: nil for
// today's header, and no links while the page is unpublished.
func pageHeader(h portal.Header, published bool) *PageHeader {
	if h.IsZero() {
		return nil
	}
	out := &PageHeader{Brand: h.Brand, Cart: h.Cart, CartLabel: h.CartLabel}
	if published {
		for _, l := range h.Links {
			out.Links = append(out.Links, PageLink{Label: l.Label, Target: l.Target})
		}
	}
	return out
}

// pageStrip is the stored strip as a published page carries it: nil when it
// is hidden or empty.
func pageStrip(s portal.Strip) *PageStrip {
	if !s.Visible || len(s.Items) == 0 {
		return nil
	}
	out := &PageStrip{Items: make([]PageStripItem, 0, len(s.Items))}
	for _, i := range s.Items {
		out.Items = append(out.Items, PageStripItem{Text: i.Text, Icon: i.Icon, Kind: i.Kind, Target: i.Target, URL: i.URL})
	}
	return out
}

// pageFooter is the stored footer as a published page carries it: only the
// parts that are on and have something to show, nil when the footer is off
// or nothing is left (ADR 0037, Footer). The pickup address comes from
// info and the WhatsApp number from the store's settings, so nothing is
// typed twice; hasPhoto says whether a footer photo is uploaded.
func pageFooter(f portal.Footer, info portal.Info, hasWhatsApp, hasPhoto bool) *PageFooter {
	if !f.Visible {
		return nil
	}
	out := &PageFooter{Brand: f.ShowBrand}
	if f.ShowAbout {
		out.About = f.About
	}
	if f.ShowContact {
		out.Contact = pageContact(f, info, hasWhatsApp)
	}
	if f.ShowSocial {
		for _, l := range f.Social {
			out.Social = append(out.Social, PageSocial{Network: l.Network, URL: l.URL})
		}
	}
	if f.ShowImage && hasPhoto {
		out.Image = &PageFooterImage{Mode: f.ImageMode, Focal: focalView(f.ImageFocal), Shade: f.ImageShade}
		if f.ImageMode == portal.FooterBanner {
			// The words belong to the banner: a background photo has no room for them.
			out.Image.Title, out.Image.Text = f.BannerTitle, f.BannerText
		}
	}
	if f.ShowHighlight && (f.HighlightTitle != "" || f.HighlightText != "") {
		out.Highlight = &PageFooterHighlight{Title: f.HighlightTitle, Text: f.HighlightText, Fineprint: f.HighlightNote}
	}
	if !out.Brand && out.About == "" && out.Contact == nil && len(out.Social) == 0 && out.Image == nil && out.Highlight == nil {
		return nil
	}
	return out
}

// pageContact is the footer's contact, nil when the store has no channel.
func pageContact(f portal.Footer, info portal.Info, hasWhatsApp bool) *PageContact {
	c := PageContact{Email: f.Email, Phone: f.Phone, WhatsApp: hasWhatsApp, Address: info.PickupAddress}
	if c == (PageContact{}) {
		return nil
	}
	return &c
}

// infoHasContent reports whether "Sobre a loja" would show anything, as
// infoHasContent in web/packages/storefront/src/appearance/targets.ts does.
func infoHasContent(i *portal.Info) bool {
	if i == nil {
		return false
	}
	for _, s := range []string{i.Description, i.Hours, i.PickupAddress} {
		if strings.TrimSpace(s) != "" {
			return true
		}
	}
	return len(i.Extra) > 0
}

// sectionAvailable reports whether a link to target would land on something
// of the page in facts, as targetAvailable in targets.ts: kits, build and
// tracking need their section on, about needs "Sobre a loja" to show
// something, footer needs a footer with something in it and fit needs a
// filter whose field still exists.
func sectionAvailable(target portal.CTATarget, facts PageFacts) bool {
	if facts.Sections == nil {
		return false
	}
	switch target {
	case portal.CTAKits:
		return facts.Sections.Kits
	case portal.CTABuild:
		return facts.Sections.Build
	case portal.CTATracking:
		return facts.Sections.Tracking
	case portal.CTAAbout:
		return infoHasContent(facts.Info)
	case portal.CTAFooter:
		return facts.Footer != nil
	case portal.CTAFit:
		return facts.Filter != nil
	}
	return false
}

// withAvailableTargets leaves out what would lead to a section the page
// does not show (ADR 0037, Section targets): the hero button, a header link,
// and a strip link or button, which becomes plain text with its words and
// icon. External links always stay. The cached facts can be up to 5 minutes
// old, so this runs on every read, after the cache, and never changes the
// cached copy in place: each changed part is a new value.
func withAvailableTargets(facts PageFacts) PageFacts {
	available := func(t portal.SectionTarget) bool { return sectionAvailable(portal.CTATarget(t), facts) }
	if h := facts.Hero; h != nil && h.CTA != "" && !sectionAvailable(h.CTA, facts) {
		hero := *h
		hero.CTA = ""
		facts.Hero = &hero
	}
	if h := facts.Header; h != nil && slices.ContainsFunc(h.Links, func(l PageLink) bool { return !available(l.Target) }) {
		header := *h
		header.Links = slices.DeleteFunc(slices.Clone(h.Links), func(l PageLink) bool { return !available(l.Target) })
		facts.Header = &header
	}
	if s := facts.Strip; s != nil {
		facts.Strip = stripWithAvailableTargets(s, available)
	}
	return facts
}

// stripWithAvailableTargets returns s, or a copy where each link or button
// whose section is off is plain text.
func stripWithAvailableTargets(s *PageStrip, available func(portal.SectionTarget) bool) *PageStrip {
	lost := func(i PageStripItem) bool { return i.Target != "" && !available(i.Target) }
	if !slices.ContainsFunc(s.Items, lost) {
		return s
	}
	out := &PageStrip{Items: slices.Clone(s.Items)}
	for n, i := range out.Items {
		if lost(i) {
			out.Items[n] = PageStripItem{Text: i.Text, Icon: i.Icon, Kind: portal.StripInfo}
		}
	}
	return out
}
