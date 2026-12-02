package portal

import (
	"strings"

	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// StripIcon is an icon of the strip, from a fixed list the web app draws with
// Tabler icons. A web test reads the constants below with the pattern
// StripIcon = "…" and keeps them equal to stripIcons in targets.ts, so keep
// each on its own line.
type StripIcon string

// The strip icons.
const (
	StripVideo    StripIcon = "video"
	StripHeadset  StripIcon = "headset"
	StripUsers    StripIcon = "users"
	StripCalendar StripIcon = "calendar"
	StripTruck    StripIcon = "truck"
	StripShield   StripIcon = "shield"
	StripTool     StripIcon = "tool"
	StripClock    StripIcon = "clock"
	StripStar     StripIcon = "star"
	StripWhatsApp StripIcon = "whatsapp"
	StripPackage  StripIcon = "package"
	StripHeart    StripIcon = "heart"
)

// Valid reports whether i is one of the icons. The empty icon (none) is not.
func (i StripIcon) Valid() bool {
	switch i {
	case StripVideo, StripHeadset, StripUsers, StripCalendar, StripTruck, StripShield,
		StripTool, StripClock, StripStar, StripWhatsApp, StripPackage, StripHeart:
		return true
	}
	return false
}

// StripKind says whether a strip item is plain text or leads somewhere.
type StripKind string

// The kinds of strip item.
const (
	StripInfo   StripKind = "info"   // plain text, never styled as a link
	StripLink   StripKind = "link"   // an underlined link
	StripButton StripKind = "button" // a secondary button
)

// Limits of the strip (ADR 0037, Strip).
const (
	maxStripItems = 4
	maxStripText  = 40
)

const (
	msgStripItems     = "Use até 4 itens."
	msgStripText      = "Informe o texto do item."
	msgStripTextLong  = "Use um texto de até 40 caracteres."
	msgStripIcon      = "Escolha um ícone da lista."
	msgStripKind      = "Escolha o tipo do item."
	msgStripInfoLeads = "Um item só de texto não leva a nenhum lugar."
	msgStripNoDest    = "Escolha para onde o item leva."
	msgStripBothDest  = "Escolha uma seção ou um endereço, não os dois."
	fieldStripItems   = "strip.items"
)

// StripItem is one item of the strip. An info item has neither Target nor
// URL; a link or a button has exactly one: a section of the page or an
// external https address.
type StripItem struct {
	Text   string
	Icon   StripIcon // empty is no icon
	Kind   StripKind
	Target SectionTarget
	URL    string
}

// Strip is "Faixa abaixo do banner": up to four items, and a switch that
// hides them without losing them. The zero Strip is no strip.
type Strip struct {
	Visible bool
	Items   []StripItem
}

// IsZero reports whether s is no strip.
func (s Strip) IsZero() bool { return !s.Visible && len(s.Items) == 0 }

func (s Strip) copy() Strip {
	s.Items = cloneOrNil(s.Items)
	return s
}

// NormalizeStrip returns s trimmed and checked, or a ValidationError that
// lists every field that breaks a rule: "strip.items" (at most 4) and, per
// item, "strip.items[i].text" (one line, 1 to 40 characters), ".icon"
// (empty or a StripIcon), ".kind", ".target" (a SectionTarget; none on an
// info item; a link or a button needs a target or a url) and ".url"
// (ParseExternalURL; never together with a target). The result shares
// nothing with s.
func NormalizeStrip(s Strip) (Strip, error) {
	out := Strip{Visible: s.Visible}
	var errs []error
	if len(s.Items) > maxStripItems {
		errs = append(errs, fieldError(fieldStripItems, msgStripItems))
	}
	for i, item := range s.Items {
		clean, err := normalizeStripItem(at(fieldStripItems, i), item)
		errs = append(errs, err)
		out.Items = append(out.Items, clean)
	}
	if err := shared.MergeValidation(errs...); err != nil {
		return Strip{}, err
	}
	return out, nil
}

func normalizeStripItem(path string, item StripItem) (StripItem, error) {
	out := StripItem{Text: strings.TrimSpace(item.Text), Icon: item.Icon, Kind: item.Kind, Target: item.Target}
	errs := []error{checkStripText(path+".text", out.Text)}
	if out.Icon != "" && !out.Icon.Valid() {
		errs = append(errs, fieldError(path+".icon", msgStripIcon))
	}
	if out.Target != "" && !out.Target.Valid() {
		errs = append(errs, fieldError(path+".target", msgTarget))
	}
	raw := strings.TrimSpace(item.URL)
	switch out.Kind {
	case StripInfo:
		if out.Target != "" || raw != "" {
			errs = append(errs, fieldError(path+".target", msgStripInfoLeads))
		}
	case StripLink, StripButton:
		url, err := stripDestination(path, out.Target, raw)
		out.URL = url
		errs = append(errs, err)
	default:
		errs = append(errs, fieldError(path+".kind", msgStripKind))
	}
	return out, shared.MergeValidation(errs...)
}

// stripDestination checks the one destination of a link or a button and
// returns its URL, "" for a section.
func stripDestination(path string, target SectionTarget, raw string) (string, error) {
	switch {
	case target == "" && raw == "":
		return "", fieldError(path+".target", msgStripNoDest)
	case target != "" && raw != "":
		return "", fieldError(path+".url", msgStripBothDest)
	case raw == "":
		return "", nil
	}
	return ParseExternalURL(path+".url", raw, "")
}

func checkStripText(field, s string) error {
	if s == "" {
		return fieldError(field, msgStripText)
	}
	return checkLine(field, s, maxStripText, msgStripTextLong)
}

// storedStripIsNormal reports whether s is no strip or a strip that
// normalizing leaves as it is.
func storedStripIsNormal(s Strip) bool {
	if s.IsZero() {
		return true
	}
	n, err := NormalizeStrip(s)
	if err != nil || n.Visible != s.Visible || len(n.Items) != len(s.Items) {
		return false
	}
	for i := range n.Items {
		if n.Items[i] != s.Items[i] {
			return false
		}
	}
	return true
}
