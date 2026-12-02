package portal

import (
	"slices"
	"testing"
)

func TestPresentations_RegistryInvariants(t *testing.T) {
	t.Parallel()

	seen := map[PresentationKey]bool{}
	namesOf := map[TemplateKey]map[string]bool{}
	for _, p := range Presentations() {
		if _, err := ParsePresentationKey(string(p.Key)); err != nil || p.Key == "" {
			t.Errorf("key %q is not a well-formed style key", p.Key)
		}
		if seen[p.Key] {
			t.Errorf("key %q appears twice", p.Key)
		}
		seen[p.Key] = true
		if p.Name == "" {
			t.Errorf("%s has no name", p.Key)
		}
		if len(p.Parents) == 0 {
			t.Errorf("%s has no parent niche", p.Key)
		}
		for _, parent := range p.Parents {
			if _, err := ParseTemplateKey(string(parent)); err != nil {
				t.Errorf("%s: parent %q is not a template key", p.Key, parent)
			}
			if namesOf[parent] == nil {
				namesOf[parent] = map[string]bool{}
			}
			if namesOf[parent][p.Name] {
				t.Errorf("name %q repeats under %s", p.Name, parent)
			}
			namesOf[parent][p.Name] = true
		}
	}
}

func TestPresentations_ReturnsAFreshRegistry(t *testing.T) {
	t.Parallel()

	first := Presentations()
	first[0].Name = "changed"
	first[0].Parents[0] = "solar"
	first[1] = Presentation{}

	if got := Presentations(); got[0].Name == "changed" || got[0].Parents[0] != "motos" || got[1].Key == "" {
		t.Errorf("a caller changed the registry: %+v", got)
	}
}

func TestLookupPresentation(t *testing.T) {
	t.Parallel()

	tests := []struct {
		key  PresentationKey
		name string
		ok   bool
	}{
		{"motos_cruiser_1", "Custom", true},
		{"motos_cruiser_2", "Clássica", true},
		{"motos_sport", "Esportiva", true},
		{"", "", false}, // Padrão is no key
		{"motos_retired", "", false},
		{"Motos_Sport", "", false},
	}
	for _, tt := range tests {
		p, ok := LookupPresentation(tt.key)
		if ok != tt.ok || p.Name != tt.name {
			t.Errorf("LookupPresentation(%q) = %q, %v; want %q, %v", tt.key, p.Name, ok, tt.name, tt.ok)
		}
		if ok && p.Key != tt.key {
			t.Errorf("LookupPresentation(%q) returned key %q", tt.key, p.Key)
		}
	}
}

func TestPresentation_Fits(t *testing.T) {
	t.Parallel()

	sport, _ := LookupPresentation(MotosSport)
	for tpl, want := range map[TemplateKey]bool{GenericKey: false, "motos": true, "solar": false, "moveis": false, "": false} {
		if got := sport.Fits(tpl); got != want {
			t.Errorf("motos_sport.Fits(%q) = %v, want %v", tpl, got, want)
		}
	}
}

func TestPresentationsOf(t *testing.T) {
	t.Parallel()

	got := PresentationsOf("motos")
	var keys []PresentationKey
	for _, p := range got {
		keys = append(keys, p.Key)
	}
	if want := []PresentationKey{MotosCruiser1, MotosCruiser2, MotosSport}; !slices.Equal(keys, want) {
		t.Errorf("PresentationsOf(motos) = %v, want %v in display order", keys, want)
	}
	for _, tpl := range []TemplateKey{GenericKey, "solar", "moveis"} {
		if got := PresentationsOf(tpl); len(got) != 0 {
			t.Errorf("PresentationsOf(%q) = %v, want none: it has only Padrão", tpl, got)
		}
	}
}

func TestParsePresentationKey(t *testing.T) {
	t.Parallel()

	tests := []struct {
		in string
		ok bool
	}{
		{"", true},
		{"motos_sport", true},
		{"retired_style_2", true},
		{"ab", true},
		{"a", false},
		{"Motos", false},
		{"1abc", false},
		{"_abc", false},
		{"a-b", false},
		{"motos sport", false},
		{"motos_sport\n", false},
		{"a" + repeat("b", 62), true},
		{"a" + repeat("b", 63), false},
	}
	for _, tt := range tests {
		k, err := ParsePresentationKey(tt.in)
		if (err == nil) != tt.ok {
			t.Errorf("ParsePresentationKey(%q) err = %v, want ok=%v", tt.in, err, tt.ok)
			continue
		}
		if err != nil {
			wantField(t, err, "presentationKey", "Escolha um estilo do modelo em uso.")
		} else if string(k) != tt.in {
			t.Errorf("ParsePresentationKey(%q) = %q", tt.in, k)
		}
	}
}
