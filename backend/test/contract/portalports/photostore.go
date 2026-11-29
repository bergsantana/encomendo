package portalports

import (
	"bytes"
	"context"
	"errors"
	"testing"
	"time"

	appportal "github.com/bergsantana/encomendo/backend/internal/app/portal"
	"github.com/bergsantana/encomendo/backend/internal/domain/portal"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// PhotoStoreHarness is the logo and cover store with what its suite needs:
// staging an upload as an app does, and reading a promoted photo back.
type PhotoStoreHarness struct {
	Store appportal.PhotoStore
	// Upload stages data at key as an app's signed PUT does, a new version
	// each time.
	Upload func(t *testing.T, key, contentType string, data []byte)
	// Read returns the promoted photo at key and its stored content type,
	// and false when there is none.
	Read func(t *testing.T, key string) ([]byte, string, bool)
	// NewID returns a fresh id, for keys no other case uses.
	NewID func() shared.ID
}

// RunPhotoStoreContract checks appportal.PhotoStore (ADR 0028) under the
// portal's own keys, t/{tenant}/portal/{slot}/{photo}: the staging place
// and the photo's place, ETag-bound reads and promotions answered with the
// portal's errors, harmless repeats and deletes of missing objects.
func RunPhotoStoreContract(t *testing.T, newHarness func(t *testing.T) PhotoStoreHarness) {
	t.Run("a key nobody uploaded to is missing", func(t *testing.T) { photoMissing(t, newHarness(t)) })
	t.Run("an upload replaced after Stat is neither read nor promoted", func(t *testing.T) { photoReplaced(t, newHarness(t)) })
	t.Run("a promotion copies the checked upload, repeats, and deletes", func(t *testing.T) { photoPromote(t, newHarness(t)) })
	t.Run("signed URLs for upload and read", func(t *testing.T) { photoSigned(t, newHarness(t)) })
}

func (h PhotoStoreHarness) key(slot portal.PhotoSlot) string {
	return portal.PortalPhotoKey(shared.TenantID(h.NewID()), slot, shared.PhotoID(h.NewID()))
}

func logoBytes(n int, fill byte) []byte {
	b := bytes.Repeat([]byte{fill}, n)
	copy(b, []byte{0x89, 'P', 'N', 'G', '\r', '\n', 0x1a, '\n'})
	return b
}

func photoMissing(t *testing.T, h PhotoStoreHarness) {
	ctx, key := context.Background(), h.key(portal.SlotLogo)
	if _, err := h.Store.Stat(ctx, key); !errors.Is(err, appportal.ErrObjectMissing) {
		t.Errorf("Stat = %v, want ErrObjectMissing", err)
	}
	if _, err := h.Store.Head(ctx, key, "abc", 16); !errors.Is(err, appportal.ErrObjectMissing) {
		t.Errorf("Head = %v, want ErrObjectMissing", err)
	}
	if err := h.Store.Promote(ctx, key, "abc", "image/png"); !errors.Is(err, appportal.ErrObjectMissing) {
		t.Errorf("Promote = %v, want ErrObjectMissing", err)
	}
	if err := h.Store.DeleteUpload(ctx, key); err != nil {
		t.Errorf("DeleteUpload of nothing = %v, want nil", err)
	}
	if err := h.Store.Delete(ctx, key); err != nil {
		t.Errorf("Delete of nothing = %v, want nil", err)
	}
	h.Store.ReportOrphan(ctx, key) // never fails
}

func photoReplaced(t *testing.T, h PhotoStoreHarness) {
	ctx, key := context.Background(), h.key(portal.SlotCover)
	h.Upload(t, key, "image/png", logoBytes(1000, 0x41))
	info, err := h.Store.Stat(ctx, key)
	if err != nil || info.Size != 1000 || info.ETag == "" {
		t.Fatalf("Stat = %+v, %v", info, err)
	}
	h.Upload(t, key, "image/png", []byte("trocado depois da checagem"))
	if _, err := h.Store.Head(ctx, key, info.ETag, 16); !errors.Is(err, appportal.ErrObjectChanged) {
		t.Errorf("Head at the old ETag = %v, want ErrObjectChanged", err)
	}
	if err := h.Store.Promote(ctx, key, info.ETag, "image/png"); !errors.Is(err, appportal.ErrObjectChanged) {
		t.Errorf("Promote at the old ETag = %v, want ErrObjectChanged", err)
	}
	if _, _, ok := h.Read(t, key); ok {
		t.Error("the replaced upload was promoted")
	}
}

func photoPromote(t *testing.T, h PhotoStoreHarness) {
	ctx, key := context.Background(), h.key(portal.SlotLogo)
	data := logoBytes(3000, 0x42)
	h.Upload(t, key, "image/jpeg", data)
	info, err := h.Store.Stat(ctx, key)
	if err != nil {
		t.Fatal(err)
	}
	head, err := h.Store.Head(ctx, key, info.ETag, 8)
	if err != nil || !bytes.Equal(head, data[:8]) {
		t.Errorf("Head = %x, %v", head, err)
	}
	for i := range 2 {
		if err := h.Store.Promote(ctx, key, info.ETag, "image/png"); err != nil {
			t.Fatalf("Promote %d: %v", i+1, err)
		}
	}
	got, ct, ok := h.Read(t, key)
	if !ok || !bytes.Equal(got, data) || ct != "image/png" {
		t.Errorf("photo = %v, %d bytes, %q; want the upload as image/png", ok, len(got), ct)
	}
	if err := h.Store.DeleteUpload(ctx, key); err != nil {
		t.Fatal(err)
	}
	if _, _, ok := h.Read(t, key); !ok {
		t.Error("DeleteUpload removed the photo")
	}
	if err := h.Store.Delete(ctx, key); err != nil {
		t.Fatal(err)
	}
	if _, _, ok := h.Read(t, key); ok {
		t.Error("the photo outlived Delete")
	}
}

func photoSigned(t *testing.T, h PhotoStoreHarness) {
	ctx, key := context.Background(), h.key(portal.SlotLogo)
	up, err := h.Store.PresignPut(ctx, key, "image/png", 5*time.Minute)
	if err != nil || up.URL == "" || up.Method != "PUT" || up.Headers["Content-Type"] != "image/png" || up.ExpiresAt.IsZero() {
		t.Errorf("PresignPut = %+v, %v", up, err)
	}
	url, exp, err := h.Store.SignGet(ctx, key, 5*time.Minute)
	if err != nil || url == "" || exp.IsZero() {
		t.Errorf("SignGet = %q %v, %v", url, exp, err)
	}
}
