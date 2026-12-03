package shared

import "strings"

// Digits returns s with everything but the ASCII digits 0-9 removed, which is
// how a CPF, a CNPJ, a CEP or a phone typed with dots and dashes is read.
func Digits(s string) string {
	var b strings.Builder
	for i := range len(s) {
		if s[i] >= '0' && s[i] <= '9' {
			b.WriteByte(s[i])
		}
	}
	return b.String()
}

// TaxIDChars drops the punctuation of a typed CPF or CNPJ (dots, dashes,
// slashes, spaces) and returns its characters, true only when there are
// exactly n and nothing else was in value. With letters, the first n-2 may
// also be letters, upper-cased: the alphanumeric CNPJ the Receita Federal
// issues from July 2026 (IN RFB 2229/2024); its two check digits stay digits.
// It does not check the check digits: ValidCPF and ValidCNPJ do.
func TaxIDChars(value string, n int, letters bool) (string, bool) {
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

// ValidCPF reports whether d is a CPF written as 11 digits, with its two check
// digits right. A number of one repeated digit, such as 111.111.111-11, passes
// the arithmetic but is never issued, so it is refused. d must hold only
// digits; any other character makes it false.
func ValidCPF(d string) bool {
	if len(d) != 11 || !checkChars(d, false) || allSame(d) {
		return false
	}
	w1 := []int{10, 9, 8, 7, 6, 5, 4, 3, 2}
	w2 := []int{11, 10, 9, 8, 7, 6, 5, 4, 3, 2}
	return int(d[9]-'0') == checkDigit(d, w1) && int(d[10]-'0') == checkDigit(d, w2)
}

// ValidCNPJ reports whether d is a CNPJ written as 14 characters with its two
// check digits right. The first 12 may also be upper-case letters: the
// alphanumeric CNPJ the Receita Federal issues from July 2026 (IN RFB
// 2229/2024). A number of one repeated character is refused.
func ValidCNPJ(d string) bool {
	if len(d) != 14 || !checkChars(d, true) || allSame(d) {
		return false
	}
	w1 := []int{5, 4, 3, 2, 9, 8, 7, 6, 5, 4, 3, 2}
	w2 := []int{6, 5, 4, 3, 2, 9, 8, 7, 6, 5, 4, 3, 2}
	return int(d[12]-'0') == checkDigit(d, w1) && int(d[13]-'0') == checkDigit(d, w2)
}

// checkChars reports whether d is made of digits, and, with letters, of
// digits and upper-case letters in all but the last two places (the check
// digits stay digits).
func checkChars(d string, letters bool) bool {
	for i := range len(d) {
		c := d[i]
		switch {
		case c >= '0' && c <= '9':
		case letters && c >= 'A' && c <= 'Z' && i < len(d)-2:
		default:
			return false
		}
	}
	return true
}

// allSame reports whether every character of d is the first one.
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
