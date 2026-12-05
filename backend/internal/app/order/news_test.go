package order_test

import (
	"context"
	"errors"
	"testing"

	apporder "github.com/bergsantana/encomendo/backend/internal/app/order"
)

// newsSpy records the aceites the order asks to open.
type newsSpy struct {
	got []apporder.NewsConsent
	err error
}

func (n *newsSpy) OpenFromOrder(_ context.Context, in apporder.NewsConsent) error {
	n.got = append(n.got, in)
	return n.err
}

func withNews(t *testing.T, h *harness, n apporder.News) {
	t.Helper()
	d := h.deps
	d.News = n
	svc, err := apporder.NewService(d)
	if err != nil {
		t.Fatal(err)
	}
	h.svc = svc
}

func checked(in *apporder.StorePlaceInput) { in.WhatsappNews = true }

// A checked box opens the aceite for the typed WhatsApp, with the order; an
// unchecked one asks nothing, and is never a stop (ADR 0043, phase 5).
func TestPlace_WhatsappNews(t *testing.T) {
	t.Parallel()
	h := storeHarness(t)
	spy := &newsSpy{}
	withNews(t, h, spy)
	_, id := h.place(h.page(), t, checked)
	if len(spy.got) != 1 || spy.got[0].Order != id || spy.got[0].Phone != "5592999990000" || spy.got[0].Number < 1 ||
		!spy.got[0].At.Equal(start) {
		t.Fatalf("opened = %+v", spy.got)
	}
	h.place(h.page(), t, nil)
	if len(spy.got) != 1 {
		t.Errorf("an unchecked box opened %d aceites", len(spy.got)-1)
	}
}

func TestPlace_WhatsappNewsFailureFailsThePlacing(t *testing.T) {
	t.Parallel()
	h := storeHarness(t)
	boom := errors.New("boom")
	withNews(t, h, &newsSpy{err: boom})
	if _, err := h.svc.Storefront().Place(h.page(), h.placeIn(h.page(), t, h.cart(1), checked)); !errors.Is(err, boom) {
		t.Errorf("Place = %v, want the aceite's error", err)
	}
	withNews(t, h, nil)
	h.place(h.page(), t, checked) // META_ENABLED off: the box is ignored
}
