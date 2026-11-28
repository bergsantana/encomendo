package portal

import (
	"net/mail"
	"strings"

	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// PixKind is the type of a PIX key.
type PixKind string

// The five kinds of PIX key, as the contract spells them.
const (
	PixCPF    PixKind = "cpf"
	PixCNPJ   PixKind = "cnpj"
	PixEmail  PixKind = "email"
	PixPhone  PixKind = "phone"
	PixRandom PixKind = "random"
)

const (
	maxPixReceiver = 60
	maxPixEmail    = 77 // the Banco Central limit for an e-mail key

	msgPixKind     = "Escolha o tipo da chave."
	msgPixCPF      = "Confira o CPF."
	msgPixCNPJ     = "Confira o CNPJ."
	msgPixEmail    = "Confira o e-mail."
	msgPixPhone    = "Confira o telefone: use DDD e 8 ou 9 dígitos."
	msgPixRandom   = "Confira a chave aleatória."
	msgPixReceiver = "Use um nome de até 60 caracteres."
)

// PixKey is the key a store receives the deposit on, shown to the client
// after the order. Value is in the normal form of its Kind. The Encomendo
// does not receive payments (docs/product/design-document.md, Pagamento).
type PixKey struct {
	Kind     PixKind
	Value    string
	Receiver string
}

// Zero reports whether there is no key: nothing is shown to the client.
func (p PixKey) Zero() bool { return p.Kind == "" && p.Value == "" }

// ParsePixKey checks and normalizes a PIX key. kind and value both empty
// mean "no key" and return the zero PixKey (a receiver alone is refused:
// there is nothing to receive on). Otherwise the value is normalized by kind:
//   - cpf and cnpj: digits only after dropping dots, dashes, slashes and
//     spaces, and the check digits must match; a repeated-digit number such
//     as 111.111.111-11 is refused;
//   - email: trimmed and lower-case, one address with a dotted domain, at
//     most 77 characters;
//   - phone: "+55", a DDD and 8 or 9 digits (9 digits start with 9), from
//     input with or without "+55", parentheses, dashes and spaces;
//   - random: a UUID in lower case.
//
// The receiver is trimmed, optional, up to 60 characters on one line. It
// returns a ValidationError on "pix.kind", "pix.key" and "pix.receiver"
// listing every field that is wrong.
func ParsePixKey(kind, value, receiver string) (PixKey, error) {
	receiver = strings.TrimSpace(receiver)
	recvErr := checkReceiver(receiver)
	value = strings.TrimSpace(value)
	if kind == "" && value == "" {
		if receiver != "" {
			return PixKey{}, shared.MergeValidation(fieldError("pix.kind", msgPixKind), recvErr)
		}
		return PixKey{}, recvErr
	}
	k := PixKind(kind)
	normal, ok := normalizePix(k, value)
	if !ok {
		field, msg := "pix.key", pixMessage(k)
		if msg == "" {
			field, msg = "pix.kind", msgPixKind
		}
		return PixKey{}, shared.MergeValidation(fieldError(field, msg), recvErr)
	}
	if recvErr != nil {
		return PixKey{}, recvErr
	}
	return PixKey{Kind: k, Value: normal, Receiver: receiver}, nil
}

func checkReceiver(s string) error {
	if hasControl(s) || tooLong(s, maxPixReceiver) {
		return fieldError("pix.receiver", msgPixReceiver)
	}
	return nil
}

// pixMessage is the refusal for a bad value of kind, "" for an unknown kind.
func pixMessage(k PixKind) string {
	switch k {
	case PixCPF:
		return msgPixCPF
	case PixCNPJ:
		return msgPixCNPJ
	case PixEmail:
		return msgPixEmail
	case PixPhone:
		return msgPixPhone
	case PixRandom:
		return msgPixRandom
	default:
		return ""
	}
}

func normalizePix(k PixKind, value string) (string, bool) {
	switch k {
	case PixCPF:
		d, ok := documentDigits(value, 11, false)
		return d, ok && validCPF(d)
	case PixCNPJ:
		d, ok := documentDigits(value, 14, true)
		return d, ok && validCNPJ(d)
	case PixEmail:
		return normalizeEmail(value)
	case PixPhone:
		return normalizePhone(value)
	case PixRandom:
		return normalizeRandom(value)
	default:
		return "", false
	}
}

// documentDigits drops the punctuation of a CPF or CNPJ and returns its
// characters, true only when there are exactly n and nothing else was in
// value. With letters, the first n-2 may also be letters, upper-cased: the
// alphanumeric CNPJ the Receita Federal issues from July 2026 (IN RFB
// 2229/2024), which PIX takes as a key; its two check digits stay digits.
func documentDigits(value string, n int, letters bool) (string, bool) {
	var b strings.Builder
	for _, r := range strings.ToUpper(value) {
		switch {
		case r >= '0' && r <= '9':
			b.WriteRune(r)
		case letters && r >= 'A' && r <= 'Z' && b.Len() < n-2:
			b.WriteRune(r)
		case r == '.' || r == '-' || r == '/' || r == ' ':
		default:
			return "", false
		}
	}
	return b.String(), b.Len() == n
}

// allSame reports whether every digit of d is the first one.
func allSame(d string) bool {
	return strings.Count(d, d[:1]) == len(d)
}

// checkDigit returns the check digit for the first len(weights) characters
// of d: the weighted sum mod 11, where a remainder under 2 gives 0. Each
// character counts as its code less '0', so a digit is itself and a letter
// of an alphanumeric CNPJ is 17 for A up to 42 for Z (IN RFB 2229/2024).
func checkDigit(d string, weights []int) int {
	sum := 0
	for i, w := range weights {
		sum += int(d[i]-'0') * w
	}
	if r := sum % 11; r >= 2 {
		return 11 - r
	}
	return 0
}

func validCPF(d string) bool {
	if allSame(d) {
		return false
	}
	w1 := []int{10, 9, 8, 7, 6, 5, 4, 3, 2}
	w2 := []int{11, 10, 9, 8, 7, 6, 5, 4, 3, 2}
	return int(d[9]-'0') == checkDigit(d, w1) && int(d[10]-'0') == checkDigit(d, w2)
}

func validCNPJ(d string) bool {
	if allSame(d) {
		return false
	}
	w1 := []int{5, 4, 3, 2, 9, 8, 7, 6, 5, 4, 3, 2}
	w2 := []int{6, 5, 4, 3, 2, 9, 8, 7, 6, 5, 4, 3, 2}
	return int(d[12]-'0') == checkDigit(d, w1) && int(d[13]-'0') == checkDigit(d, w2)
}

func normalizeEmail(value string) (string, bool) {
	v := strings.ToLower(value)
	if v == "" || len(v) > maxPixEmail || strings.ContainsAny(v, " \t<>\"") {
		return "", false
	}
	addr, err := mail.ParseAddress(v)
	if err != nil || addr.Address != v {
		return "", false
	}
	_, domain, _ := strings.Cut(v, "@")
	if !strings.Contains(domain, ".") || strings.HasPrefix(domain, ".") || strings.HasSuffix(domain, ".") {
		return "", false
	}
	return v, true
}

// normalizePhone turns a Brazilian phone into "+55" and 10 or 11 digits. A
// number of 12 or 13 digits must start with the country code 55; the DDD is
// two digits from 1 to 9 and a 9-digit number starts with 9.
func normalizePhone(value string) (string, bool) {
	rest, hadPlus := strings.CutPrefix(value, "+")
	var b strings.Builder
	for _, r := range rest {
		switch {
		case r >= '0' && r <= '9':
			b.WriteRune(r)
		case r == ' ' || r == '-' || r == '(' || r == ')':
		default:
			return "", false
		}
	}
	d := b.String()
	if len(d) >= 12 || hadPlus {
		var ok bool
		if d, ok = strings.CutPrefix(d, "55"); !ok {
			return "", false
		}
	}
	if len(d) != 10 && len(d) != 11 || d[0] == '0' || d[1] == '0' || len(d) == 11 && d[2] != '9' {
		return "", false
	}
	return "+55" + d, true
}

func normalizeRandom(value string) (string, bool) {
	id, err := shared.ParseID(strings.ToLower(value))
	if err != nil {
		return "", false
	}
	return id.String(), true
}
