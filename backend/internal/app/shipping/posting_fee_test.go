package shipping_test

import (
	"context"
	"errors"
	"testing"

	appshared "github.com/bergsantana/encomendo/backend/internal/app/shared"
	appshipping "github.com/bergsantana/encomendo/backend/internal/app/shipping"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
	"github.com/bergsantana/encomendo/backend/internal/domain/shipping"
)

// tenPlusTwo is the user's example: 10% + R$ 2,00 (ADR 0040).
var tenPlusTwo = shipping.PostingFeeInput{BasisPoints: 1000, FixedCents: 200}

// setFee saves the fee through its use case, as the owner.
func (w *world) setFee(in shipping.PostingFeeInput) appshipping.PostingFeeView {
	w.t.Helper()
	ctx := w.as(w.owner)
	v, err := w.svc.PostingFee(ctx)
	if err != nil {
		w.t.Fatal(err)
	}
	v, err = w.svc.SavePostingFee(ctx, appshipping.SavePostingFeeInput{PostingFee: in, Version: v.Version})
	if err != nil {
		w.t.Fatalf("SavePostingFee: %v", err)
	}
	return v
}

// setFeeBehindTheCache changes the stored fee without the use case, so no
// cached quote is dropped: what a fee change looks like to a quote cached
// before it.
func (w *world) setFeeBehindTheCache(in shipping.PostingFeeInput) {
	w.t.Helper()
	fee, err := shipping.NewPostingFee(in)
	if err != nil {
		w.t.Fatal(err)
	}
	ctx := appshared.WithScope(context.Background(), appshared.Scope{TenantID: w.tenant, UserID: w.owner.UserID()})
	err = w.tx.WithinTx(ctx, func(ctx context.Context) error {
		st, err := w.store.Settings().Get(ctx)
		if err != nil {
			return err
		}
		st.SetPostingFee(fee)
		return w.store.Settings().Save(ctx, st)
	})
	if err != nil {
		w.t.Fatal(err)
	}
}

// priced is an option's id, price and fee, in cents.
type priced struct {
	id         shipping.OptionID
	price, fee int64
}

func pricesOf(res shipping.QuoteResult) []priced {
	out := make([]priced, 0, len(res.Options))
	for _, o := range res.Options {
		out = append(out, priced{o.ID, o.Price.Cents(), o.Fee.Cents()})
	}
	return out
}

func samePrices(t *testing.T, got []priced, want ...priced) {
	t.Helper()
	if len(got) != len(want) {
		t.Fatalf("options = %+v, want %+v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("option %d = %+v, want %+v", i, got[i], want[i])
		}
	}
}

func TestSavePostingFee_KeepsTheFeeUnderTheSettingsVersion(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.setup()
	before, err := w.svc.Settings(w.as(w.owner))
	if err != nil {
		t.Fatal(err)
	}
	v := w.setFee(tenPlusTwo)
	if v.PostingFee.Input() != tenPlusTwo || v.Version != before.Version+1 {
		t.Errorf("saved = %+v, want the fee at version %d", v, before.Version+1)
	}
	read, err := w.svc.Settings(w.as(w.owner))
	if err != nil || read.PostingFee.Input() != tenPlusTwo || read.Version != v.Version || read.Origin == nil || len(read.Rules) != 1 {
		t.Errorf("settings after the fee = %+v, %v; want the fee, the same version, the sender and the table", read, err)
	}
	// The sender's save keeps the fee, and the shared version guards both.
	if _, err := w.svc.SavePostingFee(w.as(w.owner), appshipping.SavePostingFeeInput{Version: before.Version}); !errors.Is(err, shared.ErrConflict) {
		t.Errorf("a fee save from a stale read = %v, want a version conflict", err)
	}
	saved, err := w.svc.SaveSettings(w.as(w.owner), appshipping.SaveSettingsInput{Origin: originInput(), DeclareValue: false, Version: v.Version})
	if err != nil || saved.PostingFee.Input() != tenPlusTwo {
		t.Errorf("the sender's save = %+v, %v; want the fee kept", saved.PostingFee.Input(), err)
	}
	if _, err := w.svc.SavePostingFee(w.as(w.owner), appshipping.SavePostingFeeInput{Version: v.Version}); !errors.Is(err, shared.ErrConflict) {
		t.Errorf("a fee save after the sender's = %v, want a version conflict", err)
	}
	cleared := w.setFee(shipping.PostingFeeInput{})
	if !cleared.PostingFee.IsZero() {
		t.Errorf("a zero fee was kept as %+v", cleared.PostingFee.Input())
	}
}

// The Dono and the Admin set the fee (shipping:fee, ADR 0040); the Admin
// still cannot read or save the sender. Funcionário and Visualizador do
// neither.
func TestPostingFee_DonoAndAdminOnly(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.setup()
	v, err := w.svc.PostingFee(w.as(w.admin))
	if err != nil {
		t.Fatalf("admin read = %v", err)
	}
	saved, err := w.svc.SavePostingFee(w.as(w.admin), appshipping.SavePostingFeeInput{PostingFee: tenPlusTwo, Version: v.Version})
	if err != nil || saved.PostingFee.Input() != tenPlusTwo {
		t.Fatalf("admin save = %+v, %v", saved, err)
	}
	if _, err := w.svc.Settings(w.as(w.admin)); !isForbidden(err) {
		t.Errorf("admin read the sender: %v", err)
	}
	if _, err := w.svc.SaveSettings(w.as(w.admin), appshipping.SaveSettingsInput{Version: saved.Version}); !isForbidden(err) {
		t.Errorf("admin saved the sender: %v", err)
	}
	for name, p := range map[string]shared.Principal{"staff": w.staff, "viewer": w.viewer} {
		if _, err := w.svc.PostingFee(w.as(p)); !isForbidden(err) {
			t.Errorf("%s read = %v, want forbidden", name, err)
		}
		if _, err := w.svc.SavePostingFee(w.as(p), appshipping.SavePostingFeeInput{Version: saved.Version}); !isForbidden(err) {
			t.Errorf("%s save = %v, want forbidden", name, err)
		}
	}
	if _, err := w.svc.PostingFee(context.Background()); err == nil {
		t.Error("an anonymous caller read the fee")
	}
}

// A bad fee is a field error, and nothing is saved.
func TestSavePostingFee_BadFeeIsAFieldError(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	_, err := w.svc.SavePostingFee(w.as(w.owner), appshipping.SavePostingFeeInput{
		PostingFee: shipping.PostingFeeInput{BasisPoints: 10_001, FixedCents: -1}, Version: 1,
	})
	assertField(t, err, "postingFee.basisPoints", "Use uma porcentagem de 0 a 100, com até duas casas decimais.")
	assertField(t, err, "postingFee.fixedCents", "Use um valor de R$ 0,00 a R$ 100,00.")
	v, err := w.svc.PostingFee(w.as(w.owner))
	if err != nil || v.Version != 1 || !v.PostingFee.IsZero() {
		t.Errorf("a refused save kept %+v, %v", v, err)
	}
	w.store.Fail(context.DeadlineExceeded)
	if _, err := w.svc.PostingFee(w.as(w.owner)); err == nil {
		t.Error("a failed read gave a fee")
	}
	if _, err := w.svc.SavePostingFee(w.as(w.owner), appshipping.SavePostingFeeInput{Version: 1}); err == nil {
		t.Error("a failed save answered")
	}
}

// The fee goes on every Melhor Envio option and never on the store's own
// table; the list is sorted on the prices the client sees.
func TestQuote_PostingFeeOnMelhorEnvioOptionsOnly(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	rule := w.setup()
	w.setFee(tenPlusTwo)
	res, err := w.quote(w.staff, w.cartOf())
	if err != nil {
		t.Fatal(err)
	}
	// Table R$ 25,00 as set; PAC R$ 30,00 + 3,00 + 2,00; SEDEX R$ 55,00 + 5,50 + 2,00.
	samePrices(t, pricesOf(res), priced{rule, 2500, 0}, priced{shipping.MelhorEnvioOptionID("1"), 3500, 500},
		priced{shipping.MelhorEnvioOptionID("2"), 6250, 750})
}

// Prices move with the fee, so the list is sorted again: a PAC cheaper than
// the table rule before the fee is dearer after it.
func TestQuote_PostingFeeResortsTheOptions(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	rule := w.setup()
	w.provider.SetOptions(w.meOption("1", "PAC", shipping.CarrierCorreios, "Correios", 2000, 6, 2), w.sedex())
	w.setFee(shipping.PostingFeeInput{FixedCents: 1000})
	res, err := w.quote(w.staff, w.cartOf())
	if err != nil {
		t.Fatal(err)
	}
	samePrices(t, pricesOf(res), priced{rule, 2500, 0}, priced{shipping.MelhorEnvioOptionID("1"), 3000, 1000},
		priced{shipping.MelhorEnvioOptionID("2"), 6500, 1000})
}

// The cache keeps Melhor Envio's own prices, so a fee saved after a quote was
// cached shows on the next quote without asking Melhor Envio again (ADR 0040).
func TestQuote_CacheKeepsRawPricesAndAFeeChangeAppliesAtOnce(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	rule := w.setup()
	cart := w.cartOf()
	if _, err := w.quote(w.staff, cart); err != nil {
		t.Fatal(err)
	}
	w.setFeeBehindTheCache(tenPlusTwo)
	res, err := w.quote(w.staff, cart)
	if err != nil {
		t.Fatal(err)
	}
	if got := w.provider.Calls("Calculate"); got != 1 {
		t.Errorf("Calculate calls = %d, want 1: the second quote is the cached one", got)
	}
	samePrices(t, pricesOf(res), priced{rule, 2500, 0}, priced{shipping.MelhorEnvioOptionID("1"), 3500, 500},
		priced{shipping.MelhorEnvioOptionID("2"), 6250, 750})
	key, err := appshared.TenantKey(w.tenant, "shipping", "quote", "01310100", cart.Fingerprint(true))
	if err != nil {
		t.Fatal(err)
	}
	var cached shipping.QuoteResult
	if ok, err := w.cache.Get(context.Background(), key, &cached); err != nil || !ok {
		t.Fatalf("cache entry = %v, %v", ok, err)
	}
	samePrices(t, pricesOf(cached), priced{rule, 2500, 0}, priced{shipping.MelhorEnvioOptionID("1"), 3000, 0},
		priced{shipping.MelhorEnvioOptionID("2"), 5500, 0})
	// And back to none: the cached quote again, at the carrier's prices.
	w.setFeeBehindTheCache(shipping.PostingFeeInput{})
	res, err = w.quote(w.staff, cart)
	if err != nil || w.provider.Calls("Calculate") != 1 {
		t.Fatalf("quote = %v, Calculate calls %d", err, w.provider.Calls("Calculate"))
	}
	samePrices(t, pricesOf(res), priced{rule, 2500, 0}, priced{shipping.MelhorEnvioOptionID("1"), 3000, 0},
		priced{shipping.MelhorEnvioOptionID("2"), 5500, 0})
}

// The store page reads the fee through its own source, and gets the same
// prices as staff.
func TestQuote_StorePageAddsThePostingFee(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	rule := w.setup()
	w.setFee(tenPlusTwo)
	res, err := w.storeQuote(w.cartOf())
	if err != nil {
		t.Fatal(err)
	}
	samePrices(t, pricesOf(res), priced{rule, 2500, 0}, priced{shipping.MelhorEnvioOptionID("1"), 3500, 500},
		priced{shipping.MelhorEnvioOptionID("2"), 6250, 750})
}

// Option, which order placement and the admin save use, gives the price with
// the fee and the fee itself, so the order's frete and its choice carry it.
func TestOption_CarriesThePostingFee(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	rule := w.setup()
	w.setFee(tenPlusTwo)
	req := appshipping.QuoteRequest{Cart: w.cartOf(), PostalCode: cep}
	o, err := w.svc.Option(w.as(w.staff), req, shipping.MelhorEnvioOptionID("1"))
	if err != nil || o.Price.Cents() != 3500 || o.Fee.Cents() != 500 {
		t.Fatalf("Option = %+v, %v; want R$ 35,00 with a R$ 5,00 fee", o, err)
	}
	c, err := shipping.NewChoice(o, "01310100", start, "ab12ab12ab12ab12ab12ab12ab12ab12ab12ab12ab12ab12ab12ab12ab12ab12")
	if err != nil || c.Option.Fee.Cents() != 500 {
		t.Errorf("choice = %+v, %v", c, err)
	}
	table, err := w.svc.Option(w.as(w.staff), req, rule)
	if err != nil || table.Price.Cents() != 2500 || !table.Fee.IsZero() {
		t.Errorf("table option = %+v, %v; want R$ 25,00 and no fee", table, err)
	}
	page := appshipping.QuoteRequest{Cart: w.cartOf(), PostalCode: cep, Store: true}
	if o, err := w.svc.Option(w.page(), page, shipping.MelhorEnvioOptionID("2")); err != nil || o.Price.Cents() != 6250 || o.Fee.Cents() != 750 {
		t.Errorf("store page Option = %+v, %v", o, err)
	}
}

// The owner sees the fee of the order's frete and, once a label exists, the
// frete less the labels; nobody else sees either (rule 7, ADR 0040).
func TestOrderShipments_PostingFeeAndFreightEarnedAreTheOwnersOnly(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.setup()
	waiting := shared.OrderID(w.ids.NewID())
	w.store.SetOrderFreight(w.tenant, waiting, appshipping.OrderFreight{Freight: brl(3500), PostingFee: brl(500)})
	v, err := w.svc.OrderShipments(w.as(w.owner), waiting)
	if err != nil {
		t.Fatal(err)
	}
	if v.PostingFee == nil || v.PostingFee.Cents() != 500 || v.FreightEarned != nil {
		t.Errorf("before a label: fee %v, earned %v; want R$ 5,00 and no earned frete yet", v.PostingFee, v.FreightEarned)
	}

	req, _ := w.bought(w.pac()) // two labels, R$ 30,00 in all
	w.store.SetOrderFreight(w.tenant, req.Order, appshipping.OrderFreight{Freight: brl(3500), PostingFee: brl(500)})
	v, err = w.svc.OrderShipments(w.as(w.owner), req.Order)
	if err != nil {
		t.Fatal(err)
	}
	if v.PostingFee == nil || v.PostingFee.Cents() != 500 || v.FreightEarned == nil || v.FreightEarned.Cents() != 500 {
		t.Errorf("owner: fee %v, earned %v; want R$ 5,00 and R$ 35,00 − R$ 30,00", v.PostingFee, v.FreightEarned)
	}
	for name, p := range map[string]shared.Principal{"admin": w.admin, "staff": w.staff, "viewer": w.viewer} {
		v, err := w.svc.OrderShipments(w.as(p), req.Order)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if v.PostingFee != nil || v.FreightEarned != nil {
			t.Errorf("%s sees fee %v, earned %v", name, v.PostingFee, v.FreightEarned)
		}
	}
}

func TestOrderShipments_FreightEarned(t *testing.T) {
	t.Parallel()
	setup := func(t *testing.T) (*world, shared.OrderID) {
		t.Helper()
		w := newWorld(t)
		w.setup()
		req, _ := w.bought(w.pac()) // two labels, R$ 30,00 in all
		return w, req.Order
	}
	t.Run("is negative when the labels cost more than the frete", func(t *testing.T) {
		t.Parallel()
		w, order := setup(t)
		// Staff lowered the frete, which came from the table: no fee.
		w.store.SetOrderFreight(w.tenant, order, appshipping.OrderFreight{Freight: brl(2000), PostingFee: brl(0)})
		v, err := w.svc.OrderShipments(w.as(w.owner), order)
		if err != nil {
			t.Fatal(err)
		}
		if v.PostingFee != nil || v.FreightEarned == nil || v.FreightEarned.Cents() != -1000 {
			t.Errorf("fee %v, earned %v; want none and −R$ 10,00", v.PostingFee, v.FreightEarned)
		}
	})
	t.Run("is absent for an order the store cannot see", func(t *testing.T) {
		t.Parallel()
		w, _ := setup(t)
		other := shared.OrderID(w.ids.NewID())
		w.store.SetOrderFreight(shared.TenantID(w.ids.NewID()), other, appshipping.OrderFreight{Freight: brl(3500), PostingFee: brl(500)})
		if v, err := w.svc.OrderShipments(w.as(w.owner), other); err != nil || v.PostingFee != nil || v.FreightEarned != nil {
			t.Errorf("another store's order = %+v, %v", v, err)
		}
	})
	t.Run("fails on a frete in another currency than the labels", func(t *testing.T) {
		t.Parallel()
		w, order := setup(t)
		usd, err := shared.NewMoney(3500, "USD")
		if err != nil {
			t.Fatal(err)
		}
		w.store.SetOrderFreight(w.tenant, order, appshipping.OrderFreight{Freight: usd, PostingFee: brl(0)})
		if _, err := w.svc.OrderShipments(w.as(w.owner), order); !errors.Is(err, shared.ErrCurrencyMismatch) {
			t.Errorf("err = %v, want a currency mismatch, never an empty figure", err)
		}
	})
	t.Run("fails when the shipments or the frete cannot be read", func(t *testing.T) {
		t.Parallel()
		w, order := setup(t)
		w.store.Fail(context.DeadlineExceeded)
		if _, err := w.svc.OrderShipments(w.as(w.owner), order); err == nil {
			t.Error("a failed read gave a view")
		}
	})
}

func TestNewService_NeedsTheOrderFreights(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	d := w.deps
	d.Freights = nil
	if _, err := appshipping.NewService(d); err == nil {
		t.Error("NewService without Freights succeeded")
	}
}
