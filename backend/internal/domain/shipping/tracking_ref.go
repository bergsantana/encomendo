package shipping

import (
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

const (
	maxCarrierName = 40
	minCodeLength  = 4
	maxCodeLength  = 40

	msgCarrierChoose = "Escolha a transportadora."
	msgCarrierName   = "Informe o nome da transportadora."
	msgCarrierLong   = "Use um nome de até 40 caracteres."
	msgCodeRequired  = "Informe o código de rastreio."
	msgCodeShape     = "Use só letras, números e hífen, até 40 caracteres."
	msgCodeCorreios  = "Confira o código: os dos Correios são como AA123456789BR."
)

// TrackingRef is a carrier and a tracking code ("Transportadora", "Código de
// rastreio"): what staff type on a hand-over or a pedido de compra. The zero
// TrackingRef is "none". A label we bought holds a ref whose code is empty
// until the carrier reports it.
type TrackingRef struct {
	carrier     Carrier
	carrierName string
	code        string
}

// NewTrackingRef trims code and upper-cases its ASCII letters. It returns a
// *shared.ValidationError listing every field that is wrong:
//   - "carrier": "Escolha a transportadora.";
//   - "carrierName" (Carrier "other" only, 1 to 40 characters): "Informe o
//     nome da transportadora." or "Use um nome de até 40 caracteres."; for
//     any other carrier the name is dropped;
//   - "trackingCode": "Informe o código de rastreio."; 4 to 40 of A-Z, 0-9
//     and hyphen, else "Use só letras, números e hífen, até 40 caracteres.";
//     and for the Correios, two letters, nine digits and two letters, else
//     "Confira o código: os dos Correios são como AA123456789BR.".
func NewTrackingRef(carrier, carrierName, code string) (TrackingRef, error) {
	c, cErr := ParseCarrier(carrier)
	var errs []error
	if cErr != nil {
		errs = append(errs, fieldError("carrier", msgCarrierChoose))
	}
	name := ""
	if c == CarrierOther {
		var err error
		if name, err = checkCarrierName(carrierName); err != nil {
			errs = append(errs, err)
		}
	}
	normal := asciiUpper(strings.TrimSpace(code))
	if msg := codeMessage(c, normal); msg != "" {
		errs = append(errs, fieldError("trackingCode", msg))
	}
	if err := shared.MergeValidation(errs...); err != nil {
		return TrackingRef{}, err
	}
	return TrackingRef{carrier: c, carrierName: name, code: normal}, nil
}

func checkCarrierName(s string) (string, error) {
	s = strings.TrimSpace(s)
	switch {
	case s == "" || !utf8.ValidString(s) || strings.ContainsFunc(s, unicode.IsControl):
		return "", fieldError("carrierName", msgCarrierName)
	case utf8.RuneCountInString(s) > maxCarrierName:
		return "", fieldError("carrierName", msgCarrierLong)
	}
	return s, nil
}

// codeMessage returns the refusal for a normalized code, "" when it is fine.
func codeMessage(c Carrier, code string) string {
	switch {
	case code == "":
		return msgCodeRequired
	case len(code) < minCodeLength || len(code) > maxCodeLength || !codeChars(code):
		return msgCodeShape
	case c == CarrierCorreios && !correiosShape(code):
		return msgCodeCorreios
	}
	return ""
}

// codeChars reports whether s is only A-Z, 0-9 and hyphen.
func codeChars(s string) bool {
	for i := range len(s) {
		c := s[i]
		if (c < 'A' || c > 'Z') && (c < '0' || c > '9') && c != '-' {
			return false
		}
	}
	return true
}

// correiosShape reports whether s is two letters, nine digits and two
// letters, as AA123456789BR.
func correiosShape(s string) bool {
	if len(s) != 13 {
		return false
	}
	for i := range len(s) {
		letter := i < 2 || i >= 11
		isLetter := s[i] >= 'A' && s[i] <= 'Z'
		isDigit := s[i] >= '0' && s[i] <= '9'
		if (letter && !isLetter) || (!letter && !isDigit) {
			return false
		}
	}
	return true
}

// asciiUpper upper-cases the ASCII letters only. Unicode upper-casing folds
// look-alike letters into ASCII ones (the dotless i into "I"), which would
// let a typed code read as another.
func asciiUpper(s string) string {
	b := []byte(s)
	for i, c := range b {
		if c >= 'a' && c <= 'z' {
			b[i] = c - 'a' + 'A'
		}
	}
	return string(b)
}

// RestoreTrackingRef rebuilds a stored ref without checking it: the code was
// checked when it was saved, and a label's code may still be empty.
func RestoreTrackingRef(c Carrier, name, code string) TrackingRef {
	return TrackingRef{carrier: c, carrierName: name, code: code}
}

// Carrier returns the carrier.
func (t TrackingRef) Carrier() Carrier { return t.carrier }

// CarrierName returns the carrier's name: Carrier.Name, or the typed name for
// "other".
func (t TrackingRef) CarrierName() string {
	if t.carrier == CarrierOther {
		return t.carrierName
	}
	return t.carrier.Name()
}

// Code returns the tracking code, upper-case, "" while a label has none.
func (t TrackingRef) Code() string { return t.code }

// IsZero reports whether there is no carrier: "none".
func (t TrackingRef) IsZero() bool { return t.carrier == "" }

// Site returns the carrier's public tracking page for the code, and whether
// the code is in the address; see Carrier.Site.
func (t TrackingRef) Site() (string, bool) { return t.carrier.Site(t.code) }
