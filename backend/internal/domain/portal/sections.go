package portal

// Section names a block of the store page.
type Section string

// The sections a store turns on and off.
const (
	SectionKits     Section = "kits"     // Kits prontos
	SectionBuild    Section = "build"    // Monte o seu
	SectionTracking Section = "tracking" // Acompanhar pedido
)

const msgSectionsNeedOne = "Deixe Kits prontos ou Monte o seu ligado."

// Sections says which blocks the store page shows.
type Sections struct {
	Kits     bool
	Build    bool
	Tracking bool
}

// Validate returns a ValidationError on "sections" unless Kits or Build is
// on: a page with neither has nothing to sell. Tracking may be off.
func (s Sections) Validate() error {
	if !s.Kits && !s.Build {
		return fieldError("sections", msgSectionsNeedOne)
	}
	return nil
}
