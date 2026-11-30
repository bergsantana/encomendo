// Package ptbrnames holds the one list of names every name-paged contract
// suite pins, in the order the Postgres collation encomendo_ptbr and
// appshared.ComparePtBR both return (ADR 0034), and a way to insert it out
// of order. It is test support for the suites.
package ptbrnames

// ContractNames is the list every name-paged contract suite pins, in order.
// Suites insert it scrambled and expect this order back from the fake and
// from Postgres.
var ContractNames = []string{
	"abacaxi", "Ágata", "Água", "ana", "Ana", "Ângela", "avião", "Beto",
	"café", "Café", "Çedilha", "item 10", "item 2", "o-ring", "O'Neil",
	"Ônibus", "ovo", "Zé", "zebra", "Zebra",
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
