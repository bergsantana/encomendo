package portal_test

import (
	"errors"
	"slices"
	"testing"

	appportal "github.com/bergsantana/encomendo/backend/internal/app/portal"
	"github.com/bergsantana/encomendo/backend/internal/domain/catalog"
	"github.com/bergsantana/encomendo/backend/internal/domain/portal"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

var (
	jpegBytes = append([]byte{0xFF, 0xD8, 0xFF, 0xE0}, make([]byte, 64)...)
	textBytes = []byte("isto nao e uma foto")
)

// upload requests a signed upload for slot, as the builder does, and stages
// data at the key as the browser's PUT would.
func (h *harness) upload(t *testing.T, slot portal.PhotoSlot, data []byte) string {
	t.Helper()
	ticket, err := h.svc.RequestPhotoUpload(h.owner(t), slot, appportal.UploadRequest{ContentType: "image/jpeg"})
	if err != nil {
		t.Fatal(err)
	}
	h.storage.Upload(ticket.Key, "image/jpeg", data)
	return ticket.Key
}

func TestRequestPhotoUpload_SignsTheStoresOwnKey(t *testing.T) {
	t.Parallel()
	h := newHarness(t)

	ticket, err := h.svc.RequestPhotoUpload(h.admin(t), portal.SlotCover, appportal.UploadRequest{ContentType: "image/webp"})

	if err != nil {
		t.Fatal(err)
	}
	if _, err := portal.ParsePortalPhotoKey(ticket.Key, h.store1, portal.SlotCover); err != nil {
		t.Errorf("key %q is not the store's cover key: %v", ticket.Key, err)
	}
	if ticket.Method != "PUT" || ticket.Headers["Content-Type"] != "image/webp" || !ticket.ExpiresAt.Equal(start.Add(5*60e9)) {
		t.Errorf("ticket = %+v, want a PUT with the type bound, valid 5 minutes", ticket)
	}
	for name, in := range map[string]struct {
		slot portal.PhotoSlot
		typ  string
	}{"a gif": {portal.SlotLogo, "image/gif"}, "no type": {portal.SlotLogo, ""}} {
		if _, err := h.svc.RequestPhotoUpload(h.owner(t), in.slot, appportal.UploadRequest{ContentType: in.typ}); !errors.Is(err, shared.ErrInvalid) ||
			!slices.Equal(fieldsOf(t, err), []string{"contentType"}) {
			t.Errorf("%s: %v, want a ValidationError on contentType", name, err)
		}
	}
	if _, err := h.svc.RequestPhotoUpload(h.owner(t), "banner", appportal.UploadRequest{ContentType: "image/png"}); !errors.Is(err, shared.ErrInvalid) {
		t.Errorf("an unknown slot: %v, want ErrInvalid", err)
	}
}

func TestSetPhoto_ConfirmsPromotesAndShowsTheSignedURL(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	key := h.upload(t, portal.SlotLogo, jpegBytes)

	v, err := h.svc.SetPhoto(h.owner(t), appportal.PhotoInput{Slot: portal.SlotLogo, Key: &key, Version: 1})

	if err != nil {
		t.Fatal(err)
	}
	if v.Logo == nil || v.Logo.URL != "https://photos.test/"+key || !v.Logo.ExpiresAt.After(start) || v.Cover != nil || v.Version != 2 {
		t.Errorf("view = %+v, want the logo signed", v)
	}
	if data, ct, ok := h.storage.Promoted(key); !ok || ct != "image/jpeg" || len(data) != len(jpegBytes) {
		t.Errorf("promoted = %v, %q, %v", len(data), ct, ok)
	}
	// A retried confirm answers the settings as they are: no conflict.
	again, err := h.svc.SetPhoto(h.owner(t), appportal.PhotoInput{Slot: portal.SlotLogo, Key: &key, Version: 1})
	if err != nil || again.Version != 2 || again.Logo == nil {
		t.Errorf("a retry = %+v, %v; want the same settings", again, err)
	}
}

func TestSetPhoto_RefusesKeysThatAreNotTheStoresOwn(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	own := h.upload(t, portal.SlotLogo, jpegBytes)
	foreign := portal.PortalPhotoKey(h.store2, portal.SlotLogo, shared.PhotoID(h.ids.NewID()))
	h.storage.Upload(foreign, "image/jpeg", jpegBytes)
	item := catalog.PhotoKey(h.store1, catalog.ItemPhotos(shared.ItemID(h.ids.NewID())), shared.PhotoID(h.ids.NewID()))
	h.storage.Upload(item, "image/jpeg", jpegBytes)
	cases := map[string]struct {
		slot portal.PhotoSlot
		key  string
	}{
		"another store's key":      {portal.SlotLogo, foreign},
		"the other slot's key":     {portal.SlotCover, own},
		"a catalog photo's key":    {portal.SlotLogo, item},
		"a path out of the folder": {portal.SlotLogo, own + "/../x"},
		"an upper-case id":         {portal.SlotLogo, "t/" + h.store1.String() + "/portal/logo/ABC"},
		"an empty key":             {portal.SlotLogo, ""},
	}
	before := len(h.storage.Calls())
	for name, c := range cases {
		if _, err := h.svc.SetPhoto(h.owner(t), appportal.PhotoInput{Slot: c.slot, Key: &c.key, Version: 1}); !errors.Is(err, portal.ErrInvalidPhotoKey) || !errors.Is(err, shared.ErrInvalid) {
			t.Errorf("%s: %v, want ErrInvalidPhotoKey", name, err)
		}
	}
	// Product rule: a refused key is no oracle for other stores' objects; it
	// never reaches storage (ADR 0025).
	if got := h.storage.Calls(); len(got) != before {
		t.Errorf("storage calls after the refusals = %v", got[before:])
	}
}

func TestSetPhoto_RefusesWhatWasNotUploadedOrIsNotAPhoto(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	never := portal.PortalPhotoKey(h.store1, portal.SlotLogo, shared.PhotoID(h.ids.NewID()))
	text := h.upload(t, portal.SlotLogo, textBytes)
	empty := h.upload(t, portal.SlotCover, nil)

	if _, err := h.svc.SetPhoto(h.owner(t), appportal.PhotoInput{Slot: portal.SlotLogo, Key: &never, Version: 1}); !errors.Is(err, catalog.ErrPhotoNotUploaded) {
		t.Errorf("nothing uploaded: %v, want ErrPhotoNotUploaded", err)
	}
	if _, err := h.svc.SetPhoto(h.owner(t), appportal.PhotoInput{Slot: portal.SlotLogo, Key: &text, Version: 1}); !errors.Is(err, catalog.ErrPhotoInvalid) {
		t.Errorf("a text file: %v, want ErrPhotoInvalid", err)
	}
	if h.storage.Uploaded(text) {
		t.Error("the refused upload was kept")
	}
	if _, err := h.svc.SetPhoto(h.owner(t), appportal.PhotoInput{Slot: portal.SlotCover, Key: &empty, Version: 1}); !errors.Is(err, catalog.ErrPhotoInvalid) {
		t.Errorf("an empty file: %v, want ErrPhotoInvalid", err)
	}
	if got, err := h.svc.Storefront(h.owner(t)); err != nil || got.Logo != nil || got.Cover != nil || got.Version != 1 {
		t.Errorf("settings after the refusals = %+v, %v", got, err)
	}
}

func TestSetPhoto_AReplacedUploadIsNotPromoted(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	key := h.upload(t, portal.SlotLogo, jpegBytes)
	// Between the check and the copy someone replaces the object.
	h.storage.Before("Promote", func() { h.storage.Upload(key, "image/jpeg", append(jpegBytes, 1)) })

	_, err := h.svc.SetPhoto(h.owner(t), appportal.PhotoInput{Slot: portal.SlotLogo, Key: &key, Version: 1})

	if !errors.Is(err, catalog.ErrPhotoNotUploaded) {
		t.Fatalf("err = %v, want ErrPhotoNotUploaded", err)
	}
	if got, _ := h.svc.Storefront(h.owner(t)); got.Logo != nil || got.Version != 1 {
		t.Errorf("settings = %+v; the failed promotion must undo the save", got)
	}
	if len(h.storage.Orphans()) != 0 {
		t.Errorf("orphans = %v; a refusal before the copy leaves nothing", h.storage.Orphans())
	}
}

func TestSetPhoto_ALostCopyIsReportedAsAnOrphan(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	key := h.upload(t, portal.SlotCover, jpegBytes)
	h.storage.Fail("Promote", errBoom)

	_, err := h.svc.SetPhoto(h.owner(t), appportal.PhotoInput{Slot: portal.SlotCover, Key: &key, Version: 1})

	if !errors.Is(err, errBoom) {
		t.Fatalf("err = %v, want the outage", err)
	}
	if got, _ := h.svc.Storefront(h.owner(t)); got.Cover != nil {
		t.Error("the cover was saved although its promotion failed")
	}
	if !slices.Equal(h.storage.Orphans(), []string{key}) {
		t.Errorf("orphans = %v, want the key reported", h.storage.Orphans())
	}
}

func TestSetPhoto_ReplacingAndRemovingDeleteTheOldObject(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	first := h.upload(t, portal.SlotLogo, jpegBytes)
	if _, err := h.svc.SetPhoto(h.owner(t), appportal.PhotoInput{Slot: portal.SlotLogo, Key: &first, Version: 1}); err != nil {
		t.Fatal(err)
	}
	second := h.upload(t, portal.SlotLogo, jpegBytes)

	v, err := h.svc.SetPhoto(h.owner(t), appportal.PhotoInput{Slot: portal.SlotLogo, Key: &second, Version: 2})

	if err != nil || v.Logo == nil || v.Logo.URL != "https://photos.test/"+second {
		t.Fatalf("replace = %+v, %v", v.Logo, err)
	}
	if _, _, ok := h.storage.Promoted(first); ok || h.storage.Uploaded(first) {
		t.Error("the replaced photo's object is still stored")
	}
	if _, _, ok := h.storage.Promoted(second); !ok {
		t.Error("the new photo is not stored")
	}
	removed, err := h.svc.SetPhoto(h.owner(t), appportal.PhotoInput{Slot: portal.SlotLogo, Version: v.Version})
	if err != nil || removed.Logo != nil {
		t.Fatalf("remove = %+v, %v", removed.Logo, err)
	}
	if _, _, ok := h.storage.Promoted(second); ok {
		t.Error("the removed photo's object is still stored")
	}
	// A stale version changes nothing, and deletes nothing.
	third := h.upload(t, portal.SlotLogo, jpegBytes)
	if _, err := h.svc.SetPhoto(h.owner(t), appportal.PhotoInput{Slot: portal.SlotLogo, Key: &third, Version: 1}); !errors.Is(err, shared.ErrVersionConflict) {
		t.Errorf("a stale confirm: %v, want ErrVersionConflict", err)
	}
	if _, _, ok := h.storage.Promoted(third); ok {
		t.Error("a refused confirm promoted its upload")
	}
}

func TestSetPhoto_StorageOutageStaysAnOutage(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	key := h.upload(t, portal.SlotLogo, jpegBytes)
	h.storage.Fail("Stat", errBoom)
	if _, err := h.svc.SetPhoto(h.owner(t), appportal.PhotoInput{Slot: portal.SlotLogo, Key: &key, Version: 1}); !errors.Is(err, errBoom) || errors.Is(err, shared.ErrInvalid) {
		t.Errorf("err = %v, want the outage, not a refusal", err)
	}
}
