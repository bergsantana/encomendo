package catalog_test

import (
	"errors"
	"testing"

	appcatalog "github.com/bergsantana/encomendo/backend/internal/app/catalog"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// An ad reads its item or kit's name, page and archive state, and photos
// (ADR 0043); an id the store does not have is left out, and every role
// that reads the catalog may ask.
func TestAdTargets(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	s := h.scrambler(t)
	got, err := h.svc.AdTargets(h.viewer(t), []shared.ItemID{s.seat.ID, {0xee}}, []shared.KitID{s.kit.ID})
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 {
		t.Fatalf("targets = %+v, want the seat and the kit", got)
	}
	byID := map[shared.ID]appcatalog.AdTarget{}
	for _, a := range got {
		byID[a.ID] = a
	}
	seat, kit := byID[shared.ID(s.seat.ID)], byID[shared.ID(s.kit.ID)]
	if seat.Name != "Banco de couro" || seat.Kit || seat.Archived || seat.Photos == nil {
		t.Errorf("seat = %+v", seat)
	}
	if kit.Name != "Kit Scrambler CB 500X" || !kit.Kit {
		t.Errorf("kit = %+v", kit)
	}
	if _, err := h.svc.AdTargets(h.storePage(h.store1), []shared.ItemID{s.seat.ID}, nil); !errors.Is(err, shared.ErrUnauthenticated) &&
		!errors.Is(err, shared.ErrForbidden) {
		t.Errorf("the store page asked: %v", err)
	}
}
