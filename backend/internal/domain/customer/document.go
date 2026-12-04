package customer

import (
	"encoding/json"
	"fmt"
	"strings"

	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// DocumentKind says which document the client chose to give (ADR 0042).
type DocumentKind string

// The two kinds of document.
const (
	DocumentCPF  DocumentKind = "cpf"
	DocumentCNPJ DocumentKind = "cnpj"
)

// Messages of the document field (docs/api/openapi.yaml, DocumentInput).
const (
	MsgDocumentRequired = "Informe o CPF ou o CNPJ."
	msgDocumentKind     = "Escolha CPF ou CNPJ."
	msgDocumentCPF      = "Confira o CPF."
	msgDocumentCNPJ     = "Confira o CNPJ."
)

// Document is a client's CPF or CNPJ (ADR 0042): its kind and its characters
// without punctuation. A CNPJ may be alphanumeric (IN RFB 2229/2024). It is
// personal data, so it prints "[redacted]" in every format (String,
// GoString, %v, JSON, text) and no log line or JSON body can carry it:
// Reveal gives the characters, only where they are sent (the label, Asaas,
// the Dono's and the Admin's view), and Masked the form everyone else sees.
// The zero Document is "none".
type Document struct {
	kind  DocumentKind
	chars string
}

// ParseDocument checks what a person typed under field (such as "document"
// or "contact.document") and returns the Document. Punctuation (dots,
// dashes, slashes, spaces) is dropped and letters are upper-cased. It returns
// a ValidationError: on field when both kind and value are empty ("Informe o
// CPF ou o CNPJ."), on field+".kind" for another kind, and on field+".value"
// for an empty value or one whose length, characters or check digits are
// wrong ("Confira o CPF." / "Confira o CNPJ.").
func ParseDocument(field, kind, value string) (Document, error) {
	value = strings.TrimSpace(value)
	if kind == "" && value == "" {
		return Document{}, fieldError(field, MsgDocumentRequired)
	}
	switch DocumentKind(kind) {
	case DocumentCPF:
		if value == "" {
			return Document{}, fieldError(field+".value", MsgDocumentRequired)
		}
		if d, ok := shared.TaxIDChars(value, 11, false); ok && shared.ValidCPF(d) {
			return Document{kind: DocumentCPF, chars: d}, nil
		}
		return Document{}, fieldError(field+".value", msgDocumentCPF)
	case DocumentCNPJ:
		if value == "" {
			return Document{}, fieldError(field+".value", MsgDocumentRequired)
		}
		if d, ok := shared.TaxIDChars(value, 14, true); ok && shared.ValidCNPJ(d) {
			return Document{kind: DocumentCNPJ, chars: d}, nil
		}
		return Document{}, fieldError(field+".value", msgDocumentCNPJ)
	}
	return Document{}, fieldError(field+".kind", msgDocumentKind)
}

// RestoreDocument rebuilds a stored document: kind and characters as Reveal
// wrote them. It returns ErrInvalidCustomer for anything ParseDocument would
// not have produced, because a stored row that breaks the rule is a bug.
func RestoreDocument(kind DocumentKind, chars string) (Document, error) {
	d, err := ParseDocument("document", string(kind), chars)
	if err != nil || d.chars != chars {
		return Document{}, fmt.Errorf("restore document: %w", ErrInvalidCustomer)
	}
	return d, nil
}

// Kind returns cpf or cnpj, or "" for none.
func (d Document) Kind() DocumentKind { return d.kind }

// IsZero reports whether there is no document.
func (d Document) IsZero() bool { return d.chars == "" }

// Equal reports whether d and o are the same document.
func (d Document) Equal(o Document) bool { return d.kind == o.kind && d.chars == o.chars }

// Reveal returns the characters, without punctuation. Call it only where the
// document is sent: the label, Asaas, the sealing of a row, and the view of a
// caller with identity.PermCustomerDocument.
func (d Document) Reveal() string { return d.chars }

// Masked returns the form every role may see: a CPF shows its middle six
// digits ("***.456.789-**"), a CNPJ its middle characters
// ("**.345.678/0001-**"). It returns "" for none.
func (d Document) Masked() string {
	c := d.chars
	switch {
	case d.kind == DocumentCPF && len(c) == 11:
		return "***." + c[3:6] + "." + c[6:9] + "-**"
	case d.kind == DocumentCNPJ && len(c) == 14:
		return "**." + c[2:5] + "." + c[5:8] + "/" + c[8:12] + "-**"
	}
	return ""
}

// String hides the document; Reveal and Masked give it.
func (Document) String() string { return shared.Redacted }

// GoString hides the document from %#v too.
func (Document) GoString() string { return "customer.Document(" + shared.Redacted + ")" }

// Format hides the document from every fmt verb.
func (Document) Format(f fmt.State, _ rune) { _, _ = f.Write([]byte(shared.Redacted)) }

// MarshalText hides the document from encoders that use it (slog's text and
// JSON handlers among them).
func (Document) MarshalText() ([]byte, error) { return []byte(shared.Redacted), nil }

// MarshalJSON hides the document from encoding/json.
func (Document) MarshalJSON() ([]byte, error) { return json.Marshal(shared.Redacted) }
