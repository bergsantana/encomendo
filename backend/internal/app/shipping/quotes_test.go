package shipping_test

import (
	"context"
	"errors"
	"testing"
	"time"

	appshared "github.com/bergsantana/encomendo/backend/internal/app/shared"
	appshipping "github.com/bergsantana/encomendo/backend/internal/app/shipping"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
	"github.com/bergsantana/encomendo/backend/internal/domain/shipping"
)

func (w *world) quote(p shared.Principal, cart shipping.Cart) (shipping.QuoteResult, error) {
	return w.svc.Quote(w.as(p), appshipping.QuoteRequest{Cart: cart, PostalCode: cep})
}

func (w *world) storeQuote(cart shipping.Cart) (shipping.QuoteResult, error) {
	return w.svc.Quote(w.page(), appshipping.QuoteRequest{Cart: cart, PostalCode: cep, Store: true})
}

func optionIDs(res shipping.QuoteResult) []shipping.OptionID {
	var ids []shipping.OptionID
	for _, o := range res.Options {
		ids = append(ids, o.ID)
	}
	return ids
}

func TestQuote_MergesAndSortsByPrice(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	rule := w.setup()
	res, err := w.quote(w.staff, w.cartOf())
	if err != nil {
		t.Fatal(err)
	}
	want := []shipping.OptionID{rule, shipping.MelhorEnvioOptionID("1"), shipping.MelhorEnvioOptionID("2")}
	got := optionIDs(res)
	if len(got) != 3 || got[0] != want[0] || got[1] != want[1] || got[2] != want[2] {
		t.Errorf("options = %v, want %v (table R$ 25, PAC R$ 30, SEDEX R$ 55)", got, want)
	}
	if res.Provider != shipping.ProviderOK || !res.HasTable {
		t.Errorf("result = %+v", res)
	}
	for _, o := range res.Options {
		if len(o.Packed) != 0 {
			t.Errorf("option %s carries its packing out of the quote", o.ID)
		}
	}
	in := w.provider.CalcInputs()[0]
	if in.From != "04538132" || in.To != "01310100" || !in.Declare {
		t.Errorf("Melhor Envio was asked %+v", in)
	}
}

func TestQuote_WhoMayAsk(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.setup()
	for name, p := range map[string]shared.Principal{"owner": w.owner, "admin": w.admin, "staff": w.staff} {
		if _, err := w.quote(p, w.cartOf()); err != nil {
			t.Errorf("%s: %v", name, err)
		}
	}
	if _, err := w.quote(w.viewer, w.cartOf()); !isForbidden(err) {
		t.Errorf("viewer = %v, want forbidden", err)
	}
	if _, err := w.svc.Quote(context.Background(), appshipping.QuoteRequest{Cart: w.cartOf(), PostalCode: cep}); err == nil {
		t.Error("an anonymous caller quoted")
	}
	if _, err := w.svc.Quote(w.as(w.staff), appshipping.QuoteRequest{Cart: w.cartOf(), PostalCode: cep, Store: true}); err == nil {
		t.Error("a staff call took the store page's path")
	}
	if _, err := w.svc.Quote(w.page(), appshipping.QuoteRequest{Cart: w.cartOf(), PostalCode: cep}); err == nil {
		t.Error("a store page call took the staff path")
	}
}

func isForbidden(err error) bool { return errors.Is(err, shared.ErrForbidden) }

func TestQuote_RefusesABadCEPAndAnEmptyCart(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.setup()
	for _, bad := range []string{"", "1234", "abcdefgh", "013101000"} {
		_, err := w.svc.Quote(w.as(w.staff), appshipping.QuoteRequest{Cart: w.cartOf(), PostalCode: bad})
		assertField(t, err, "postalCode", appshipping.MsgCEP)
	}
	_, err := w.svc.Quote(w.as(w.staff), appshipping.QuoteRequest{Cart: shipping.Cart{Value: brl(0)}, PostalCode: cep})
	assertField(t, err, "cart", appshipping.MsgEmptyCart)
	if w.provider.Calls("Calculate") != 0 {
		t.Error("a refused quote called Melhor Envio")
	}
}

// Melhor Envio is never asked when it cannot answer, and the table is still
// offered, with the reason in the result.
func TestQuote_ProviderStates(t *testing.T) {
	t.Parallel()
	noPackage := func(w *world) shipping.Cart {
		c := w.cartOf()
		c.Parcels[0].Package = nil
		return c
	}
	tests := []struct {
		name  string
		build func(*testing.T) (*world, shipping.Cart)
		want  shipping.ProviderState
	}{
		{"off", func(t *testing.T) (*world, shipping.Cart) {
			w := newWorldWith(t, func(d *appshipping.Deps) { d.Provider = nil })
			w.setup2()
			return w, w.cartOf()
		}, shipping.ProviderOff},
		{"not connected", func(t *testing.T) (*world, shipping.Cart) {
			w := newWorld(t)
			w.setup()
			if err := w.svc.Disconnect(w.as(w.owner)); err != nil {
				t.Fatal(err)
			}
			return w, w.cartOf()
		}, shipping.ProviderNotConnected},
		{"reconnect after the token expired", func(t *testing.T) (*world, shipping.Cart) {
			w := newWorld(t)
			w.setup()
			w.clock.Advance(31 * 24 * time.Hour)
			return w, w.cartOf()
		}, shipping.ProviderReconnect},
		{"no origin", func(t *testing.T) (*world, shipping.Cart) {
			w := newWorld(t)
			w.setup()
			if _, err := w.svc.SaveSettings(w.as(w.owner), appshipping.SaveSettingsInput{DeclareValue: true, Version: 3}); err != nil {
				t.Fatal(err)
			}
			return w, w.cartOf()
		}, shipping.ProviderNoOrigin},
		{"a product without a package", func(t *testing.T) (*world, shipping.Cart) {
			w := newWorld(t)
			w.setup()
			return w, noPackage(w)
		}, shipping.ProviderMissingPackages},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			w, cart := tt.build(t)
			res, err := w.quote(w.staff, cart)
			if err != nil {
				t.Fatal(err)
			}
			if res.Provider != tt.want {
				t.Errorf("provider state = %q, want %q", res.Provider, tt.want)
			}
			if len(res.Options) != 1 || res.Options[0].Source != shipping.SourceTable {
				t.Errorf("options = %v, want only the table's", optionIDs(res))
			}
			if got := w.provider.Calls("Calculate"); got != 0 {
				t.Errorf("Melhor Envio was asked %d times for a quote it cannot make", got)
			}
			if tt.want == shipping.ProviderMissingPackages && (len(res.Missing) != 1 || res.Missing[0] != "Painel") {
				t.Errorf("missing = %v, want the product's name", res.Missing)
			}
		})
	}
}

// setup2 is setup for a world with no Provider: the connection cannot be made
// through OAuth, so only the settings and the table are saved.
func (w *world) setup2() {
	w.t.Helper()
	ctx := w.as(w.owner)
	if _, err := w.svc.SaveSettings(ctx, appshipping.SaveSettingsInput{Origin: originInput(), DeclareValue: true, Version: 1}); err != nil {
		w.t.Fatal(err)
	}
	if _, err := w.svc.SaveRules(ctx, appshipping.SaveRulesInput{Version: 2, Rules: []shipping.RuleInput{
		{Label: "Entrega local", Region: shipping.RegionAll, PriceCents: 2500, Days: 4},
	}}); err != nil {
		w.t.Fatal(err)
	}
}

func TestQuote_TimeoutKeepsTheTable(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	rule := w.setup()
	w.provider.BlockCalculate(true)
	began := time.Now()
	res, err := w.quote(w.staff, w.cartOf())
	if err != nil {
		t.Fatal(err)
	}
	if elapsed := time.Since(began); elapsed > 2*time.Second {
		t.Errorf("the quote waited %v for a Melhor Envio that never answered", elapsed)
	}
	if res.Provider != shipping.ProviderUnavailable || len(res.Options) != 1 || res.Options[0].ID != rule {
		t.Errorf("result = %+v, want the table's option and unavailable", res)
	}
	w.provider.BlockCalculate(false)
	res, err = w.quote(w.staff, w.cartOf())
	if err != nil || res.Provider != shipping.ProviderOK || len(res.Options) != 3 {
		t.Errorf("after Melhor Envio came back = %+v, %v: a failure must not be cached", res, err)
	}
}

func TestQuote_ProviderErrorIsUnavailableToo(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.setup()
	w.provider.Fail("Calculate", appshipping.ErrProviderUnavailable)
	res, err := w.quote(w.staff, w.cartOf())
	if err != nil || res.Provider != shipping.ProviderUnavailable || len(res.Options) != 1 {
		t.Errorf("result = %+v, %v", res, err)
	}
}

func TestQuote_CacheHitKeyAndFingerprint(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.setup()
	cart := w.cartOf()
	for range 3 {
		if _, err := w.quote(w.staff, cart); err != nil {
			t.Fatal(err)
		}
	}
	if got := w.provider.Calls("Calculate"); got != 1 {
		t.Errorf("Calculate calls = %d, want 1 for three equal quotes", got)
	}
	key, err := appshared.TenantKey(w.tenant, "shipping", "quote", "01310100", cart.Fingerprint(true))
	if err != nil {
		t.Fatal(err)
	}
	var cached shipping.QuoteResult
	if ok, err := w.cache.Get(context.Background(), key, &cached); err != nil || !ok || len(cached.Options) != 3 {
		t.Errorf("cache entry at %s = %v, %v, %+v", key, ok, err, cached)
	}
	dearer := w.cartOf()
	dearer.Parcels[0].Value, dearer.Value = brl(30000), brl(30000)
	if _, err := w.quote(w.staff, dearer); err != nil {
		t.Fatal(err)
	}
	if got := w.provider.Calls("Calculate"); got != 2 {
		t.Errorf("Calculate calls = %d, want 2: a price changed, so the fingerprint did", got)
	}
	w.clock.Advance(appshipping.QuoteTTL + time.Second)
	if _, err := w.quote(w.staff, cart); err != nil {
		t.Fatal(err)
	}
	if got := w.provider.Calls("Calculate"); got != 3 {
		t.Errorf("Calculate calls = %d, want 3 once the quote expired", got)
	}
}

func TestQuote_CacheDownFallsBackToQuoting(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.setup()
	w.cache.SetDown(true)
	for range 2 {
		res, err := w.quote(w.staff, w.cartOf())
		if err != nil || res.Provider != shipping.ProviderOK {
			t.Fatalf("quote with the cache down = %+v, %v", res, err)
		}
	}
	if got := w.provider.Calls("Calculate"); got != 2 {
		t.Errorf("Calculate calls = %d, want 2", got)
	}
}

func TestQuote_StoreScopeReadsTheSourceOnly(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	rule := w.setup()
	res, err := w.storeQuote(w.cartOf())
	if err != nil {
		t.Fatal(err)
	}
	if res.Provider != shipping.ProviderOK || len(res.Options) != 3 || res.Options[0].ID != rule {
		t.Errorf("store page quote = %+v", res)
	}
	var sawStore bool
	for _, sc := range w.tx.Scopes() {
		if sc.Store && sc.TenantID == w.tenant && sc.UserID.IsZero() {
			sawStore = true
		}
	}
	if !sawStore {
		t.Error("the store page's transaction did not run in a store scope")
	}
	// The token the store page used is the one StoreSource returned.
	if w.provider.Calls("Calculate") != 1 {
		t.Errorf("Calculate calls = %d, want 1", w.provider.Calls("Calculate"))
	}
}

func TestQuote_StorePageSeesNoConnectionAfterTheTokenExpires(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.setup()
	w.clock.Advance(31 * 24 * time.Hour)
	res, err := w.storeQuote(w.cartOf())
	if err != nil || res.Provider != shipping.ProviderNotConnected || len(res.Options) != 1 {
		t.Errorf("result = %+v, %v, want the table only: the store function returns no expired token", res, err)
	}
	if w.provider.Calls("Calculate") != 0 {
		t.Error("an expired token reached Melhor Envio")
	}
}

func TestQuote_StoreBudgetIsSpentPerStore(t *testing.T) {
	t.Parallel()
	var budget limited
	w := newWorldWith(t, func(d *appshipping.Deps) { d.Budget = &budget })
	w.setup()
	budget.left = 1
	first, err := w.storeQuote(w.cartOf())
	if err != nil || first.Provider != shipping.ProviderOK {
		t.Fatalf("first store quote = %+v, %v", first, err)
	}
	other := w.cartOf()
	other.Parcels[0].Quantity = 3 // a cart the cache has not seen
	second, err := w.storeQuote(other)
	if err != nil || second.Provider != shipping.ProviderBusy || len(second.Options) != 1 || second.Options[0].Source != shipping.SourceTable {
		t.Errorf("second store quote = %+v, %v, want busy with the table", second, err)
	}
	if got := w.provider.Calls("Calculate"); got != 1 {
		t.Errorf("Calculate calls = %d, want 1: the budget is spent", got)
	}
	if hit, err := w.storeQuote(w.cartOf()); err != nil || hit.Provider != shipping.ProviderOK {
		t.Errorf("a cached quote must still be served with no budget: %+v, %v", hit, err)
	}
	budget.left = 5
	if staff, err := w.quote(w.staff, other); err != nil || staff.Provider != shipping.ProviderOK {
		t.Errorf("a staff quote ignores the store page's budget: %+v, %v", staff, err)
	}
	if budget.left != 5 {
		t.Errorf("a staff quote spent the store page's budget (%d left)", budget.left)
	}
}

// limited is a ProviderBudget with a count a test sets.
type limited struct{ left int }

func (l *limited) Allow(context.Context, shared.TenantID) bool {
	if l.left <= 0 {
		return false
	}
	l.left--
	return true
}

func TestQuote_RefusedTokenAsksTheOwnerToReconnect(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.setup()
	w.provider.Revoke(true)
	res, err := w.quote(w.staff, w.cartOf())
	if err != nil || res.Provider != shipping.ProviderReconnect || len(res.Options) != 1 {
		t.Fatalf("staff quote = %+v, %v", res, err)
	}
	v, _ := w.svc.Connection(w.as(w.owner))
	if v.Summary.State != appshipping.StateNeedsReconnect {
		t.Errorf("connection = %q, want needs_reconnect: Hoje must tell the owner", v.Summary.State)
	}
}

func TestQuote_RefusedTokenOnTheStorePageChangesNothing(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.setup()
	w.provider.Revoke(true)
	res, err := w.storeQuote(w.cartOf())
	if err != nil || res.Provider != shipping.ProviderReconnect {
		t.Fatalf("store quote = %+v, %v", res, err)
	}
	if v, _ := w.svc.Connection(w.as(w.owner)); v.Summary.State != appshipping.StateConnected {
		t.Errorf("the store page changed the connection to %q; it cannot write it", v.Summary.State)
	}
}

func TestQuote_OnlyMelhorEnvioOptionsInBRLAreKept(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.setup()
	odd := w.pac()
	odd.ID, odd.Source = shipping.RuleOptionID(shared.ShippingRuleID(w.ids.NewID())), shipping.SourceTable
	usd, _ := shared.NewMoney(100, "USD")
	foreign := w.sedex()
	foreign.Price = usd
	w.provider.SetOptions(odd, foreign, w.sedex())
	res, err := w.quote(w.staff, w.cartOf())
	if err != nil {
		t.Fatal(err)
	}
	for _, o := range res.Options {
		if o.Source == shipping.SourceTable && o.ServiceName != "Entrega local" {
			t.Errorf("a table option from Melhor Envio slipped in: %+v", o)
		}
		if o.Price.Currency() != "BRL" {
			t.Errorf("an option in %s slipped in", o.Price.Currency())
		}
	}
	if len(res.Options) != 2 {
		t.Errorf("options = %v, want the table's and one SEDEX", optionIDs(res))
	}
}

func TestOption_CacheThenRequote(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	rule := w.setup()
	req := appshipping.QuoteRequest{Cart: w.cartOf(), PostalCode: cep}
	ctx := w.as(w.staff)
	if _, err := w.svc.Quote(ctx, req); err != nil {
		t.Fatal(err)
	}
	o, err := w.svc.Option(ctx, req, shipping.MelhorEnvioOptionID("1"))
	if err != nil || o.ServiceName != "PAC" || o.Price.Cents() != 3000 {
		t.Fatalf("Option = %+v, %v", o, err)
	}
	if w.provider.Calls("Calculate") != 1 {
		t.Errorf("Calculate calls = %d, want 1: Option reads the cached quote", w.provider.Calls("Calculate"))
	}
	if o, err = w.svc.Option(ctx, req, rule); err != nil || o.Source != shipping.SourceTable {
		t.Errorf("table option = %+v, %v", o, err)
	}
	w.clock.Advance(appshipping.QuoteTTL + time.Second)
	if _, err = w.svc.Option(ctx, req, shipping.MelhorEnvioOptionID("2")); err != nil {
		t.Fatal(err)
	}
	if w.provider.Calls("Calculate") != 2 {
		t.Errorf("Calculate calls = %d, want 2: an expired quote is quoted again", w.provider.Calls("Calculate"))
	}
}

func TestOption_GoneAndMalformed(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.setup()
	req := appshipping.QuoteRequest{Cart: w.cartOf(), PostalCode: cep}
	_, err := w.svc.Option(w.as(w.staff), req, shipping.MelhorEnvioOptionID("99"))
	isErr(t, err, appshipping.ErrOptionGone)
	_, err = w.svc.Option(w.as(w.staff), req, "not-an-option")
	isErr(t, err, shipping.ErrUnknownOption)
	w.provider.Fail("Calculate", appshipping.ErrProviderUnavailable)
	w.cache.SetDown(true)
	_, err = w.svc.Option(w.as(w.staff), req, shipping.MelhorEnvioOptionID("1"))
	isErr(t, err, appshipping.ErrOptionGone) // Melhor Envio is down: its option is no longer offered
}
