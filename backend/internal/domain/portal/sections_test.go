package portal

import "testing"

func TestSections_OneOfKitsOrBuild(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		in   Sections
		ok   bool
	}{
		{"all on", Sections{true, true, true}, true},
		{"kits only", Sections{Kits: true}, true},
		{"build only", Sections{Build: true}, true},
		{"kits and build, no tracking", Sections{Kits: true, Build: true}, true},
		{"tracking only", Sections{Tracking: true}, false},
		{"all off", Sections{}, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			err := tt.in.Validate()
			if tt.ok {
				if err != nil {
					t.Fatalf("Validate: %v", err)
				}
				return
			}
			wantField(t, err, "sections", "Deixe Kits prontos ou Monte o seu ligado.")
		})
	}
}

func TestColour_ParseEveryKeyOfThePalette(t *testing.T) {
	t.Parallel()

	if got := len(Colours()); got != 10 {
		t.Fatalf("palette has %d colours, want 10", got)
	}
	for _, c := range Colours() {
		got, err := ParseColour(string(c))
		if err != nil || got != c {
			t.Errorf("ParseColour(%q) = %q, %v", c, got, err)
		}
	}
	for _, bad := range []string{"", "Azul", " azul", "vermelho", "#112233"} {
		_, err := ParseColour(bad)
		wantField(t, err, "colour", "Escolha uma das cores da lista.")
	}
}
