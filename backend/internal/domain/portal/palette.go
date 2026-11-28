package portal

// Colour is the key of one of the ten brand colours a store can pick. The
// hex values live in the web design tokens; the backend never needs them
// (ADR 0033).
type Colour string

// The palette, in the order the builder shows it.
const (
	Grafite  Colour = "grafite"
	Azul     Colour = "azul"
	Verde    Colour = "verde"
	Vinho    Colour = "vinho"
	Laranja  Colour = "laranja"
	Petroleo Colour = "petroleo"
	Roxo     Colour = "roxo"
	Marrom   Colour = "marrom"
	Oliva    Colour = "oliva"
	Indigo   Colour = "indigo"
)

const msgColour = "Escolha uma das cores da lista."

// Colours returns the whole palette in display order.
func Colours() []Colour {
	return []Colour{Grafite, Azul, Verde, Vinho, Laranja, Petroleo, Roxo, Marrom, Oliva, Indigo}
}

// ParseColour returns the colour with key s, or a ValidationError on
// "colour" when s is not in the palette. It matches the key exactly: no
// trimming and no case folding.
func ParseColour(s string) (Colour, error) {
	for _, c := range Colours() {
		if string(c) == s {
			return c, nil
		}
	}
	return "", fieldError("colour", msgColour)
}
