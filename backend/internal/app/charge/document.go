package charge

import (
	"strings"

	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// digitsOf keeps the digits of text.
func digitsOf(text string) string {
	var b strings.Builder
	for _, r := range text {
		if r >= '0' && r <= '9' {
			b.WriteRune(r)
		}
	}
	return b.String()
}

// validCPF reports whether d is 11 digits with the right check digits and
// not one digit repeated.
func validCPF(d string) bool {
	if len(d) != 11 || strings.Count(d, string(d[0])) == len(d) {
		return false
	}
	return checkDigit(d[:9], 10) == d[9] && checkDigit(d[:10], 11) == d[10]
}

// validCNPJ reports whether d is 14 digits with the right check digits and
// not one digit repeated.
func validCNPJ(d string) bool {
	if len(d) != 14 || strings.Count(d, string(d[0])) == len(d) {
		return false
	}
	return cnpjDigit(d[:12], []int{5, 4, 3, 2, 9, 8, 7, 6, 5, 4, 3, 2}) == d[12] &&
		cnpjDigit(d[:13], []int{6, 5, 4, 3, 2, 9, 8, 7, 6, 5, 4, 3, 2}) == d[13]
}

// checkDigit is a CPF's check digit over digits, weighted from start down.
func checkDigit(digits string, start int) byte {
	sum := 0
	for i, r := range digits {
		sum += int(r-'0') * (start - i)
	}
	return mod11(sum)
}

func cnpjDigit(digits string, weights []int) byte {
	sum := 0
	for i, r := range digits {
		sum += int(r-'0') * weights[i]
	}
	return mod11(sum)
}

func mod11(sum int) byte {
	r := sum % 11
	if r < 2 {
		return '0'
	}
	return byte('0' + 11 - r)
}

// payerDocument reads a payer's CPF or CNPJ as typed: punctuation dropped
// and a CNPJ's letters kept, upper-cased (IN RFB 2229/2024), as
// domain/customer reads it (ADR 0042). ok is false for anything else.
func payerDocument(text string) (string, bool) {
	if d, ok := shared.TaxIDChars(text, 11, false); ok && shared.ValidCPF(d) {
		return d, true
	}
	if d, ok := shared.TaxIDChars(text, 14, true); ok && shared.ValidCNPJ(d) {
		return d, true
	}
	return "", false
}

// payerChars is the payer's document as Asaas takes it: payerDocument's
// characters, or the digits of text when it is not one (validatePayer
// refused that case before any call).
func payerChars(text string) string {
	if d, ok := payerDocument(text); ok {
		return d
	}
	return digitsOf(text)
}
