package ptbr_test

import (
	"slices"
	"testing"

	"github.com/bergsantana/encomendo/backend/internal/testkit/ptbr"
)

func TestCompare_SortsContractNamesInOrder(t *testing.T) {
	got := ptbr.Scrambled(ptbr.ContractNames)
	if slices.Equal(got, ptbr.ContractNames) {
		t.Fatal("Scrambled left the names in order")
	}
	slices.SortFunc(got, ptbr.Compare)
	if !slices.Equal(got, ptbr.ContractNames) {
		t.Fatalf("sorted = %q, want %q", got, ptbr.ContractNames)
	}
}

func TestCompare_Ties(t *testing.T) {
	if ptbr.Compare("Ana", "Ana") != 0 {
		t.Fatal("identical names must tie")
	}
	if ptbr.Compare("ana", "Ana") == 0 {
		t.Fatal("names that differ in case must not tie, so (name, id) is a strict order")
	}
}
