package shared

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

// ComparePtBR orders two names the way the Postgres collation
// encomendo_ptbr does (ADR 0034): CLDR pt-BR through
// golang.org/x/text/collate, so accents sort next to their letter, "ana"
// sits next to "Ana", and digits compare by character ("item 10" before
// "item 2"). It returns 0 only for identical text; a caller breaks that tie
// with the id, as the SQL does.
//
// Lists the database sorts use the collation in SQL. This is for the lists
// the application sorts itself, because the names come from another context.
// It is safe for concurrent use.
func ComparePtBR(a, b string) int {
	c := collators.Get().(*collate.Collator)
	defer collators.Put(c)
	return c.CompareString(a, b)
}
