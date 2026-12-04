package storage

import (
	"context"
	"fmt"
	"io"
	"strings"
	"time"

	"github.com/minio/minio-go/v7"

	appads "github.com/bergsantana/encomendo/backend/internal/app/ads"
	appshared "github.com/bergsantana/encomendo/backend/internal/app/shared"
	"github.com/bergsantana/encomendo/backend/internal/domain/catalog"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// AdPhotos implements appads.Photos: it reads the promoted catalog photos
// and the store page's cover (never a staged upload), to send one to Meta
// as an ad's photo, and signs a read of one for the ad's page (ADR 0043,
// phase 2). The keys come from the catalog and the portal, in the store's
// own scope.
type AdPhotos struct{ s *S3 }

var _ appads.Photos = AdPhotos{}

// NewAdPhotos returns the ad photo reader over s.
func NewAdPhotos(s *S3) AdPhotos { return AdPhotos{s: s} }

// ownKey refuses a key outside the scope's store (t/{tenant}/...): every
// key comes from the store's own catalog or page, and a caller's bug must
// never read or sign another store's object.
func ownKey(ctx context.Context, key string) error {
	tenant := appshared.ScopeFrom(ctx).TenantID
	if tenant.IsZero() || !strings.HasPrefix(key, "t/"+tenant.String()+"/") {
		return fmt.Errorf("storage: the photo %s is not the store's: %w", key, shared.ErrForbidden)
	}
	return nil
}

// Read implements appads.Photos: the whole object of the scope's store,
// refused past the 10 MB any stored photo is held to (ADR 0024).
func (a AdPhotos) Read(ctx context.Context, key string) ([]byte, error) {
	if err := ownKey(ctx, key); err != nil {
		return nil, err
	}
	bctx, cancel := a.s.bounded(ctx)
	defer cancel()
	obj, err := a.s.api.GetObject(bctx, a.s.bucket, key, minio.GetObjectOptions{})
	if err != nil {
		return nil, refusal("read the photo", key, err)
	}
	defer func() { _ = obj.Close() }() // a read-only body; nothing to flush
	data, err := io.ReadAll(io.LimitReader(obj, catalog.MaxPhotoBytes+1))
	if err != nil {
		return nil, refusal("read the photo", key, err)
	}
	if len(data) > catalog.MaxPhotoBytes {
		return nil, fmt.Errorf("storage: the photo %s is larger than 10 MB: %w", key, catalog.ErrPhotoInvalid)
	}
	return data, nil
}

// SignGet implements appads.Photos, for an object of the scope's store.
func (a AdPhotos) SignGet(ctx context.Context, key string, ttl time.Duration) (string, time.Time, error) {
	if err := ownKey(ctx, key); err != nil {
		return "", time.Time{}, err
	}
	return a.s.SignGet(ctx, key, ttl)
}
