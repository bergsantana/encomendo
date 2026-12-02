package portal

// PresentationKey names a store page style ("Estilo da página"), such as
// "motos_sport". The empty key is Padrão, the layout every store has today:
// it is stored as no key and is never in the registry (ADR 0036). A key has
// the form of a TemplateKey, ^[a-z][a-z0-9_]{1,62}$.
type PresentationKey string

// String returns the key.
func (k PresentationKey) String() string { return string(k) }

// The launch styles of the Motos family (ADR 0036).
const (
	// MotosCruiser1 is "Custom".
	MotosCruiser1 PresentationKey = "motos_cruiser_1"
	// MotosCruiser2 is "Clássica", the heritage direction.
	MotosCruiser2 PresentationKey = "motos_cruiser_2"
	// MotosSport is "Esportiva".
	MotosSport PresentationKey = "motos_sport"
)

const msgPresentation = "Escolha um estilo do modelo em uso."

// Presentation is one store page style: a layout owned by code, never tenant
// content. It arranges the page and nothing else; prices, deposits and dates
// stay the backend's (ADR 0036). The web registry must list the same keys.
type Presentation struct {
	Key  PresentationKey
	Name string // pt-BR name the owner sees
	// Parents are the niches (template keys) the style belongs to. A store
	// can pick the style only while its template is one of them.
	Parents []TemplateKey
}

// Presentations returns the whole registry in display order. Every call
// returns a fresh slice, so a caller cannot change the registry.
func Presentations() []Presentation {
	motos := func() []TemplateKey { return []TemplateKey{"motos"} }
	return []Presentation{
		{Key: MotosCruiser1, Name: "Custom", Parents: motos()},
		{Key: MotosCruiser2, Name: "Clássica", Parents: motos()},
		{Key: MotosSport, Name: "Esportiva", Parents: motos()},
	}
}

// PresentationsOf returns the styles whose parents include parent, in
// display order. A niche with no family of its own gets an empty slice: it
// has only Padrão (ADR 0036).
func PresentationsOf(parent TemplateKey) []Presentation {
	var out []Presentation
	for _, p := range Presentations() {
		if p.Fits(parent) {
			out = append(out, p)
		}
	}
	return out
}

// LookupPresentation returns the style with key k, and whether the registry
// has it. The empty key (Padrão) and a retired key are not in the registry.
func LookupPresentation(k PresentationKey) (Presentation, bool) {
	for _, p := range Presentations() {
		if p.Key == k {
			return p, true
		}
	}
	return Presentation{}, false
}

// Fits reports whether t is one of the style's parent niches.
func (p Presentation) Fits(t TemplateKey) bool {
	for _, parent := range p.Parents {
		if parent == t {
			return true
		}
	}
	return false
}

// ParsePresentationKey returns s as a PresentationKey, or a ValidationError
// on "presentationKey" when s does not have the key form. It does not look
// in the registry: a retired key is well formed, and a stored one must
// survive a round trip (ADR 0036, reading is lenient). The empty string is
// Padrão and is accepted.
func ParsePresentationKey(s string) (PresentationKey, error) {
	if s != "" && !templateKeyPattern.MatchString(s) {
		return "", fieldError("presentationKey", msgPresentation)
	}
	return PresentationKey(s), nil
}
