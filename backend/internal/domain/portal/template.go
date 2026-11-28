package portal

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"unicode/utf8"
)

// Limits of a template document.
const (
	maxTemplateCategories = 30
	maxTemplateValues     = 100
	maxTemplateName       = 60
	maxTemplateWord       = 30
	maxTemplateText       = 80 // a category or field value, as long as a catalog label
)

// Words are the niche words the store page and the admin show instead of
// hard-coded ones (root CLAUDE.md, Language): "peça"/"Peças", "Montagem",
// "Moto".
type Words struct {
	Item     string // singular, lower case: "peça"
	Items    string // plural, as a title: "Peças"
	Assembly string // "Montagem" or "Instalação"
	// Fits is the name of the "Serve em" field ("Moto"), "" when the template
	// has none.
	Fits string
	// FitsQuestion is the first step of the store page ("Qual a sua moto?"),
	// "" exactly when Fits is.
	FitsQuestion string
}

// GenericWords returns the words of the Genérico template, the fallback
// when a store has no template row.
func GenericWords() Words {
	return Words{Item: "item", Items: "Itens", Assembly: "Montagem"}
}

// TemplateField is the "Serve em" field a template creates in the catalog,
// with its ordered values.
type TemplateField struct {
	Name   string
	Values []string
}

// Template is a niche template: global, read-only data a store picks to set
// its words and to seed categories and a field (ADR 0033).
type Template struct {
	Key   TemplateKey
	Name  string
	Words Words
	// Categories are created in the catalog when missing, never renamed.
	Categories []string
	// Field is nil for a template with no "Serve em" field.
	Field *TemplateField
	// SuggestedWorkflow is the key of a preset status list, only a hint.
	SuggestedWorkflow string
}

// templateDoc is the JSON of templates.data; null means none.
type templateDoc struct {
	Words struct {
		Item         string  `json:"item"`
		Items        string  `json:"items"`
		Assembly     string  `json:"assembly"`
		Fits         *string `json:"fits"`
		FitsQuestion *string `json:"fits_question"`
	} `json:"words"`
	Categories []string `json:"categories"`
	Field      *struct {
		Name   string   `json:"name"`
		Values []string `json:"values"`
	} `json:"field"`
	SuggestedWorkflow string `json:"suggested_workflow"`
}

// ParseTemplate reads the JSON document of a template row (migration 0020)
// and checks it. It returns an error matching ErrInvalidTemplate when the
// key or name is bad, the JSON is malformed or has unknown keys, a word is
// empty or over 30 characters, there are more than 30 categories or 100
// field values, a name repeats ignoring case, "fits", its question and the
// field do not come together, or the suggested workflow is not a key.
func ParseTemplate(key, name string, data []byte) (Template, error) {
	k, err := ParseTemplateKey(key)
	if err != nil {
		return Template{}, fmt.Errorf("template key %q: %w", key, ErrInvalidTemplate)
	}
	if n := utf8.RuneCountInString(name); strings.TrimSpace(name) != name || n < 1 || n > maxTemplateName {
		return Template{}, fmt.Errorf("template %s: bad name: %w", key, ErrInvalidTemplate)
	}
	var doc templateDoc
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&doc); err != nil {
		return Template{}, fmt.Errorf("template %s: %w: %s", key, ErrInvalidTemplate, err.Error())
	}
	if dec.More() {
		return Template{}, fmt.Errorf("template %s: data after the document: %w", key, ErrInvalidTemplate)
	}
	t := build(k, name, doc)
	if err := t.check(); err != nil {
		return Template{}, fmt.Errorf("template %s: %w: %s", key, ErrInvalidTemplate, err.Error())
	}
	return t, nil
}

func build(k TemplateKey, name string, doc templateDoc) Template {
	t := Template{
		Key:  k,
		Name: name,
		Words: Words{
			Item: doc.Words.Item, Items: doc.Words.Items, Assembly: doc.Words.Assembly,
			Fits: deref(doc.Words.Fits), FitsQuestion: deref(doc.Words.FitsQuestion),
		},
		Categories:        doc.Categories,
		SuggestedWorkflow: doc.SuggestedWorkflow,
	}
	if doc.Field != nil {
		t.Field = &TemplateField{Name: doc.Field.Name, Values: doc.Field.Values}
	}
	return t
}

func deref(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

// check applies the rules of a template; its errors are plain text, wrapped
// by ParseTemplate.
func (t Template) check() error {
	for _, w := range []struct{ name, text string }{
		{"words.item", t.Words.Item}, {"words.items", t.Words.Items}, {"words.assembly", t.Words.Assembly},
	} {
		if err := checkWord(w.name, w.text, maxTemplateWord); err != nil {
			return err
		}
	}
	if err := t.checkFits(); err != nil {
		return err
	}
	if len(t.Categories) > maxTemplateCategories {
		return fmt.Errorf("more than %d categories", maxTemplateCategories)
	}
	if err := checkNames("category", t.Categories); err != nil {
		return err
	}
	if _, err := ParseTemplateKey(t.SuggestedWorkflow); err != nil {
		return fmt.Errorf("suggested_workflow %q is not a workflow key", t.SuggestedWorkflow)
	}
	return nil
}

// checkFits holds "fits", its question and the field together: all three or
// none, with the field named as the words say.
func (t Template) checkFits() error {
	hasField := t.Field != nil
	if (t.Words.Fits != "") != hasField || (t.Words.FitsQuestion != "") != hasField {
		return errors.New("words.fits, words.fits_question and field come together or not at all")
	}
	if !hasField {
		return nil
	}
	if err := checkWord("words.fits", t.Words.Fits, maxTemplateWord); err != nil {
		return err
	}
	if err := checkWord("words.fits_question", t.Words.FitsQuestion, maxTemplateText); err != nil {
		return err
	}
	if t.Field.Name != t.Words.Fits {
		return fmt.Errorf("field name %q is not words.fits %q", t.Field.Name, t.Words.Fits)
	}
	if len(t.Field.Values) > maxTemplateValues {
		return fmt.Errorf("more than %d field values", maxTemplateValues)
	}
	return checkNames("field value", t.Field.Values)
}

func checkWord(name, s string, limit int) error {
	if s == "" || strings.TrimSpace(s) != s || hasControl(s) || tooLong(s, limit) {
		return fmt.Errorf("%s %q must be 1 to %d trimmed characters on one line", name, s, limit)
	}
	return nil
}

// checkNames refuses a name that is not a valid word or repeats another one
// ignoring case.
func checkNames(what string, names []string) error {
	seen := make(map[string]struct{}, len(names))
	for _, n := range names {
		if err := checkWord(what, n, maxTemplateText); err != nil {
			return err
		}
		low := strings.ToLower(n)
		if _, dup := seen[low]; dup {
			return fmt.Errorf("%s %q repeats", what, n)
		}
		seen[low] = struct{}{}
	}
	return nil
}
