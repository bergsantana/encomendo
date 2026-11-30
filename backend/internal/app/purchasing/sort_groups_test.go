package purchasing

import (
	"slices"
	"testing"

	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

func TestSortGroups_OrdersSuppliersInPtBR(t *testing.T) {
	t.Parallel()
	// Two suppliers of one name tie, and the id breaks it.
	lowID, highID := shared.SupplierID{0x01}, shared.SupplierID{0x02}
	groups := []supplierGroup{
		{name: "Zebra", id: shared.SupplierID{0x03}}, {name: "Água", id: highID}, {name: "Água", id: lowID},
		{name: "ana", id: shared.SupplierID{0x04}}, {name: "Ana", id: shared.SupplierID{0x05}}, {name: "Ágata", id: shared.SupplierID{0x06}},
		{name: "abacaxi", id: shared.SupplierID{0x07}},
	}
	sortGroups(groups)
	var names []string
	for _, g := range groups {
		names = append(names, g.name)
	}
	if want := []string{"abacaxi", "Ágata", "Água", "Água", "ana", "Ana", "Zebra"}; !slices.Equal(names, want) {
		t.Errorf("names = %q, want %q", names, want)
	}
	if groups[2].id != lowID || groups[3].id != highID {
		t.Errorf("equal names = %v, %v; want them ordered by id", groups[2].id, groups[3].id)
	}
}
