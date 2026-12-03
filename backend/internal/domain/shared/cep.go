package shared

// ufs lists the 27 Brazilian state codes, sorted, as the API's UF schema does.
var ufs = [...]string{
	"AC", "AL", "AM", "AP", "BA", "CE", "DF", "ES", "GO", "MA", "MG", "MS", "MT", "PA", "PB",
	"PE", "PI", "PR", "RJ", "RN", "RO", "RR", "RS", "SC", "SE", "SP", "TO",
}

// cepLength is the digits of a Brazilian postal code.
const cepLength = 8

// NormalizeCEP returns the 8 digits of a CEP typed with or without the
// hyphen ("01310-100"), and false when s holds anything else than 8 digits
// once its punctuation is dropped.
func NormalizeCEP(s string) (string, bool) {
	d := Digits(s)
	if len(d) != cepLength {
		return "", false
	}
	return d, true
}

// ValidUF reports whether s is one of the 27 state codes, in capitals.
func ValidUF(s string) bool {
	for _, uf := range ufs {
		if uf == s {
			return true
		}
	}
	return false
}

// UFs returns the 27 state codes, sorted. The slice is a copy.
func UFs() []string {
	out := make([]string, len(ufs))
	copy(out, ufs[:])
	return out
}
