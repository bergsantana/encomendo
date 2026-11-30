package ptbrnames_test

import (
	"slices"
	"testing"

	appshared "github.com/bergsantana/encomendo/backend/internal/app/shared"
	"github.com/bergsantana/encomendo/backend/test/contract/ptbrnames"
)

func TestContractNames_AreInPtBROrder(t *testing.T) {
	t.Parallel()
	got := ptbrnames.Scrambled(ptbrnames.ContractNames)
	if slices.Equal(got, ptbrnames.ContractNames) {
		t.Fatal("Scrambled left the names in order")
	}
	slices.SortFunc(got, appshared.ComparePtBR)
	if !slices.Equal(got, ptbrnames.ContractNames) {
		t.Fatalf("sorted = %q, want %q", got, ptbrnames.ContractNames)
	}
}
