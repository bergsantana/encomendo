package portal

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/bergsantana/encomendo/backend/internal/domain/catalog"
	"github.com/bergsantana/encomendo/backend/internal/domain/portal"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// uploadURLTTL is how long a signed upload URL works, as the catalog's
// (plan 3.9): enough to send 10 MB over a slow phone line, short enough that
// a leaked URL dies.
const uploadURLTTL = 5 * time.Minute

const (
	fieldContentType = "contentType"
	// The wording of docs/product/design-document.md, "Catálogo".
	msgPhotoType = "Use uma foto JPEG, PNG ou WebP."
)

// RequestPhotoUpload signs an upload of the store's logo, cover or footer
// photo: a key the server picks, t/{store}/portal/{slot}/{new id}, and a PUT
// URL valid for 5 minutes with the content type bound (ADR 0028). It needs portal:write and
// returns a ValidationError on "contentType" for a type other than JPEG,
// PNG or WebP. Nothing is recorded until SetPhoto.
func (s *Service) RequestPhotoUpload(ctx context.Context, slot portal.PhotoSlot, in UploadRequest) (UploadTicket, error) {
	by, err := writer(ctx)
	if err != nil {
		return UploadTicket{}, err
	}
	if _, err := portal.ParsePhotoSlot(string(slot)); err != nil {
		return UploadTicket{}, err
	}
	if !catalog.IsPhotoType(in.ContentType) {
		return UploadTicket{}, shared.NewValidationError(shared.FieldError{Field: fieldContentType, Message: msgPhotoType})
	}
	key := portal.PortalPhotoKey(by.TenantID(), slot, shared.PhotoID(s.ids.NewID()))
	up, err := s.photos.PresignPut(ctx, key, in.ContentType, uploadURLTTL)
	if err != nil {
		return UploadTicket{}, fmt.Errorf("sign photo upload: %w", err)
	}
	return UploadTicket{Key: key, URL: up.URL, Method: up.Method, Headers: up.Headers, ExpiresAt: up.ExpiresAt}, nil
}

// SetPhoto confirms the upload at in.Key as the photo of in.Slot, or removes
// the photo when in.Key is nil. It needs portal:write. The photo it replaces
// is deleted once the change commits.
//
// Confirming runs in this order, as the catalog's ConfirmPhoto does (plan
// 3.9, ADR 0025):
//
//  1. the key must be exactly this store's key for this slot, else
//     portal.ErrInvalidPhotoKey (400 photo_not_uploaded), and storage is
//     never touched;
//  2. a key that is already the slot's photo answers the settings as they
//     are, so a retried confirm is no version conflict;
//  3. the upload must exist (catalog.ErrPhotoNotUploaded), be 1 byte to 10
//     MB and a JPEG, PNG or WebP by its first bytes; otherwise it is
//     deleted and the error is catalog.ErrPhotoInvalid;
//  4. the settings are saved and the upload promoted in one transaction.
//
// It also returns shared.ErrVersionConflict.
func (s *Service) SetPhoto(ctx context.Context, in PhotoInput) (StorefrontView, error) {
	by, err := writer(ctx)
	if err != nil {
		return StorefrontView{}, err
	}
	if _, err := portal.ParsePhotoSlot(string(in.Slot)); err != nil {
		return StorefrontView{}, err
	}
	if in.Key == nil {
		return s.removePhoto(ctx, by.TenantID(), in)
	}
	return s.confirmPhoto(ctx, by.TenantID(), in.Slot, *in.Key, in.Version)
}

func (s *Service) removePhoto(ctx context.Context, tenant shared.TenantID, in PhotoInput) (StorefrontView, error) {
	var old string
	view, err := s.mutate(ctx, tenant, in.Version, func(_ context.Context, sf *portal.Storefront) error {
		old, _ = sf.PhotoKey(in.Slot)
		sf.RemovePhoto(in.Slot)
		return nil
	}, nil)
	if err != nil {
		return StorefrontView{}, err
	}
	s.discard(ctx, old, "")
	return view, nil
}

func (s *Service) confirmPhoto(ctx context.Context, tenant shared.TenantID, slot portal.PhotoSlot, key string, version int) (StorefrontView, error) {
	if _, err := portal.ParsePortalPhotoKey(key, tenant, slot); err != nil {
		return StorefrontView{}, err
	}
	if view, done, err := s.alreadySet(ctx, tenant, slot, key); done || err != nil {
		return view, err
	}
	info, contentType, err := s.checkUpload(ctx, key)
	if err != nil {
		return StorefrontView{}, err
	}
	var old string
	var promoted bool
	view, err := s.mutate(ctx, tenant, version, func(_ context.Context, sf *portal.Storefront) error {
		old, _ = sf.PhotoKey(slot)
		return sf.SetPhoto(slot, key)
	}, func(ctx context.Context) error {
		// Inside the transaction: if the copy fails, the settings do not
		// point at a missing object.
		err := s.photos.Promote(ctx, key, info.ETag, contentType)
		promoted = mayHaveCopied(err)
		return storageError("promote the upload", err)
	})
	if err != nil {
		if promoted {
			// The object may sit at the photo's key with no settings
			// pointing at it, where no lifecycle rule reaches (ADR 0028).
			s.photos.ReportOrphan(ctx, key)
		}
		return StorefrontView{}, err
	}
	s.discard(ctx, old, key)
	return view, nil
}

// alreadySet answers a repeated confirm: the settings as they are, when key
// is already the photo of slot.
func (s *Service) alreadySet(ctx context.Context, tenant shared.TenantID, slot portal.PhotoSlot, key string) (StorefrontView, bool, error) {
	var view StorefrontView
	var done bool
	err := s.tx.WithinTx(ctx, func(ctx context.Context) error {
		sf, err := s.repo.Get(ctx, tenant)
		if err != nil {
			return fmt.Errorf("load storefront: %w", err)
		}
		if cur, ok := sf.PhotoKey(slot); !ok || cur != key {
			return nil
		}
		done = true
		view, err = s.view(ctx, sf, sf.Version())
		return err
	})
	return view, done, err
}

// checkUpload checks the staged upload at key and returns it with its
// sniffed content type. Only an upload that passed the key check gets here,
// so only such an upload is ever deleted (ADR 0025).
func (s *Service) checkUpload(ctx context.Context, key string) (ObjectInfo, string, error) {
	info, err := s.photos.Stat(ctx, key)
	if err != nil {
		return ObjectInfo{}, "", storageError("read the upload", err)
	}
	if info.Size < 1 || info.Size > catalog.MaxPhotoBytes {
		return ObjectInfo{}, "", s.refuseUpload(ctx, key, fmt.Errorf("upload of %d bytes: %w", info.Size, catalog.ErrPhotoInvalid))
	}
	head, err := s.photos.Head(ctx, key, info.ETag, catalog.SniffLen)
	if err != nil {
		return ObjectInfo{}, "", storageError("read the upload's first bytes", err)
	}
	contentType, ok := catalog.SniffPhotoType(head)
	if !ok {
		return ObjectInfo{}, "", s.refuseUpload(ctx, key, fmt.Errorf("upload is not JPEG, PNG or WebP: %w", catalog.ErrPhotoInvalid))
	}
	return info, contentType, nil
}

// refuseUpload deletes a refused upload and returns why it was refused.
func (s *Service) refuseUpload(ctx context.Context, key string, why error) error {
	// A failed delete must not turn the refusal into a 503: the bucket's
	// lifecycle rule removes the upload within a day anyway (ADR 0024), and
	// the adapter logs the failure.
	_ = s.photos.DeleteUpload(ctx, key)
	return why
}

// discard removes the object of a photo that left the settings, unless it is
// keep, which is the one that just replaced it. It runs after the commit and
// never fails the write: the settings no longer point at the object, and the
// adapter logs a delete that fails, for an operator.
func (s *Service) discard(ctx context.Context, key, keep string) {
	if key == "" || key == keep {
		return
	}
	// The staged upload goes too, so a stale confirm of the old key cannot
	// bring the photo back from staging.
	_ = s.photos.DeleteUpload(ctx, key)
	_ = s.photos.Delete(ctx, key)
}

// mayHaveCopied reports whether a Promote that returned err may have left an
// object at the photo's key: always but for a refusal before the copy.
func mayHaveCopied(err error) bool {
	return !errors.Is(err, ErrObjectMissing) && !errors.Is(err, ErrObjectChanged)
}

// storageError maps the storage port's refusals to the contract's answer: an
// upload that is missing, or was replaced after it was checked, is
// catalog.ErrPhotoNotUploaded ("A foto não foi enviada. Tente de novo.").
// Every other failure is wrapped as it is, so an outage stays a 503.
func storageError(doing string, err error) error {
	switch {
	case err == nil:
		return nil
	case errors.Is(err, ErrObjectMissing), errors.Is(err, ErrObjectChanged):
		return fmt.Errorf("%s: %w", doing, catalog.ErrPhotoNotUploaded)
	default:
		return fmt.Errorf("%s: %w", doing, err)
	}
}
