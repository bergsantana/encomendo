package shipping

import (
	"strings"

	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// DocumentKind says whether a document is a CPF or a CNPJ.
type DocumentKind string

// The two kinds of document an Origin holds.
const (
	DocumentCPF  DocumentKind = "cpf"
	DocumentCNPJ DocumentKind = "cnpj"
)

const (
	msgOriginName       = "Informe o nome de quem envia."
	msgOriginNameLong   = "Use um nome de até 100 caracteres."
	msgOriginDocument   = "Confira o CPF ou CNPJ."
	msgOriginPhone      = "Confira o telefone: use DDD e 8 ou 9 dígitos."
	msgOriginEmail      = "Confira o e-mail."
	msgOriginPostalCode = "Confira o CEP: use 8 dígitos."
	msgOriginStreet     = "Informe a rua."
	msgOriginStreetLong = "Use uma rua de até 200 caracteres."
	msgOriginNumber     = "Informe o número (ou S/N)."
	msgOriginNumberLong = "Use um número de até 20 caracteres."
	msgOriginCompl      = "Use um complemento de até 100 caracteres."
	msgOriginDistrict   = "Informe o bairro."
	msgOriginDistrictL  = "Use um bairro de até 100 caracteres."
	msgOriginCity       = "Informe a cidade."
	msgOriginCityLong   = "Use uma cidade de até 100 caracteres."
	msgOriginState      = "Escolha a UF."
)

// Origin is the store's sender ("Endereço de envio"): what a label needs and
// the CEP a quote starts from. It is separate from portal.Info's free-text
// pickup address. The document is never shown to a client (rule 7).
type Origin struct {
	Name         string
	Document     string // digits, or an alphanumeric CNPJ upper-cased
	DocumentKind DocumentKind
	Phone        string // digits only, with the DDD
	Email        string
	PostalCode   string // 8 digits
	Street       string
	Number       string
	Complement   string
	District     string
	City         string
	State        string // a UF in capitals
}

// OriginInput is a form's fields as typed, before they are checked.
type OriginInput struct {
	Name, Document, Phone, Email                                  string
	PostalCode, Street, Number, Complement, District, City, State string
}

// NewOrigin trims and checks every field and returns a
// *shared.ValidationError listing each wrong one, named "origin.<field>":
//   - name 1 to 100: "Informe o nome de quem envia." / "Use um nome de até 100
//     caracteres.";
//   - document, a CPF (11 digits) or CNPJ (14) by its length once punctuation
//     is dropped, with its check digits: "Confira o CPF ou CNPJ.";
//   - phone, 10 or 11 digits: "Confira o telefone: use DDD e 8 ou 9 dígitos.";
//   - email: "Confira o e-mail.";
//   - postalCode, 8 digits: "Confira o CEP: use 8 dígitos.";
//   - street 1 to 200, number 1 to 20, complement 0 to 100, district 1 to
//     100, city 1 to 100: each with its own "Informe …" and "Use … de até …
//     caracteres." message;
//   - state, a UF: "Escolha a UF.".
func NewOrigin(in OriginInput) (Origin, error) {
	var errs []error
	keep := func(v string, err error) string {
		errs = append(errs, err)
		return v
	}
	o := Origin{}
	o.Name = keep(checkOriginText("name", in.Name, 100, true, msgOriginName, msgOriginNameLong))
	o.Street = keep(checkOriginText("street", in.Street, 200, true, msgOriginStreet, msgOriginStreetLong))
	o.Number = keep(checkOriginText("number", in.Number, 20, true, msgOriginNumber, msgOriginNumberLong))
	o.Complement = keep(checkOriginText("complement", in.Complement, 100, false, msgOriginCompl, msgOriginCompl))
	o.District = keep(checkOriginText("district", in.District, 100, true, msgOriginDistrict, msgOriginDistrictL))
	o.City = keep(checkOriginText("city", in.City, 100, true, msgOriginCity, msgOriginCityLong))
	var err error
	if o.Document, o.DocumentKind, err = checkDocument(in.Document); err != nil {
		errs = append(errs, err)
	}
	if o.Phone, err = checkPhone(in.Phone); err != nil {
		errs = append(errs, err)
	}
	o.Email = strings.TrimSpace(in.Email)
	if !shared.ValidEmailSyntax(o.Email) {
		errs = append(errs, fieldError("origin.email", msgOriginEmail))
	}
	if cep, ok := shared.NormalizeCEP(in.PostalCode); ok {
		o.PostalCode = cep
	} else {
		errs = append(errs, fieldError("origin.postalCode", msgOriginPostalCode))
	}
	o.State = asciiUpper(strings.TrimSpace(in.State))
	if !shared.ValidUF(o.State) {
		errs = append(errs, fieldError("origin.state", msgOriginState))
	}
	if err := shared.MergeValidation(errs...); err != nil {
		return Origin{}, err
	}
	return o, nil
}

// checkOriginText is checkText on the "origin." field.
func checkOriginText(field, value string, max int, required bool, missing, long string) (string, error) {
	return checkText(textRule{"origin." + field, value, max, required, missing, long})
}

// checkDocument returns the characters of a CPF or CNPJ, punctuation
// dropped, and which it is. A CNPJ may be alphanumeric (IN RFB 2229/2024):
// a store opened since July 2026 can have one.
func checkDocument(s string) (string, DocumentKind, error) {
	if d, ok := shared.TaxIDChars(s, 11, false); ok && shared.ValidCPF(d) {
		return d, DocumentCPF, nil
	}
	if d, ok := shared.TaxIDChars(s, 14, true); ok && shared.ValidCNPJ(d) {
		return d, DocumentCNPJ, nil
	}
	return "", "", fieldError("origin.document", msgOriginDocument)
}

// checkPhone returns the digits of a Brazilian phone, DDD included.
func checkPhone(s string) (string, error) {
	d := shared.Digits(s)
	if len(d) != 10 && len(d) != 11 {
		return "", fieldError("origin.phone", msgOriginPhone)
	}
	return d, nil
}
