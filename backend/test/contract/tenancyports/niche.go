package tenancyports

import (
	"context"
	"errors"
	"testing"

	appshared "github.com/bergsantana/encomendo/backend/internal/app/shared"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// nicheSet: SetNiche stores a template key in a staff scope of the store
// (ADR 0033), refuses a key that names no template, and writes nothing in
// another store, a scope with no user or the store page's.
func nicheSet(t *testing.T, h Harness) {
	tn, owner := h.store(t, "Alta RPM")
	other, _ := h.store(t, "Outra Loja")
	staff := appshared.Scope{TenantID: tn.ID(), UserID: owner}
	set := func(s appshared.Scope, tenant shared.TenantID, key string) error {
		return h.try(s, func(ctx context.Context) error { return h.Tenants.SetNiche(ctx, tenant, key) })
	}
	if err := set(staff, tn.ID(), "motos"); err != nil || h.Niche(t, tn.ID()) != "motos" {
		t.Fatalf("niche = %q (%v), want motos", h.Niche(t, tn.ID()), err)
	}
	if err := set(staff, tn.ID(), "padaria"); !errors.Is(err, shared.ErrInvalid) {
		t.Errorf("a key with no template: %v, want ErrInvalid", err)
	}
	if err := set(staff, other.ID(), "solar"); err == nil {
		t.Error("another store's niche was set")
	}
	for name, s := range map[string]appshared.Scope{
		"no user": {TenantID: tn.ID()}, "the store page": {TenantID: tn.ID(), Store: true},
	} {
		if err := set(s, tn.ID(), "solar"); err == nil {
			t.Errorf("%s set the niche", name)
		}
	}
	if h.Niche(t, tn.ID()) != "motos" || h.Niche(t, other.ID()) != "" {
		t.Errorf("niches = %q and %q after the refusals, want motos and none", h.Niche(t, tn.ID()), h.Niche(t, other.ID()))
	}
}
