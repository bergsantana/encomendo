package portal

// SectionTarget is a section of the store page a link leads to (ADR 0037,
// Section targets). The owner picks one from a list and never types an id or
// an anchor. Whether a target is available on the page (its section on) is
// decided when the page is read, not when the link is saved.
type SectionTarget string

// The section targets.
const (
	TargetKits     SectionTarget = "kits"     // Kits prontos
	TargetBuild    SectionTarget = "build"    // Monte o seu
	TargetTracking SectionTarget = "tracking" // Acompanhar pedido
	TargetAbout    SectionTarget = "about"    // Sobre a loja
	TargetFooter   SectionTarget = "footer"   // Rodapé
)

const msgTarget = "Escolha um destino da lista."

// Valid reports whether t is one of the five section targets. The empty
// target is not one.
func (t SectionTarget) Valid() bool {
	switch t {
	case TargetKits, TargetBuild, TargetTracking, TargetAbout, TargetFooter:
		return true
	}
	return false
}
