package dto_test

import (
	"testing"

	"github.com/bergsantana/encomendo/backend/internal/adapter/http/handler/dto"
	appcatalog "github.com/bergsantana/encomendo/backend/internal/app/catalog"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

func TestNewPreviewCatalog_SignedURLsReplaceStorePaths(t *testing.T) {
	t.Parallel()
	signed, unsigned := shared.PhotoID{1}, shared.PhotoID{2}
	c := appcatalog.StoreCatalog{
		Items: []appcatalog.StoreItem{{Photos: []appcatalog.StorePhotoRef{{ID: signed}, {ID: unsigned}}}},
		Kits:  []appcatalog.StoreKit{{Photos: []appcatalog.StorePhotoRef{{ID: signed}}}},
	}

	ids := dto.PreviewPhotoIDs(c)
	if len(ids) != 3 || ids[0] != signed || ids[1] != unsigned || ids[2] != signed {
		t.Errorf("ids = %v, want the photos of the items, then the kits", ids)
	}

	got := dto.NewPreviewCatalog(c, map[shared.PhotoID]string{signed: "https://signed.test/a"})
	if p := got.Items[0].Photos; len(p) != 1 || p[0].URL != "https://signed.test/a" {
		t.Errorf("item photos = %+v, want the signed one only", p)
	}
	if p := got.Kits[0].Photos; len(p) != 1 || p[0].URL != "https://signed.test/a" {
		t.Errorf("kit photos = %+v, want the signed one", p)
	}

	store := dto.NewStoreCatalog(c)
	if p := store.Items[0].Photos; len(p) != 2 || p[0].URL != dto.StorePhotoPath(signed) {
		t.Errorf("store page photos = %+v, want the store page paths", p)
	}
}
