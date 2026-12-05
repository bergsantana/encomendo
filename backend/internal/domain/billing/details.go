package billing

import (
	"fmt"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/bergsantana/encomendo/backend/internal/domain/customer"
	"github.com/bergsantana/encomendo/backend/internal/domain/identity"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// maxNameLength is the longest "Nome ou razão social".
const maxNameLength = 100

// DetailsInput is the Dados de cobrança form as typed.
type DetailsInput struct {
	Name          string
	DocumentKind  string // cpf or cnpj
	DocumentValue string
	Email         string
}

// Details are the Dados de cobrança (C15): who Encomendo bills, their CPF or
// CNPJ and the e-mail invoices go to. The whole document is sent to Asaas
// and never stored: the subscription keeps Masked. The document hides
// itself from every format (customer.Document).
type Details struct {
	name     string
	document customer.Document
	email    identity.Email
}

// ParseDetails checks the form and returns the details. It returns one
// ValidationError with every field wrong: "name" (1 to 100 visible
// characters), "document", "document.kind" or "document.value" (as
// customer.ParseDocument, with the customer form's messages) and "email".
func ParseDetails(in DetailsInput) (Details, error) {
	name := strings.TrimSpace(in.Name)
	nameErr := checkName(name)
	doc, docErr := customer.ParseDocument("document", in.DocumentKind, in.DocumentValue)
	email, emailErr := identity.ParseEmail(in.Email)
	if emailErr != nil {
		emailErr = fieldError("email", msgEmailInvalid)
	}
	if err := shared.MergeValidation(nameErr, docErr, emailErr); err != nil {
		return Details{}, err
	}
	return Details{name: name, document: doc, email: email}, nil
}

func checkName(name string) error {
	if name == "" {
		return fieldError("name", msgNameRequired)
	}
	if utf8.RuneCountInString(name) > maxNameLength || !utf8.ValidString(name) ||
		strings.ContainsFunc(name, func(r rune) bool { return !unicode.IsPrint(r) }) {
		return fieldError("name", msgNameInvalid)
	}
	return nil
}

// Name returns the name or company name.
func (d Details) Name() string { return d.name }

// Document returns the CPF or CNPJ. Reveal it only to send it to Asaas.
func (d Details) Document() customer.Document { return d.document }

// Email returns the address invoices go to.
func (d Details) Email() identity.Email { return d.email }

// Masked returns what the subscription keeps: the name, the e-mail and the
// document masked ("***.456.789-**").
func (d Details) Masked() MaskedDetails {
	return MaskedDetails{Name: d.name, Email: d.email.String(), Document: d.document.Masked()}
}

// MaskedDetails are the Dados de cobrança as stored: the document only
// masked (C15). The zero value is "none given".
type MaskedDetails struct {
	Name     string
	Email    string
	Document string
}

// IsZero reports whether no details were given.
func (m MaskedDetails) IsZero() bool { return m == MaskedDetails{} }

func (m MaskedDetails) complete() bool { return m.Name != "" && m.Email != "" && m.Document != "" }

// Terms is who accepted which version of the terms, and when: recorded on
// saving the Dados de cobrança (C18).
type Terms struct {
	Version int
	By      shared.UserID
	At      time.Time
}

// IsZero reports whether no terms were accepted.
func (t Terms) IsZero() bool { return t == Terms{} }

func (t Terms) complete() bool { return t.Version >= 1 && !t.By.IsZero() && !t.At.IsZero() }

// SetDetails records the Dados de cobrança and the terms the Dono accepted
// with them, in any state: a suspended store's Dono must be able to pay. It
// returns shared.ErrInvalid for zero details or an incomplete acceptance.
func (s *Subscription) SetDetails(d Details, t Terms) error {
	m := d.Masked()
	if !m.complete() || !t.complete() {
		return fmt.Errorf("billing: set details of %v: %w", s.id, shared.ErrInvalid)
	}
	s.details, s.terms = m, t
	return nil
}
