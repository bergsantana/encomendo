package ads

// Kind is what an ad asks the person who sees it to do (ADR 0043).
type Kind string

// The three kinds. The strings are stored and sent in the API.
const (
	// KindTraffic sends people to the store page ("Visitar a página").
	KindTraffic Kind = "traffic"
	// KindWhatsApp opens a WhatsApp conversation ("Conversar no WhatsApp").
	KindWhatsApp Kind = "whatsapp"
	// KindLeadForm shows a Meta form whose contacts become Interessados
	// ("Formulário").
	KindLeadForm Kind = "lead_form"
)

// ParseKind returns the Kind written as s, or ErrInvalidKind. It accepts the
// exact stored strings only: no trimming and no case folding.
func ParseKind(s string) (Kind, error) {
	switch k := Kind(s); k {
	case KindTraffic, KindWhatsApp, KindLeadForm:
		return k, nil
	}
	return "", ErrInvalidKind
}

// String returns the stored string.
func (k Kind) String() string { return string(k) }

// Valid reports whether k is one of the three kinds.
func (k Kind) Valid() bool {
	_, err := ParseKind(string(k))
	return err == nil
}
