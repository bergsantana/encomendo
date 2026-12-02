package catalog_test

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/bergsantana/encomendo/backend/internal/app/shared/authz"
	"github.com/bergsantana/encomendo/backend/internal/domain/catalog"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

func TestPreviewPhotoURLs_SignsThePublishedPhotos(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	f := h.storeFixture(t)
	onItem := h.photoOf(t, h.store1, catalog.ItemPhotos(f.wheel.ID))
	onKit := h.photoOf(t, h.store1, catalog.KitPhotos(f.kit.ID))
	onDraft := h.photoOf(t, h.store1, catalog.ItemPhotos(f.draft.ID))
	onArchived := h.photoOf(t, h.store1, catalog.ItemPhotos(f.archived.ID))
	onHiddenKit := h.photoOf(t, h.store1, catalog.KitPhotos(f.hiddenKit.ID))
	h.store.SetItemPhotos(f.wheel.ID, []catalog.Photo{onItem})
	h.store.SetKitPhotos(f.kit.ID, []catalog.Photo{onKit})
	h.store.SetItemPhotos(f.draft.ID, []catalog.Photo{onDraft})
	h.store.SetItemPhotos(f.archived.ID, []catalog.Photo{onArchived})
	h.store.SetKitPhotos(f.hiddenKit.ID, []catalog.Photo{onHiddenKit})
	unknown := shared.PhotoID(h.ids.NewID())

	got, err := h.svc.PreviewPhotoURLs(h.viewer(t), []shared.PhotoID{
		onItem.ID(), onKit.ID(), onDraft.ID(), onArchived.ID(), onHiddenKit.ID(), unknown,
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 {
		t.Fatalf("urls = %v, want the item's and the kit's photo only", got)
	}
	for _, p := range []catalog.Photo{onItem, onKit} {
		// The fake signer returns the photo's own key under its host.
		if url := got[p.ID()]; !strings.HasSuffix(url, "/"+p.Key()) || strings.Contains(url, "/api/v1/store/photos/") {
			t.Errorf("url of %s = %q, want a signed URL of %s", p.ID(), url, p.Key())
		}
	}
}

func TestPreviewPhotoURLs_LeavesOutAnotherStoresPhoto(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	f := h.storeFixture(t)
	p := h.photoOf(t, h.store1, catalog.ItemPhotos(f.wheel.ID))
	h.store.SetItemPhotos(f.wheel.ID, []catalog.Photo{p})

	got, err := h.svc.PreviewPhotoURLs(h.as(t, h.store2, shared.RoleOwner), []shared.PhotoID{p.ID()})
	if err != nil || len(got) != 0 {
		t.Errorf("other store: %v, %v; want no URL", got, err)
	}
}

func TestPreviewPhotoURLs_NeedsAStaffCaller(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	f := h.storeFixture(t)
	p := h.photoOf(t, h.store1, catalog.ItemPhotos(f.wheel.ID))
	h.store.SetItemPhotos(f.wheel.ID, []catalog.Photo{p})
	client, err := shared.NewClientPrincipal(shared.ClientAccountID(h.ids.NewID()))
	if err != nil {
		t.Fatal(err)
	}

	for name, c := range map[string]struct {
		ctx  context.Context
		want error
	}{
		"no caller":                      {context.Background(), shared.ErrUnauthenticated},
		"a client account":               {authz.WithPrincipal(context.Background(), client), shared.ErrForbidden},
		"the store page with no account": {h.storePage(h.store1), shared.ErrUnauthenticated},
		"no store selected":              {h.as(t, shared.TenantID{}, ""), authz.ErrTenantRequired},
	} {
		got, err := h.svc.PreviewPhotoURLs(c.ctx, []shared.PhotoID{p.ID()})
		if !errors.Is(err, c.want) || len(got) != 0 {
			t.Errorf("%s: %v, %v; want %v and no URL", name, got, err, c.want)
		}
	}
}

func TestPreviewPhotoURLs_SigningFailureIsAnError(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	f := h.storeFixture(t)
	p := h.photoOf(t, h.store1, catalog.ItemPhotos(f.wheel.ID))
	h.store.SetItemPhotos(f.wheel.ID, []catalog.Photo{p})
	boom := errors.New("signer down")
	h.storage.Fail("SignGet", boom)

	if _, err := h.svc.PreviewPhotoURLs(h.owner(t), []shared.PhotoID{p.ID()}); !errors.Is(err, boom) {
		t.Errorf("err = %v, want the signer's", err)
	}
}
