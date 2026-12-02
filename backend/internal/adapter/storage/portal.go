package storage

import (
	"context"
	"errors"
	"fmt"
	"time"

	appcatalog "github.com/bergsantana/encomendo/backend/internal/app/catalog"
	appportal "github.com/bergsantana/encomendo/backend/internal/app/portal"
)

// PortalStore implements appportal.PhotoStore, the store's logo and cover,
// on the same bucket as catalog photos: uploads staged under uploads/ and
// promoted once the page records them (ADR 0028), under the keys the portal
// issues, t/{tenant}/portal/{logo|cover|footer}/{photo}. It only maps the S3
// adapter's types and errors to the portal's, which may not import
// app/catalog.
type PortalStore struct{ s *S3 }

var _ appportal.PhotoStore = PortalStore{}

// NewPortalStore returns the logo and cover store over s.
func NewPortalStore(s *S3) PortalStore { return PortalStore{s: s} }

// SignGet implements appportal.PhotoStore.
func (p PortalStore) SignGet(ctx context.Context, key string, ttl time.Duration) (string, time.Time, error) {
	url, exp, err := p.s.SignGet(ctx, key, ttl)
	return url, exp, portalErr(err)
}

// PresignPut implements appportal.PhotoStore.
func (p PortalStore) PresignPut(ctx context.Context, key, contentType string, ttl time.Duration) (appportal.SignedUpload, error) {
	u, err := p.s.PresignPut(ctx, key, contentType, ttl)
	if err != nil {
		return appportal.SignedUpload{}, portalErr(err)
	}
	return appportal.SignedUpload{URL: u.URL, Method: u.Method, Headers: u.Headers, ExpiresAt: u.ExpiresAt}, nil
}

// Stat implements appportal.PhotoStore.
func (p PortalStore) Stat(ctx context.Context, key string) (appportal.ObjectInfo, error) {
	info, err := p.s.Stat(ctx, key)
	if err != nil {
		return appportal.ObjectInfo{}, portalErr(err)
	}
	return appportal.ObjectInfo{Size: info.Size, ETag: info.ETag}, nil
}

// Head implements appportal.PhotoStore.
func (p PortalStore) Head(ctx context.Context, key, etag string, n int) ([]byte, error) {
	b, err := p.s.Head(ctx, key, etag, n)
	return b, portalErr(err)
}

// DeleteUpload implements appportal.PhotoStore.
func (p PortalStore) DeleteUpload(ctx context.Context, key string) error {
	return portalErr(p.s.DeleteUpload(ctx, key))
}

// Promote implements appportal.PhotoStore.
func (p PortalStore) Promote(ctx context.Context, key, etag, contentType string) error {
	return portalErr(p.s.Promote(ctx, key, etag, contentType))
}

// Delete implements appportal.PhotoStore.
func (p PortalStore) Delete(ctx context.Context, key string) error {
	return portalErr(p.s.Delete(ctx, key))
}

// ReportOrphan implements appportal.PhotoStore.
func (p PortalStore) ReportOrphan(ctx context.Context, key string) { p.s.ReportOrphan(ctx, key) }

// portalErr maps the S3 adapter's named refusals to the portal's; every
// other error (shared.ErrUnavailable and the rest) passes through.
func portalErr(err error) error {
	switch {
	case err == nil:
		return nil
	case errors.Is(err, appcatalog.ErrObjectMissing):
		return fmt.Errorf("%w (%w)", appportal.ErrObjectMissing, err)
	case errors.Is(err, appcatalog.ErrObjectChanged):
		return fmt.Errorf("%w (%w)", appportal.ErrObjectChanged, err)
	default:
		return err
	}
}
