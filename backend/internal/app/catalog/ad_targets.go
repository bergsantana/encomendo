package catalog

import (
	"context"
	"errors"
	"fmt"

	"github.com/bergsantana/encomendo/backend/internal/domain/catalog"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// AdTarget is an item or a kit as an ad of the store needs it (ADR 0043):
// its current name, whether it is on the store page or archived, and its
// photos with their storage keys, in the catalog's order. It holds no price,
// cost or supplier.
type AdTarget struct {
	ID        shared.ID
	Kit       bool
	Name      string
	Published bool
	Archived  bool
	Photos    []AdPhoto
}

// AdPhoto is one photo of an AdTarget: its id and the key of its object.
type AdPhoto struct {
	ID  shared.PhotoID
	Key string
}

// AdTargets reads the items and kits the store's ads point at, in one
// transaction, for staff with catalog:read. An id the store has no row for
// is left out of the answer, so the caller tells "gone" from the answer;
// an archived one is answered with Archived set.
func (s *Service) AdTargets(ctx context.Context, items []shared.ItemID, kits []shared.KitID) ([]AdTarget, error) {
	by, err := reader(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]AdTarget, 0, len(items)+len(kits))
	err = s.tx.WithinTx(ctx, func(ctx context.Context) error {
		for _, id := range items {
			it, err := s.items.ByID(ctx, by.TenantID(), id)
			if errors.Is(err, shared.ErrNotFound) {
				continue
			}
			if err != nil {
				return fmt.Errorf("load item %s: %w", id, err)
			}
			out = append(out, AdTarget{ID: shared.ID(id), Name: it.Name(), Published: it.Published(), Archived: it.Archived(),
				Photos: adPhotos(it.Photos())})
		}
		for _, id := range kits {
			k, err := s.kits.ByID(ctx, by.TenantID(), id)
			if errors.Is(err, shared.ErrNotFound) {
				continue
			}
			if err != nil {
				return fmt.Errorf("load kit %s: %w", id, err)
			}
			out = append(out, AdTarget{ID: shared.ID(id), Kit: true, Name: k.Name(), Published: k.Published(), Archived: k.Archived(),
				Photos: adPhotos(k.Photos())})
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

func adPhotos(photos []catalog.Photo) []AdPhoto {
	out := make([]AdPhoto, 0, len(photos))
	for _, p := range photos {
		out = append(out, AdPhoto{ID: p.ID(), Key: p.Key()})
	}
	return out
}
