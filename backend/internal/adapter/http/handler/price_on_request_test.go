package handler_test

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"strings"
	"testing"

	"github.com/bergsantana/encomendo/backend/internal/adapter/http/handler"
	"github.com/bergsantana/encomendo/backend/internal/adapter/http/ratelimit"
	appcatalog "github.com/bergsantana/encomendo/backend/internal/app/catalog"
	"github.com/bergsantana/encomendo/backend/internal/domain/charge"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// "Preço sob consulta" (ADR 0037): the admin and store page answers leave
// the price (and a kit's discount) out, never sending R$ 0,00.

// onRequestCatalog is catalogCases answering items and kits on request.
type onRequestCatalog struct{ *catalogCases }

func (u onRequestCatalog) GetItem(ctx context.Context, id shared.ItemID) (appcatalog.ItemView, error) {
	v, err := u.catalogCases.GetItem(ctx, id)
	v.Price, v.PriceOnRequest = ctMoney(0), true
	v.Costs.Margin = nil
	return v, err
}

func (u onRequestCatalog) ListItems(ctx context.Context, f appcatalog.ItemFilter, p shared.PageRequest) (shared.Page[appcatalog.ItemSummaryView], error) {
	page, err := u.catalogCases.ListItems(ctx, f, p)
	page.Items[0].Price, page.Items[0].PriceOnRequest = ctMoney(0), true
	return page, err
}

func (u onRequestCatalog) GetKit(ctx context.Context, id shared.KitID) (appcatalog.KitView, error) {
	v, err := u.catalogCases.GetKit(ctx, id)
	v.Price, v.Discount, v.PriceOnRequest = ctMoney(0), shared.Money{}, true
	v.Costs.Margin = nil
	return v, err
}

func (u onRequestCatalog) ListKits(ctx context.Context, f appcatalog.KitFilter, p shared.PageRequest) (shared.Page[appcatalog.KitSummaryView], error) {
	page, err := u.catalogCases.ListKits(ctx, f, p)
	page.Items[0].Price, page.Items[0].PriceOnRequest = ctMoney(0), true
	return page, err
}

// decodeObject reads the JSON object of a response.
func decodeObject(t *testing.T, body []byte) map[string]any {
	t.Helper()
	var out map[string]any
	if err := json.Unmarshal(body, &out); err != nil {
		t.Fatal(err)
	}
	return out
}

// wantNoPrice fails unless obj is on request and has none of the keys.
func wantNoPrice(t *testing.T, where string, obj map[string]any, keys ...string) {
	t.Helper()
	if obj["priceOnRequest"] != true {
		t.Errorf("%s: priceOnRequest = %v, want true", where, obj["priceOnRequest"])
	}
	for _, k := range keys {
		if _, ok := obj[k]; ok {
			t.Errorf("%s holds %q: %v", where, k, obj[k])
		}
	}
}

func TestCatalog_PriceOnRequestLeavesThePriceOut(t *testing.T) {
	t.Parallel()
	f := newCtFixture(t)
	var err error
	if f.c, err = handler.NewCatalog(handler.CatalogDeps{UseCases: onRequestCatalog{f.catalog}, Limiter: f.limiter, Log: discardLog()}); err != nil {
		t.Fatal(err)
	}

	item := decodeObject(t, f.call(t, "GET", "/api/v1/admin/catalog/items/"+ctItem.String(), "").Body.Bytes())
	wantNoPrice(t, "item", item, "price")
	kit := decodeObject(t, f.call(t, "GET", "/api/v1/admin/catalog/kits/"+ctKit.String(), "").Body.Bytes())
	wantNoPrice(t, "kit", kit, "price", "discount")
	// The owner sees the margin as null: none, as without a cost.
	if m, ok := item["margin"]; !ok || m != nil {
		t.Errorf("item margin = %v (present %v), want null", m, ok)
	}
	if _, ok := kit["singleItemsTotal"]; !ok {
		t.Error("kit: singleItemsTotal left out; the contract requires it")
	}
	for _, path := range []string{"/api/v1/admin/catalog/items", "/api/v1/admin/catalog/kits"} {
		page := decodeObject(t, f.call(t, "GET", path, "").Body.Bytes())
		rows, _ := page["items"].([]any)
		if len(rows) != 1 {
			t.Fatalf("%s: rows = %v", path, page["items"])
		}
		row, _ := rows[0].(map[string]any)
		wantNoPrice(t, path, row, "price")
	}
}

func TestCatalog_PriceIsFalseAndPresentWithAPrice(t *testing.T) {
	t.Parallel()
	f := newCtFixture(t)
	item := decodeObject(t, f.call(t, "GET", "/api/v1/admin/catalog/items/"+ctItem.String(), "").Body.Bytes())
	if item["priceOnRequest"] != false || item["price"] == nil {
		t.Errorf("item = %v, want a price and priceOnRequest false", item)
	}
	kit := decodeObject(t, f.call(t, "GET", "/api/v1/admin/catalog/kits/"+ctKit.String(), "").Body.Bytes())
	if kit["priceOnRequest"] != false || kit["price"] == nil || kit["discount"] == nil {
		t.Errorf("kit = %v, want a price, a discount and priceOnRequest false", kit)
	}
}

func TestCatalog_DecodesPriceOnRequest(t *testing.T) {
	t.Parallel()
	noPrice := func(body string) string {
		return strings.Replace(body, `"priceCents":`, `"priceOnRequest":true,"x":`, 1)
	}

	t.Run("item without priceCents", func(t *testing.T) {
		t.Parallel()
		f := newCtFixture(t)
		body := strings.Replace(ctItemBody, `"priceCents":10000,`, `"priceOnRequest":true,`, 1) + `}`
		if rec := f.call(t, "POST", "/api/v1/admin/catalog/items", body); rec.Code != http.StatusCreated {
			t.Fatalf("answered %d %s", rec.Code, rec.Body.String())
		}
		if in, _ := f.catalog.got.(appcatalog.ItemInput); !in.PriceOnRequest || in.PriceCents != 0 {
			t.Errorf("use case got %+v", in)
		}
	})
	t.Run("kit without priceCents", func(t *testing.T) {
		t.Parallel()
		f := newCtFixture(t)
		body := strings.Replace(ctKitBody, `"priceCents":25000,`, `"priceOnRequest":true,`, 1) + `}`
		if rec := f.call(t, "POST", "/api/v1/admin/catalog/kits", body); rec.Code != http.StatusCreated {
			t.Fatalf("answered %d %s", rec.Code, rec.Body.String())
		}
		if in, _ := f.catalog.got.(appcatalog.KitInput); !in.PriceOnRequest || in.PriceCents != 0 {
			t.Errorf("use case got %+v", in)
		}
	})
	t.Run("neither is the domain's to refuse", func(t *testing.T) {
		t.Parallel()
		f := newCtFixture(t)
		body := strings.Replace(ctItemBody, `"priceCents":10000,`, ``, 1) + `}`
		f.call(t, "POST", "/api/v1/admin/catalog/items", body)
		if in, _ := f.catalog.got.(appcatalog.ItemInput); in.PriceOnRequest || in.PriceCents != 0 || f.uses() != 1 {
			t.Errorf("use case got %+v after %d calls", in, f.uses())
		}
	})
	t.Run("a flag of the wrong type", func(t *testing.T) {
		t.Parallel()
		f := newCtFixture(t)
		body := strings.Replace(ctKitBody, `"priceCents":25000,`, `"priceOnRequest":"sim",`, 1) + `}`
		if rec := f.call(t, "POST", "/api/v1/admin/catalog/kits", body); rec.Code != http.StatusBadRequest || f.uses() != 0 {
			t.Errorf("answered %d after %d calls, want 400 and none", rec.Code, f.uses())
		}
	})
	t.Run("unknown fields are still refused", func(t *testing.T) {
		t.Parallel()
		f := newCtFixture(t)
		if rec := f.call(t, "POST", "/api/v1/admin/catalog/items", noPrice(ctItemBody)+`}`); rec.Code != http.StatusBadRequest || f.uses() != 0 {
			t.Errorf("answered %d after %d calls, want 400 and none", rec.Code, f.uses())
		}
	})
}

// onRequestStore is storeCases answering an item and a kit on request, the
// item with its "Consultar produto" link and the kit without one (a store
// with no WhatsApp number answers so).
type onRequestStore struct{ *storeCases }

const spInquiry = "https://wa.me/5592999990000?text=Ol%C3%A1%21%20Quero%20consultar%20o%20pre%C3%A7o%20de%20Banco."

func (u onRequestStore) Catalog(ctx context.Context, fits shared.AttributeValueID) (appcatalog.StoreCatalog, error) {
	c, err := u.storeCases.Catalog(ctx, fits)
	c.Items[0].Price, c.Items[0].PriceOnRequest, c.Items[0].InquiryURL = ctMoney(0), true, spInquiry
	c.Kits[0] = spOnRequestKit()
	return c, err
}

func (u onRequestStore) Kit(ctx context.Context, id shared.KitID) (appcatalog.StoreKit, error) {
	_, err := u.storeCases.Kit(ctx, id)
	return spOnRequestKit(), err
}

func spOnRequestKit() appcatalog.StoreKit {
	k := spKitView()
	k.Price, k.Discount, k.PriceOnRequest = ctMoney(0), shared.Money{}, true
	k.Items[0].Swappable, k.Items[0].Alternatives = false, []appcatalog.StoreKitAlternative{}
	return k
}

func TestStore_PriceOnRequestLeavesThePriceOut(t *testing.T) {
	t.Parallel()
	s := newStoreHarness(t)
	p, err := ratelimit.NewPseudonyms([]byte(strings.Repeat("k", ratelimit.MinKeyLength)))
	if err != nil {
		t.Fatal(err)
	}
	if s.h, err = handler.NewStore(handler.StoreDeps{
		UseCases: onRequestStore{s.uc}, Limiter: s.limiter, Pseudonyms: p, Photos: s.signer, Log: slog.New(slog.DiscardHandler),
	}); err != nil {
		t.Fatal(err)
	}

	rec, _ := s.serve(t, spRequest{method: "GET", path: "/api/v1/store/catalog"})
	c := decodeObject(t, rec.Body.Bytes())
	items, _ := c["items"].([]any)
	kits, _ := c["kits"].([]any)
	if len(items) != 2 || len(kits) != 1 {
		t.Fatalf("catalog = %v", c)
	}
	item, _ := items[0].(map[string]any)
	wantNoPrice(t, "store item", item, "price")
	if item["inquiryUrl"] != spInquiry {
		t.Errorf("inquiryUrl = %v", item["inquiryUrl"])
	}
	if priced, _ := items[1].(map[string]any); priced["priceOnRequest"] != false || priced["price"] == nil || priced["inquiryUrl"] != nil {
		t.Errorf("a priced item = %v", priced)
	}
	kit, _ := kits[0].(map[string]any)
	wantNoPrice(t, "store kit", kit, "price", "discount", "inquiryUrl")

	rec, _ = s.serve(t, spRequest{method: "GET", path: "/api/v1/store/kits/" + spKit.String()})
	wantNoPrice(t, "GET kit", decodeObject(t, rec.Body.Bytes()), "price", "discount")
}

// cardStore is storeCases answering the card line of an approved store: 12x
// without interest on the item, "até 12x" on the kit, none on the second item.
type cardStore struct{ *storeCases }

func (u cardStore) Catalog(ctx context.Context, fits shared.AttributeValueID) (appcatalog.StoreCatalog, error) {
	c, err := u.storeCases.Catalog(ctx, fits)
	c.Items[0].Card = &charge.CardOffer{Count: 12, NoInterest: true, Installment: ctMoney(10_000)}
	c.Kits[0].Card = &charge.CardOffer{Count: 6}
	return c, err
}

func (u cardStore) Kit(ctx context.Context, id shared.KitID) (appcatalog.StoreKit, error) {
	k, err := u.storeCases.Kit(ctx, id)
	k.Card = &charge.CardOffer{Count: 6}
	return k, err
}

// "Parcelamento no cartão": the card line is answered as the contract has
// it, a value only when the store pays the interest, and never a rate, a
// fee or a total with interest.
func TestStore_CardInstallmentsOfAnApprovedStore(t *testing.T) {
	t.Parallel()
	s := newStoreHarness(t)
	p, err := ratelimit.NewPseudonyms([]byte(strings.Repeat("k", ratelimit.MinKeyLength)))
	if err != nil {
		t.Fatal(err)
	}
	if s.h, err = handler.NewStore(handler.StoreDeps{
		UseCases: cardStore{s.uc}, Limiter: s.limiter, Pseudonyms: p, Photos: s.signer, Log: slog.New(slog.DiscardHandler),
	}); err != nil {
		t.Fatal(err)
	}

	rec, _ := s.serve(t, spRequest{method: "GET", path: "/api/v1/store/catalog"})
	c := decodeObject(t, rec.Body.Bytes())
	items, _ := c["items"].([]any)
	kits, _ := c["kits"].([]any)
	item, _ := items[0].(map[string]any)
	offer, _ := item["cardInstallments"].(map[string]any)
	inst, _ := offer["installment"].(map[string]any)
	if offer["count"] != float64(12) || offer["noInterest"] != true || inst["cents"] != float64(10_000) {
		t.Errorf("item card line = %v, want 12x of R$ 100,00 without interest", item["cardInstallments"])
	}
	if other, _ := items[1].(map[string]any); other["cardInstallments"] != nil {
		t.Errorf("an item with no card line answers %v", other["cardInstallments"])
	}
	kit, _ := kits[0].(map[string]any)
	if offer, _ = kit["cardInstallments"].(map[string]any); offer["count"] != float64(6) || offer["noInterest"] != false || offer["installment"] != nil {
		t.Errorf("kit card line = %v, want up to 6x with no value", kit["cardInstallments"])
	}

	rec, _ = s.serve(t, spRequest{method: "GET", path: "/api/v1/store/kits/" + spKit.String()})
	if got, _ := decodeObject(t, rec.Body.Bytes())["cardInstallments"].(map[string]any); got["count"] != float64(6) {
		t.Errorf("GET kit card line = %v", got)
	}
}
