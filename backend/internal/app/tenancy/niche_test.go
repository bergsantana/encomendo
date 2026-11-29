package tenancy_test

import (
	"context"
	"errors"
	"testing"

	appshared "github.com/bergsantana/encomendo/backend/internal/app/shared"
	"github.com/bergsantana/encomendo/backend/internal/domain/portal"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// TestSetNiche_OwnerAndAdmin: "Usar este modelo" stores the template as the
// store's niche for an owner or an admin (portal:write), never for staff, a
// viewer or the store page, and a key that names no template is refused.
func TestSetNiche_OwnerAndAdmin(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	store, owner := h.newStore(t, "altarpm")
	admin := h.user(t, "Bia", "bia@example.com")
	h.join(t, store, admin, shared.RoleAdmin)

	if err := h.svc.SetNiche(as(t, owner, store, shared.RoleOwner), "motos"); err != nil || h.store.Niche(store) != "motos" {
		t.Fatalf("owner: niche %q, %v", h.store.Niche(store), err)
	}
	if err := h.svc.SetNiche(as(t, admin, store, shared.RoleAdmin), "solar"); err != nil || h.store.Niche(store) != "solar" {
		t.Errorf("admin: niche %q, %v", h.store.Niche(store), err)
	}
	for _, role := range []shared.Role{shared.RoleStaff, shared.RoleViewer} {
		member := h.user(t, string(role), string(role)+"@example.com")
		h.join(t, store, member, role)
		if err := h.svc.SetNiche(as(t, member, store, role), "moveis"); !errors.Is(err, shared.ErrForbidden) {
			t.Errorf("%s: %v, want forbidden", role, err)
		}
	}
	page := appshared.WithScope(context.Background(), appshared.Scope{TenantID: store, Store: true})
	if err := h.svc.SetNiche(page, "moveis"); !errors.Is(err, shared.ErrUnauthenticated) {
		t.Errorf("the store page: %v, want ErrUnauthenticated (no staff caller)", err)
	}
	ctx := as(t, owner, store, shared.RoleOwner)
	if err := h.svc.SetNiche(ctx, "Motos!"); !errors.Is(err, portal.ErrInvalidTemplate) {
		t.Errorf("malformed key: %v, want ErrInvalidTemplate", err)
	}
	if err := h.svc.SetNiche(ctx, "padaria"); !errors.Is(err, shared.ErrInvalid) {
		t.Errorf("unknown template: %v, want ErrInvalid", err)
	}
	if h.store.Niche(store) != "solar" {
		t.Errorf("niche = %q after refusals, want solar", h.store.Niche(store))
	}
}
