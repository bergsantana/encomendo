package catalog

import (
	"context"
	"fmt"

	appshared "github.com/bergsantana/encomendo/backend/internal/app/shared"
	"github.com/bergsantana/encomendo/backend/internal/domain/catalog"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// PreviewPhotoURLs returns a signed read URL for each of ids, for the page
// builder's preview. The store page reads a photo through
// /api/v1/store/photos/{id}, which only exists on a store host; the builder
// runs on the admin host, so it gets the same URLs the admin catalog screens
// get (PhotoView), signed for photoURLTTL. It needs catalog:read, like the
// admin catalog reads, and returns shared.ErrUnauthenticated or
// shared.ErrForbidden for a caller without it, and authz.ErrTenantRequired
// with no store selected.
//
// It answers for what the store page shows and nothing more: a photo of a
// published item or kit that is not archived, found in the same cached
// StoreCatalog as StorePhoto, with its key rebuilt from the tenant, owner
// and id (never read from storage). An id that is unknown, another store's,
// or the photo of a draft or archived item is left out of the map, so the
// preview is no oracle for what the store has not published. The URLs are
// for the staff member who asked and are never cached.
func (s *Service) PreviewPhotoURLs(ctx context.Context, ids []shared.PhotoID) (map[shared.PhotoID]string, error) {
	if _, err := reader(ctx); err != nil {
		return nil, err
	}
	out := make(map[shared.PhotoID]string, len(ids))
	if len(ids) == 0 {
		return out, nil
	}
	c, err := s.PublicCatalog(ctx)
	if err != nil {
		return nil, err
	}
	// reader accepted the scope, so it has a tenant.
	keys := publishedPhotoKeys(appshared.ScopeFrom(ctx).TenantID, c)
	for _, id := range ids {
		key, ok := keys[id]
		if !ok {
			continue
		}
		url, _, err := s.storage.SignGet(ctx, key, photoURLTTL)
		if err != nil {
			return nil, fmt.Errorf("sign preview photo %s: %w", id, err)
		}
		out[id] = url
	}
	return out, nil
}

// publishedPhotoKeys maps every photo of the published catalog to its key.
func publishedPhotoKeys(tenant shared.TenantID, c StoreCatalog) map[shared.PhotoID]string {
	keys := make(map[shared.PhotoID]string)
	for _, it := range c.Items {
		for _, p := range it.Photos {
			keys[p.ID] = catalog.PhotoKey(tenant, catalog.ItemPhotos(it.ID), p.ID)
		}
	}
	for _, k := range c.Kits {
		for _, p := range k.Photos {
			keys[p.ID] = catalog.PhotoKey(tenant, catalog.KitPhotos(k.ID), p.ID)
		}
	}
	return keys
}
