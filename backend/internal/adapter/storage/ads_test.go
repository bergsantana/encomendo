package storage

import (
	"bytes"
	"errors"
	"net/http"
	"strings"
	"testing"
	"time"

	appcatalog "github.com/bergsantana/encomendo/backend/internal/app/catalog"
	appshared "github.com/bergsantana/encomendo/backend/internal/app/shared"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// An ad's photo is read from the promoted object, never the staged upload,
// and a missing one is the port's ErrObjectMissing.
func TestAdPhotos_ReadsThePromotedObject(t *testing.T) {
	t.Parallel()
	s, f, _ := newTestStore(t, http.StatusOK)
	ctx := appshared.WithScope(t.Context(), appshared.Scope{TenantID: testTenant(t), UserID: shared.UserID{1}})
	data, err := NewAdPhotos(s).Read(ctx, testKey)
	if err != nil || !bytes.Equal(data, []byte{0xFF, 0xD8, 0xFF}) {
		t.Fatalf("Read = %v, %v", data, err)
	}
	if got := f.seen()[0].URL.Path; got != "/encomendo-photos/"+testKey {
		t.Errorf("Read asked for %s", got)
	}
	url, exp, err := NewAdPhotos(s).SignGet(ctx, testKey, time.Minute)
	if err != nil || !strings.Contains(url, testKey) || exp.IsZero() {
		t.Errorf("SignGet = %q, %v, %v", url, exp, err)
	}
	missing, _, _ := newTestStore(t, http.StatusNotFound)
	if _, err := NewAdPhotos(missing).Read(ctx, testKey); !errors.Is(err, appcatalog.ErrObjectMissing) {
		t.Errorf("a missing photo: %v", err)
	}
	other := appshared.WithScope(t.Context(), appshared.Scope{TenantID: shared.TenantID{9}, UserID: shared.UserID{1}})
	if _, err := NewAdPhotos(s).Read(other, testKey); !errors.Is(err, shared.ErrForbidden) {
		t.Errorf("another store's photo: %v", err)
	}
	if _, _, err := NewAdPhotos(s).SignGet(other, testKey, time.Minute); !errors.Is(err, shared.ErrForbidden) {
		t.Errorf("signing another store's photo: %v", err)
	}
}

// testTenant is the store of testKey.
func testTenant(t *testing.T) shared.TenantID {
	t.Helper()
	id, err := shared.ParseID(strings.Split(testKey, "/")[1])
	if err != nil {
		t.Fatal(err)
	}
	return shared.TenantID(id)
}
