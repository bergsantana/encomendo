package identity

import (
	"slices"
	"testing"

	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// The whole role map, written out so a change to who may do what shows up
// as a changed line in review (docs/architecture.md section 5.4).
var wantGrants = map[Permission][]shared.Role{
	PermOrderRead:        {shared.RoleOwner, shared.RoleAdmin, shared.RoleStaff, shared.RoleViewer},
	PermOrderWrite:       {shared.RoleOwner, shared.RoleAdmin, shared.RoleStaff},
	PermOrderManage:      {shared.RoleOwner, shared.RoleAdmin},
	PermOrderOverride:    {shared.RoleOwner},
	PermCustomerWrite:    {shared.RoleOwner, shared.RoleAdmin},
	PermPurchaseWrite:    {shared.RoleOwner, shared.RoleAdmin},
	PermReceivingWrite:   {shared.RoleOwner, shared.RoleAdmin, shared.RoleStaff},
	PermCatalogRead:      {shared.RoleOwner, shared.RoleAdmin, shared.RoleStaff, shared.RoleViewer},
	PermCatalogWrite:     {shared.RoleOwner, shared.RoleAdmin},
	PermInventoryAdjust:  {shared.RoleOwner, shared.RoleAdmin},
	PermProductionWrite:  {shared.RoleOwner, shared.RoleAdmin, shared.RoleStaff},
	PermProductionAssign: {shared.RoleOwner, shared.RoleAdmin},
	PermFinanceRead:      {shared.RoleOwner},
	PermMembersManage:    {shared.RoleOwner, shared.RoleAdmin},
	PermPortalWrite:      {shared.RoleOwner, shared.RoleAdmin},
	PermSettingsRead:     {shared.RoleOwner, shared.RoleAdmin, shared.RoleStaff, shared.RoleViewer},
	PermSettingsWrite:    {shared.RoleOwner},
	PermAuditRead:        {shared.RoleOwner, shared.RoleAdmin},
	PermPaymentAccount:   {shared.RoleOwner},
	PermShippingConnect:  {shared.RoleOwner},
	PermShippingBuy:      {shared.RoleOwner, shared.RoleAdmin},
	PermShippingFee:      {shared.RoleOwner, shared.RoleAdmin},
	PermCustomerDocument: {shared.RoleOwner, shared.RoleAdmin},
	PermAdsConnect:       {shared.RoleOwner},
	PermAdsManage:        {shared.RoleOwner, shared.RoleAdmin},
	PermAdsRead:          {shared.RoleOwner, shared.RoleAdmin, shared.RoleStaff, shared.RoleViewer},
	PermBillingManage:    {shared.RoleOwner},
}

var allRoles = []shared.Role{shared.RoleOwner, shared.RoleAdmin, shared.RoleStaff, shared.RoleViewer}

func TestAllows_MatchesTheRoleTable(t *testing.T) {
	t.Parallel()

	for _, perm := range AllPermissions() {
		granted, listed := wantGrants[perm]
		if !listed {
			t.Errorf("%s has no row in wantGrants; add it to the table", perm)
			continue
		}
		for _, role := range allRoles {
			t.Run(string(perm)+"/"+string(role), func(t *testing.T) {
				t.Parallel()

				want := slices.Contains(granted, role)
				if got := Allows(role, perm); got != want {
					t.Errorf("Allows(%s, %s) = %v, want %v", role, perm, got, want)
				}
			})
		}
	}
	if len(wantGrants) != len(AllPermissions()) {
		t.Errorf("wantGrants has %d rows, AllPermissions %d", len(wantGrants), len(AllPermissions()))
	}
}

func TestPermissionsOf_GrantsNothingOutsideTheTable(t *testing.T) {
	t.Parallel()

	// The test above walks AllPermissions, which is the owner's list. This one
	// walks every role's own list, so a permission given only to admin or
	// staff (and forgotten for the owner) still fails here.
	for _, role := range allRoles {
		for _, perm := range PermissionsOf(role) {
			if !slices.Contains(wantGrants[perm], role) {
				t.Errorf("%s grants %s, which wantGrants does not list for it", role, perm)
			}
			if !slices.Contains(AllPermissions(), perm) {
				t.Errorf("%s grants %s, which the owner lacks", role, perm)
			}
		}
	}
}

func TestAllows_ViewerOnlyReads(t *testing.T) {
	t.Parallel()

	got := PermissionsOf(shared.RoleViewer)
	want := []Permission{PermAdsRead, PermCatalogRead, PermOrderRead, PermSettingsRead}
	if !slices.Equal(got, want) {
		t.Errorf("viewer permissions = %v, want %v", got, want)
	}
}

// Costs and margins are the owner's only: no other role, and no role
// outside the table, sees them (ADR 0025; docs/product/design-document.md,
// Screens: "cost and margin visible only to the owner").
func TestSeesCosts_OwnerOnly(t *testing.T) {
	t.Parallel()

	cases := map[shared.Role]bool{
		shared.RoleOwner:      true,
		shared.RoleAdmin:      false,
		shared.RoleStaff:      false,
		shared.RoleViewer:     false,
		shared.Role("client"): false,
		shared.Role(""):       false,
	}
	for role, want := range cases {
		t.Run(string(role), func(t *testing.T) {
			t.Parallel()

			if got := SeesCosts(role); got != want {
				t.Errorf("SeesCosts(%q) = %v, want %v", role, got, want)
			}
		})
	}
}

func TestAllows_UnknownRoleOrPermissionGrantsNothing(t *testing.T) {
	t.Parallel()

	if Allows(shared.Role("client"), PermOrderRead) || Allows("", PermOrderRead) {
		t.Error("a role outside the table was granted a permission")
	}
	if Allows(shared.RoleOwner, Permission("order:delete")) {
		t.Error("an unknown permission was granted")
	}
	if PermissionsOf(shared.Role("client")) != nil {
		t.Error("PermissionsOf an unknown role is not nil")
	}
}

func TestPermissionsOf_IsSortedAndSafeToModify(t *testing.T) {
	t.Parallel()

	first := PermissionsOf(shared.RoleAdmin)
	if !slices.IsSorted(first) {
		t.Errorf("PermissionsOf(admin) = %v, not sorted", first)
	}
	first[0] = "tampered"
	if PermissionsOf(shared.RoleAdmin)[0] == "tampered" {
		t.Error("PermissionsOf returned shared state")
	}
}

func TestAllPermissions_SortedAndUnique(t *testing.T) {
	t.Parallel()

	all := AllPermissions()
	if !slices.IsSorted(all) || len(slices.Compact(slices.Clone(all))) != len(all) {
		t.Errorf("AllPermissions() = %v", all)
	}
}

// TestGrantsOf_WritersAlsoWriteOrders pins an invariant milestone 6 relies
// on: Compras, Receber itens and the production board save orders, and
// saving an order may hold or release stock, which asks for order:write
// (docs/plans/m6-code-design.md, section 1.2).
func TestGrantsOf_WritersAlsoWriteOrders(t *testing.T) {
	t.Parallel()
	for _, role := range allRoles {
		for _, perm := range []Permission{PermProductionWrite, PermReceivingWrite, PermPurchaseWrite} {
			if Allows(role, perm) && !Allows(role, PermOrderWrite) {
				t.Errorf("%s holds %s but not %s", role, perm, PermOrderWrite)
			}
		}
	}
}

func TestSeesDocument_OwnerAndAdminOnly(t *testing.T) {
	t.Parallel()
	for role, want := range map[shared.Role]bool{
		shared.RoleOwner: true, shared.RoleAdmin: true, shared.RoleStaff: false, shared.RoleViewer: false, "": false,
	} {
		if got := SeesDocument(role); got != want {
			t.Errorf("SeesDocument(%q) = %v, want %v", role, got, want)
		}
	}
}
