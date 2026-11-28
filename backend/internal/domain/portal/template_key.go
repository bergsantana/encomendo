package portal

import "regexp"

// TemplateKey names a niche template, such as "motos". It has the form of
// the tenants.niche check, ^[a-z][a-z0-9_]{1,62}$.
//
// Step 7.3 puts this type in domain/shared (code design 1.1); until it lands
// the portal holds it, and the move is a rename.
type TemplateKey string

// GenericKey is the template every store starts on and the fallback of the
// store page.
const GenericKey TemplateKey = "generico"

var templateKeyPattern = regexp.MustCompile(`^[a-z][a-z0-9_]{1,62}$`)

// ParseTemplateKey returns s as a TemplateKey, or ErrInvalidTemplate when it
// does not match the key pattern.
func ParseTemplateKey(s string) (TemplateKey, error) {
	if !templateKeyPattern.MatchString(s) {
		return "", ErrInvalidTemplate
	}
	return TemplateKey(s), nil
}

// String returns the key.
func (k TemplateKey) String() string { return string(k) }
