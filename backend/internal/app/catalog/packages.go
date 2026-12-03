package catalog

import (
	"context"
	"errors"
	"fmt"
	"slices"

	"github.com/bergsantana/encomendo/backend/internal/app/shared/authz"
	"github.com/bergsantana/encomendo/backend/internal/domain/catalog"
	"github.com/bergsantana/encomendo/backend/internal/domain/identity"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
	"github.com/bergsantana/encomendo/backend/internal/domain/shipping"
)

// Packages holds the "Peso e medidas" (ADR 0038) of some items and kits: an
// entry exists only for a product that has a package. It carries nothing
// else of the catalog, so it can be handed to the order and shipping side
// without a price, a cost or a supplier.
type Packages struct {
	Items map[shared.ItemID]shipping.Package
	Kits  map[shared.KitID]shipping.Package
}

func newPackages() Packages {
	return Packages{Items: map[shared.ItemID]shipping.Package{}, Kits: map[shared.KitID]shipping.Package{}}
}

// Packages returns the current package of each of the items and kits in the
// lists that has one, for a quote or a label (order:write). An item or kit
// the store does not have, or that has no package, is absent: the quote then
// names the product that "Sem peso e medidas" lacks. Archived products are
// read too, since an old order may still hold one. The read is never cached.
func (s *Service) Packages(ctx context.Context, items []shared.ItemID, kits []shared.KitID) (Packages, error) {
	by, err := authz.Require(ctx, identity.PermOrderWrite)
	if err != nil {
		return Packages{}, err
	}
	out := newPackages()
	err = s.tx.WithinTx(ctx, func(ctx context.Context) error {
		if err := s.itemPackages(ctx, by.TenantID(), items, out); err != nil {
			return err
		}
		return s.kitPackages(ctx, by.TenantID(), kits, out)
	})
	return out, err
}

func (s *Service) itemPackages(ctx context.Context, tenant shared.TenantID, ids []shared.ItemID, out Packages) error {
	for _, id := range ids {
		it, err := s.items.ByID(ctx, tenant, id)
		if errors.Is(err, catalog.ErrItemNotFound) {
			continue
		}
		if err != nil {
			return fmt.Errorf("read item %s: %w", id, err)
		}
		if p, ok := it.Package(); ok {
			out.Items[id] = p
		}
	}
	return nil
}

func (s *Service) kitPackages(ctx context.Context, tenant shared.TenantID, ids []shared.KitID, out Packages) error {
	for _, id := range ids {
		k, err := s.kits.ByID(ctx, tenant, id)
		if errors.Is(err, catalog.ErrKitNotFound) {
			continue
		}
		if err != nil {
			return fmt.Errorf("read kit %s: %w", id, err)
		}
		if p, ok := k.Package(); ok {
			out.Kits[id] = p
		}
	}
	return nil
}

// StorePackages is Packages for the store page's scope (authz.RequireStore):
// the items through Items.PublicFacts and the kits through Kits.Published,
// which never read a staff-only table. A product not on the page is absent,
// as one with no package is. The packages feed the shipping quote only; no
// store page view carries them.
func (s *Service) StorePackages(ctx context.Context, items []shared.ItemID, kits []shared.KitID) (Packages, error) {
	caller, err := authz.RequireStore(ctx)
	if err != nil {
		return Packages{}, err
	}
	out := newPackages()
	err = s.tx.WithinTx(ctx, func(ctx context.Context) error {
		if err := s.publicItemPackages(ctx, caller.Tenant, items, out); err != nil {
			return err
		}
		return s.publishedKitPackages(ctx, caller.Tenant, kits, out)
	})
	return out, err
}

func (s *Service) publicItemPackages(ctx context.Context, tenant shared.TenantID, items []shared.ItemID, out Packages) error {
	ids := distinctItemIDs(items)
	if len(ids) == 0 {
		return nil
	}
	facts, err := s.items.PublicFacts(ctx, tenant, ids)
	if err != nil {
		return fmt.Errorf("read public item facts: %w", err)
	}
	for _, f := range facts {
		if f.Published && !f.Facts.Archived && f.Facts.Package != nil {
			out.Items[f.ID] = *f.Facts.Package
		}
	}
	return nil
}

func (s *Service) publishedKitPackages(ctx context.Context, tenant shared.TenantID, kits []shared.KitID, out Packages) error {
	if len(kits) == 0 {
		return nil
	}
	published, err := s.kits.Published(ctx, tenant)
	if err != nil {
		return fmt.Errorf("list published kits: %w", err)
	}
	for _, k := range published {
		if p, ok := k.Package(); ok && slices.Contains(kits, k.ID()) {
			out.Kits[k.ID()] = p
		}
	}
	return nil
}
