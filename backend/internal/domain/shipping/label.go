package shipping

import (
	"encoding/json"
	"fmt"

	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

const (
	msgRecipientDocument = "Confira o CPF de quem recebe."
	msgInvoiceKey        = "A chave da nota fiscal tem 44 números."
	invoiceKeyLength     = 44
)

// Recipient is the label's "to": the order's customer and delivery address.
// Document is a CPF typed in "Comprar etiqueta" when the carrier needs it:
// sent to Melhor Envio and never stored or logged (ADR 0038 answer 11).
type Recipient struct {
	Name, Phone, Email string
	Document           Document // redacted in every format and in slog
	Address            Address
}

// Address is where a package goes.
type Address struct{ PostalCode, Street, Number, Complement, District, City, State string }

// Document is the recipient's CPF or CNPJ, and prints "[redacted]" in every
// format (String, GoString, Format, MarshalText, MarshalJSON), like
// shared.Secret, so no log line (slog formats through these) or JSON body
// carries it. The zero Document is "none".
type Document struct {
	digits string
	kind   DocumentKind
}

// ParseRecipientDocument checks a CPF typed with or without punctuation and
// returns the Document. It returns a ValidationError on "recipientDocument",
// "Confira o CPF de quem recebe.", for anything but a valid CPF.
func ParseRecipientDocument(s string) (Document, error) {
	d := shared.Digits(s)
	if !shared.ValidCPF(d) {
		return Document{}, fieldError("recipientDocument", msgRecipientDocument)
	}
	return Document{digits: d, kind: DocumentCPF}, nil
}

// RecipientDocumentOf is the order's own CPF or CNPJ as a recipient's
// (ADR 0042): chars as the customer domain checked them. It returns
// ErrInvalidDocument for a kind or characters that are not a valid CPF or
// CNPJ, which is a bug of the caller.
func RecipientDocumentOf(kind DocumentKind, chars string) (Document, error) {
	switch {
	case kind == DocumentCPF && shared.ValidCPF(chars):
	case kind == DocumentCNPJ && shared.ValidCNPJ(chars):
	default:
		return Document{}, ErrInvalidDocument
	}
	return Document{digits: chars, kind: kind}, nil
}

// Reveal returns the document's characters: a CPF's 11 digits or a CNPJ's
// 14. Call it only where it is sent to Melhor Envio.
func (d Document) Reveal() string { return d.digits }

// Kind is cpf or cnpj, "" for none.
func (d Document) Kind() DocumentKind { return d.kind }

// IsZero reports whether there is no document.
func (d Document) IsZero() bool { return d.digits == "" }

// String hides the document.
func (Document) String() string { return shared.Redacted }

// GoString hides the document from %#v too.
func (Document) GoString() string { return "shipping.Document(" + shared.Redacted + ")" }

// Format hides the document from every fmt verb, %+v and %x included.
func (Document) Format(f fmt.State, _ rune) { _, _ = f.Write([]byte(shared.Redacted)) }

// MarshalText hides the document from encoders that use text.
func (Document) MarshalText() ([]byte, error) { return []byte(shared.Redacted), nil }

// MarshalJSON hides the document from JSON.
func (Document) MarshalJSON() ([]byte, error) { return json.Marshal(shared.Redacted) }

// ParseInvoiceKey checks "Chave da nota fiscal": 44 digits (spaces dropped).
// It returns a ValidationError on "invoiceKey", "A chave da nota fiscal tem
// 44 números.", for anything else. An empty key is "no invoice": the label
// then carries a declaração de conteúdo, and "" is returned with no error.
func ParseInvoiceKey(s string) (string, error) {
	d := shared.Digits(s)
	if d == "" && !hasNonSpace(s) {
		return "", nil
	}
	if len(d) != invoiceKeyLength || len(d) != countNonSpace(s) {
		return "", fieldError("invoiceKey", msgInvoiceKey)
	}
	return d, nil
}

func hasNonSpace(s string) bool { return countNonSpace(s) > 0 }

func countNonSpace(s string) int {
	n := 0
	for i := range len(s) {
		if s[i] != ' ' {
			n++
		}
	}
	return n
}

// LabelRequest is everything a label purchase needs, built by app/order.
type LabelRequest struct {
	Order       shared.OrderID
	OrderNumber string // "P-0231": Melhor Envio's tag, never shown to the carrier as anything else
	Choice      Choice
	Recipient   Recipient
	Parcels     []Parcel
	Value       shared.Money
	InvoiceKey  string // empty: declaração de conteúdo (non_commercial)
	By          shared.UserID
}
