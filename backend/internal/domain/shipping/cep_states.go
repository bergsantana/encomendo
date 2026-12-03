package shipping

import (
	"slices"

	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

const msgStateMismatch = "O estado não confere com o CEP."

// CEPStateRange is one inclusive range of 8-digit CEPs that belongs to one
// UF, as the Correios assign them. Step 11.4 mirrors the table in SQL
// (cep_uf) and a test keeps the two equal.
type CEPStateRange struct{ UF, From, To string }

// cepStates is the Correios' division of the CEP space by UF, sorted by From
// with no overlap. A CEP in a gap (a few unassigned blocks) belongs to no UF.
// The ranges are the public ones of each state's postal code block.
var cepStates = [...]CEPStateRange{
	{"SP", "01000000", "19999999"},
	{"RJ", "20000000", "28999999"},
	{"ES", "29000000", "29999999"},
	{"MG", "30000000", "39999999"},
	{"BA", "40000000", "48999999"},
	{"SE", "49000000", "49999999"},
	{"PE", "50000000", "56999999"},
	{"AL", "57000000", "57999999"},
	{"PB", "58000000", "58999999"},
	{"RN", "59000000", "59999999"},
	{"CE", "60000000", "63999999"},
	{"PI", "64000000", "64999999"},
	{"MA", "65000000", "65999999"},
	{"PA", "66000000", "68899999"},
	{"AP", "68900000", "68999999"},
	{"AM", "69000000", "69299999"},
	{"RR", "69300000", "69399999"},
	{"AM", "69400000", "69899999"},
	{"AC", "69900000", "69999999"},
	{"DF", "70000000", "72799999"},
	{"GO", "72800000", "72999999"},
	{"DF", "73000000", "73699999"},
	{"GO", "73700000", "76799999"},
	{"RO", "76800000", "76999999"},
	{"TO", "77000000", "77995999"},
	{"MT", "78000000", "78899999"},
	{"RO", "78900000", "78999999"},
	{"MS", "79000000", "79999999"},
	{"PR", "80000000", "87999999"},
	{"SC", "88000000", "89999999"},
	{"RS", "90000000", "99999999"},
}

// CEPStates returns the table of CEP ranges per UF, in CEP order. The slice
// is a copy.
func CEPStates() []CEPStateRange { return slices.Clone(cepStates[:]) }

// StateOfCEP returns the UF a CEP belongs to, "" when cep is not 8 digits
// (hyphen allowed) or falls in a block no state owns.
func StateOfCEP(cep string) string {
	cep, ok := shared.NormalizeCEP(cep)
	if !ok {
		return ""
	}
	for _, r := range cepStates {
		if cep >= r.From && cep <= r.To {
			return r.UF
		}
	}
	return ""
}

// CheckStateMatchesCEP returns a *shared.ValidationError on field with "O
// estado não confere com o CEP." when state is not the UF cep belongs to
// (code design section 11, H1). A CEP in a block no state owns cannot be
// checked and passes, because a table rule never matches it by UF either.
// The app layer calls it for the store page and the admin, with the path of
// the address's state ("address.state").
func CheckStateMatchesCEP(cep, state, field string) error {
	want := StateOfCEP(cep)
	if want == "" || want == state {
		return nil
	}
	return fieldError(field, msgStateMismatch)
}
