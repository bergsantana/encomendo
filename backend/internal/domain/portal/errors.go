package portal

import (
	"errors"
	"fmt"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// Not-found errors. Each matches shared.ErrNotFound (404 not_found).
var (
	// ErrTemplateNotFound means no template has the key.
	ErrTemplateNotFound = fmt.Errorf("portal: template not found: %w", shared.ErrNotFound)
	// ErrStorefrontNotFound means the store has no settings row yet. The
	// store page treats it as "unpublished, Genérico"; a portal write creates
	// the row.
	ErrStorefrontNotFound = fmt.Errorf("portal: storefront not found: %w", shared.ErrNotFound)
)

// ErrNothingPublished means the store has no published item or kit, so the
// page cannot go live: 409 nothing_published. The message shown is "Marque ao
// menos um item ou kit No portal antes de publicar."
// (docs/product/design-document.md, Página da loja).
var ErrNothingPublished = fmt.Errorf("portal: nothing published in the catalog: %w", shared.ErrConflict)

// Errors of data that was already stored or seeded. They match nothing in
// shared on purpose: a bad stored row is a bug and must answer 500, not 400.
var (
	// ErrInvalidStorefront means a stored storefront record breaks a rule a
	// stored one always keeps.
	ErrInvalidStorefront = errors.New("portal: invalid storefront record")
	// ErrInvalidTemplate means a template document breaks a rule.
	ErrInvalidTemplate = errors.New("portal: invalid template")
)

// ErrInvalidPhotoKey means a key is not the key of one of the caller's own
// portal photos: 400 photo_not_uploaded. Every other spelling gets the same
// answer, so a key check is no oracle for other stores' objects (ADR 0025).
var ErrInvalidPhotoKey = fmt.Errorf("portal: photo not uploaded: %w", shared.ErrInvalid)

func fieldError(field, message string) error {
	return shared.NewValidationError(shared.FieldError{Field: field, Message: message})
}

// at writes the path of element i of a list field, such as "extra[2]".
func at(field string, i int) string { return fmt.Sprintf("%s[%d]", field, i) }

// hasControl reports whether s has a control character, a line break
// included (U+2028 and U+2029 too, which IsControl misses), or is not valid
// UTF-8.
func hasControl(s string) bool {
	return !utf8.ValidString(s) || strings.ContainsFunc(s, func(r rune) bool {
		return unicode.IsControl(r) || r == '\u2028' || r == '\u2029'
	})
}

// tooLong reports whether s has more than limit characters.
func tooLong(s string, limit int) bool { return utf8.RuneCountInString(s) > limit }
