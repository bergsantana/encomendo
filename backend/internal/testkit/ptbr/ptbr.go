// Package ptbr is how the fakes and the contract suites sort names: the way
// the Postgres collation encomendo_ptbr does (ADR 0034, migration 0024), so
// a fake and the real repository return one order. Only tests and fakes
// import it; production code sorts in SQL.
package ptbr

import (
	"sync"

	"golang.org/x/text/collate"
	"golang.org/x/text/language"
)

// collators holds idle collators. A collator is not safe for concurrent use
// and costs a table build to make, so each call takes one from the pool and
// puts it back.
var collators = sync.Pool{
	New: func() any { return collate.New(language.BrazilianPortuguese) },
}

// Compare orders two names the way encomendo_ptbr does, using
// golang.org/x/text/collate with language.BrazilianPortuguese: accents sort
// next to their letter, "ana" next to "Ana", and digits compare by character
// ("item 10" before "item 2"). It returns 0 only for identical text; a caller
// breaks that tie with the id, as the SQL does.
//
// It is safe for concurrent use.
func Compare(a, b string) int {
	c := collators.Get().(*collate.Collator)
	defer collators.Put(c)
	return c.CompareString(a, b)
}

// Scrambled returns names in another, fixed order, so a suite inserts them
// out of order and a run repeats. It walks the list by a stride that shares
// no factor with its length, so every name appears once.
func Scrambled(names []string) []string {
	n := len(names)
	stride := 7
	for gcd(stride, n) != 1 {
		stride++
	}
	out := make([]string, n)
	for i := range names {
		out[i] = names[(i*stride)%n]
	}
	return out
}

func gcd(a, b int) int {
	for b != 0 {
		a, b = b, a%b
	}
	return a
}

// ContractNames is the list every name-paged contract suite pins, in the
// order both encomendo_ptbr (ICU) and Compare return. Suites insert it in
// another order and expect this one.
var ContractNames = []string{
	"abacaxi", "Ágata", "Água", "ana", "Ana", "Ângela", "avião", "Beto",
	"café", "Café", "Çedilha", "item 10", "item 2", "o-ring", "O'Neil",
	"Ônibus", "ovo", "Zé", "zebra", "Zebra",
}
