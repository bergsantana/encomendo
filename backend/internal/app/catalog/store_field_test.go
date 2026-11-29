package catalog_test

import (
	"errors"
	"slices"
	"testing"

	appcatalog "github.com/bergsantana/encomendo/backend/internal/app/catalog"
	appshared "github.com/bergsantana/encomendo/backend/internal/app/shared"
	"github.com/bergsantana/encomendo/backend/internal/app/shared/authz"
	"github.com/bergsantana/encomendo/backend/internal/domain/catalog"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// TestFieldForStore_NeedsOnlyATenant: the store page and a staff preview read
// the field with its values in order; another store's field, an unknown one
// and a scope with no tenant are refused.
func TestFieldForStore_NeedsOnlyATenant(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	field := h.attribute(t, "Serve em", "CB 500X", "Tenere 700", "Bros 160")

	for name, ctx := range map[string]func() (got []string, err error){
		"store page": func() ([]string, error) {
			f, err := h.svc.FieldForStore(h.storeScope(h.store1), field.ID)
			return storeLabels(f), err
		},
		"store page without a mark": func() ([]string, error) {
			f, err := h.svc.FieldForStore(h.storePage(h.store1), field.ID)
			return storeLabels(f), err
		},
		"staff": func() ([]string, error) {
			f, err := h.svc.FieldForStore(h.viewer(t), field.ID)
			return storeLabels(f), err
		},
	} {
		got, err := ctx()
		if err != nil || !slices.Equal(got, []string{"CB 500X", "Tenere 700", "Bros 160"}) {
			t.Errorf("%s: values = %v, %v; want the values in order", name, got, err)
		}
	}

	if _, err := h.svc.FieldForStore(h.storeScope(h.store2), field.ID); !errors.Is(err, catalog.ErrAttributeNotFound) || !errors.Is(err, shared.ErrNotFound) {
		t.Errorf("another store's field: err = %v, want not found", err)
	}
	if _, err := h.svc.FieldForStore(h.storeScope(h.store1), shared.AttributeID(h.ids.NewID())); !errors.Is(err, catalog.ErrAttributeNotFound) {
		t.Errorf("unknown field: err = %v, want not found", err)
	}
	ctx := appshared.WithScope(t.Context(), appshared.Scope{})
	if _, err := h.svc.FieldForStore(ctx, field.ID); !errors.Is(err, authz.ErrTenantRequired) {
		t.Errorf("no tenant: err = %v, want ErrTenantRequired", err)
	}
	mixed := appshared.WithScope(t.Context(), appshared.Scope{TenantID: h.store1, ClientAccountID: shared.ClientAccountID(h.ids.NewID())})
	if _, err := h.svc.FieldForStore(mixed, field.ID); !errors.Is(err, appshared.ErrInvalidScope) {
		t.Errorf("client and tenant: err = %v, want ErrInvalidScope", err)
	}
}

func storeLabels(f appcatalog.StoreAttribute) []string {
	var out []string
	for _, v := range f.Values {
		out = append(out, v.Label)
	}
	return out
}
