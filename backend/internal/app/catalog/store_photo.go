package catalog

import (
	"context"
	"fmt"

	appshared "github.com/bergsantana/encomendo/backend/internal/app/shared"
	"github.com/bergsantana/encomendo/backend/internal/domain/catalog"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// StorePhoto returns the storage key of a photo the store page may show: a
// photo of a published item or kit that is not archived, found in the cached
// StoreCatalog, so a request costs no query (ADR 0033, Photos). It needs
// only a tenant in the scope, as PublicCatalog does, and returns that
// method's scope errors.
//
// Anything else is catalog.ErrPhotoNotFound, the same answer for a photo that
// does not exist, that belongs to an unpublished or archived item or kit, to
// another store, or that is a receipt photo (which is no catalog photo at
// all): the endpoint is no oracle for what the store keeps private. The
// store's logo and cover are the portal's.
//
// The key is rebuilt from the owner and the id, never read from storage or
// the cache: a stored photo's key is exactly that (0008_catalog's check).
func (s *Service) StorePhoto(ctx context.Context, id shared.PhotoID) (string, error) {
	c, err := s.PublicCatalog(ctx)
	if err != nil {
		return "", err
	}
	// PublicCatalog accepted the scope, so it has a tenant.
	tenant := appshared.ScopeFrom(ctx).TenantID
	for _, it := range c.Items {
		if hasPhoto(it.Photos, id) {
			return catalog.PhotoKey(tenant, catalog.ItemPhotos(it.ID), id), nil
		}
	}
	for _, k := range c.Kits {
		if hasPhoto(k.Photos, id) {
			return catalog.PhotoKey(tenant, catalog.KitPhotos(k.ID), id), nil
		}
	}
	return "", fmt.Errorf("store photo %s: %w", id, catalog.ErrPhotoNotFound)
}

func hasPhoto(refs []StorePhotoRef, id shared.PhotoID) bool {
	for _, r := range refs {
		if r.ID == id {
			return true
		}
	}
	return false
}
