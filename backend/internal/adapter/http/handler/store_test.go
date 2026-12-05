package handler_test

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/bergsantana/encomendo/backend/internal/domain/shipping"

	"github.com/bergsantana/encomendo/backend/internal/adapter/http/handler"
	"github.com/bergsantana/encomendo/backend/internal/adapter/http/ratelimit"
	appcatalog "github.com/bergsantana/encomendo/backend/internal/app/catalog"
	apporder "github.com/bergsantana/encomendo/backend/internal/app/order"
	apportal "github.com/bergsantana/encomendo/backend/internal/app/portal"
	appshared "github.com/bergsantana/encomendo/backend/internal/app/shared"
	"github.com/bergsantana/encomendo/backend/internal/app/shared/authz"
	"github.com/bergsantana/encomendo/backend/internal/app/storefront"
	"github.com/bergsantana/encomendo/backend/internal/domain/catalog"
	"github.com/bergsantana/encomendo/backend/internal/domain/order"
	"github.com/bergsantana/encomendo/backend/internal/domain/portal"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// Fixture ids of the store page handlers.
var (
	spItem   = shared.ItemID(ctID(301))
	spKit    = shared.KitID(ctID(302))
	spPhoto  = shared.PhotoID(ctID(303))
	spOption = shared.OptionID(ctID(304))
	spChoice = shared.ChoiceID(ctID(305))
	spValue  = shared.AttributeValueID(ctID(306))
	spField  = shared.AttributeID(ctID(307))
	spStore  = shared.TenantID(ctID(308))
	spCat    = shared.CategoryID(ctID(309))
)

// spToken is a well formed tracking token.
var spToken = shared.Secret{1, 2, 3, 4}

func spDate(d int) shared.CivilDate { return orDate(d) }

// storeCases is a fake storefront.UseCases. Every call counts and records
// its input, and answers the fixtures, or err.
type storeCases struct {
	mu    sync.Mutex
	err   error
	calls int
	got   any
	// unpublished makes Page answer the page of a store in preparation.
	unpublished bool
	noPix       bool
	head        storefront.HeadView
	photoKey    string
	// facts, when set, changes the page's facts before Page answers them.
	facts func(*apportal.PageFacts)
	// view, when set, changes the page's view (privacyNotice, measuresAds).
	view func(*storefront.PageView)
	// shipping makes the quote, the placed order and the tracking page carry
	// the frete the client chose (ADR 0038).
	shipping bool
	// checkout makes them carry "Pagar ao fazer o pedido" (ADR 0046): a
	// raised sinal on the quote, the payment the placed order waits for, and
	// an expired tracking order whose late payment the store refunds; below
	// puts the quote under the minimum.
	checkout, below bool
}

var _ storefront.UseCases = (*storeCases)(nil)

func (u *storeCases) record(in any) {
	u.mu.Lock()
	defer u.mu.Unlock()
	u.calls++
	u.got = in
}

func (u *storeCases) Page(context.Context) (storefront.PageView, error) {
	u.record(nil)
	logo := spPhoto
	facts := apportal.PageFacts{Published: !u.unpublished, Name: "Alta RPM", Words: portal.GenericWords(), Colour: portal.Azul, Logo: &logo, WhatsAppPhone: "5592999990000"}
	if !u.unpublished {
		facts.Sections = &portal.Sections{Kits: true, Build: true, Tracking: true}
		facts.Info = &portal.Info{Description: "Peças para a sua moto.", Hours: "Seg a sex, 8h às 18h", Extra: []portal.InfoField{{Title: "Garantia", Text: "90 dias"}}}
		facts.Filter = &apportal.PageFilter{AttributeID: spField, Question: "Qual a sua moto?", Name: "Moto", Values: []apportal.FieldValue{{ID: spValue, Label: "CG 160"}}}
		facts.Hero = &apportal.PageHero{Title: "Alta RPM", Text: "Tudo para a sua moto.", CTA: portal.CTAKits, Focal: &apportal.FocalPointView{X: 30, Y: 70}}
	}
	facts.PresentationKey = portal.MotosSport
	if u.facts != nil {
		u.facts(&facts)
	}
	v := storefront.PageView{PageFacts: facts, WhatsAppURL: "https://wa.me/5592999990000?text=Ol%C3%A1"}
	if u.view != nil {
		u.view(&v)
	}
	return v, u.err
}

func spChoices() []appcatalog.StoreOption {
	return []appcatalog.StoreOption{{
		ID: spOption, Name: "Cor da costura", Required: true,
		Choices: []appcatalog.StoreChoice{{ID: spChoice, Label: "Vermelha", ExtraPrice: ctMoney(5000), ExtraDays: 2}},
	}}
}

func spKitView() appcatalog.StoreKit {
	return appcatalog.StoreKit{
		ID: spKit, Name: "Kit Scrambler", Description: "Tudo para a trilha.", Price: ctMoney(90000), SingleItemsTotal: ctMoney(100000),
		Discount: ctMoney(10000), SwapDiscount: catalog.SwapKeepDiscount, TotalDays: 20,
		Items: []appcatalog.StoreKitItem{{
			ItemID: spItem, ItemName: "Banco de couro", Quantity: 1, UnitPrice: ctMoney(100000), ReadyDays: 15, Swappable: true,
			Alternatives: []appcatalog.StoreKitAlternative{{ItemID: shared.ItemID(ctID(310)), ItemName: "Banco alto", UnitPrice: ctMoney(110000), ReadyDays: 10, KitPrice: ctMoney(100000), KitTotalDays: 20}},
			Options:      spChoices(),
		}},
		AttributeValueIDs: []shared.AttributeValueID{spValue}, Photos: []appcatalog.StorePhotoRef{{ID: spPhoto}},
	}
}

func (u *storeCases) Catalog(_ context.Context, fits shared.AttributeValueID) (appcatalog.StoreCatalog, error) {
	u.record(fits)
	return appcatalog.StoreCatalog{
		Categories: []appcatalog.StoreCategory{{ID: spCat, Name: "Bancos"}},
		Items: []appcatalog.StoreItem{
			{
				ID: spItem, Name: "Banco de couro", Description: "Couro legítimo.", CategoryID: spCat, Price: ctMoney(100000), ReadyDays: 15,
				AttributeValueIDs: []shared.AttributeValueID{spValue}, Options: spChoices(), Photos: []appcatalog.StorePhotoRef{{ID: spPhoto}},
			},
			{ID: shared.ItemID(ctID(311)), Name: "Pedal", Price: ctMoney(5000), ReadyDays: 3},
		},
		Kits: []appcatalog.StoreKit{spKitView()},
	}, u.err
}

func (u *storeCases) Kit(_ context.Context, id shared.KitID) (appcatalog.StoreKit, error) {
	u.record(id)
	return spKitView(), u.err
}

func spQuoteView() apporder.StoreQuoteView {
	return apporder.StoreQuoteView{
		Lines: []apporder.StoreQuoteLine{
			{Price: ctMoney(105000), Items: []apporder.StoreQuoteItem{{Name: "Banco de couro", Quantity: 1, UnitPrice: ctMoney(100000), Options: []string{"Cor da costura: Vermelha"}}}},
			{Kit: &apporder.StoreKitRef{ID: spKit, Name: "Kit Scrambler"}, Price: ctMoney(90000), Items: []apporder.StoreQuoteItem{{Name: "Banco de couro", Quantity: 1, UnitPrice: ctMoney(100000), ReadyNow: true}}},
		},
		Total: ctMoney(195000), Deposit: ctMoney(97500), DepositPercent: 50, ReadyBy: spDate(28), FreightToAgree: true,
	}
}

func (u *storeCases) Quote(_ context.Context, in apporder.StoreQuoteInput) (apporder.StoreQuoteView, error) {
	u.record(in)
	v := spQuoteView()
	if u.shipping {
		v.Freight, v.Total, v.FreightToAgree = ctMoney(2000), ctMoney(197000), false
		v.Shipping = &apporder.StoreShippingChoice{Name: "Correios SEDEX", Days: 3}
	}
	v.Minimum = ctMoney(500)
	if u.checkout {
		v.PayNow = &apporder.StoreCheckoutDue{Kind: order.PaymentDeposit, Amount: ctMoney(500), Raised: true}
	}
	if u.below {
		v.BelowMinimum, v.ShortOfMinimum = true, ctMoney(150)
	}
	return v, u.err
}

func (u *storeCases) ShippingQuote(_ context.Context, in apporder.StoreShippingInput) (apporder.StoreShippingView, error) {
	u.record(in)
	return apporder.StoreShippingView{
		Options: []apporder.StoreShippingOption{
			{ID: shipping.RuleOptionID(shRule), Name: "Entrega local", Price: ctMoney(0), Days: 2, Free: true},
			{ID: "me-2", Name: "Correios SEDEX", Price: ctMoney(3100), Days: 3},
		},
		CarrierFailed: true,
	}, u.err
}

func (u *storeCases) Place(_ context.Context, in apporder.StorePlaceInput) (storefront.PlacedView, error) {
	u.record(in)
	if u.err != nil {
		return storefront.PlacedView{}, u.err
	}
	v := storefront.PlacedView{
		StorePlacedView: apporder.StorePlacedView{
			Number: "P-0231", Total: ctMoney(195000), Deposit: ctMoney(97500), ReadyBy: spDate(28),
			TrackingURL: "https://altarpm.encomendo.com.br/p/abc", Replayed: in.Idempotency.Key == "replay", ContactEmail: in.Contact.Email,
			Handover: in.Handover,
		},
		WhatsAppURL:       "https://wa.me/5592999990000?text=Ol%C3%A1",
		ConfirmationEmail: in.Contact.Email != "",
	}
	if u.shipping {
		v.Freight, v.Shipping = ctMoney(2000), &apporder.StoreShippingChoice{Name: "Correios SEDEX", Days: 3}
	}
	if v.Replayed {
		v.TrackingURL, v.ConfirmationEmail = "", false
	}
	if u.checkout {
		v.PaymentTerm = &apporder.StoreCheckoutView{Kind: order.PaymentBalance, Amount: ctMoney(195000), ExpiresAt: ctWhen.Add(24 * time.Hour)}
		return v, nil
	}
	if !u.noPix {
		v.Pix = &storefront.PixView{Kind: portal.PixEmail, Key: "loja@altarpm.com.br", Receiver: "Alta RPM"}
	}
	return v, nil
}

func spClientView(awaiting bool) apporder.ClientOrderView {
	logo := spPhoto
	v := apporder.ClientOrderView{
		Store:  apporder.ClientStoreView{Name: "Alta RPM", Slug: "altarpm", HasLogo: true, Logo: &logo},
		Number: "P-0231",
		Steps: []apporder.TrackingStep{
			{Label: "Aguardando o sinal", State: apporder.StepCurrent}, {Label: "Separando as peças", State: apporder.StepUpcoming},
		},
		AwaitingDeposit: awaiting, Handover: order.HandoverPickup, PickupAddress: "Av. Djalma Batista, 100",
		Items: []apporder.ClientItem{
			{Name: "Banco de couro", Quantity: 1, Options: []string{"Cor da costura: Vermelha"}},
			{Name: "Pedal", Quantity: 2, Options: []string{}, State: order.ClientWaiting},
		},
		Total: ctMoney(195000), Paid: ctMoney(0), BalanceDue: ctMoney(195000), DepositDue: ctMoney(97500),
	}
	if !awaiting {
		d := spDate(28)
		v.DeliveryDate = &d
	}
	return v
}

func (u *storeCases) Track(_ context.Context, token shared.Secret) (storefront.TrackingView, error) {
	u.record(token)
	if u.err != nil {
		return storefront.TrackingView{}, u.err
	}
	v := storefront.TrackingView{Order: spClientView(true), WhatsAppURL: "https://wa.me/5592999990000?text=Ol%C3%A1"}
	if u.checkout {
		v.Order.Cancelled, v.Order.AwaitingDeposit = true, false
		v.Order.PaymentTerm = &apporder.ClientCheckoutView{
			State: order.CheckoutExpired, Kind: order.PaymentBalance, Amount: ctMoney(195000), ExpiresAt: ctWhen, Late: order.LateToRefund,
		}
		return v, nil
	}
	if u.shipping {
		v.Order.Handover, v.Order.PickupAddress = order.HandoverDelivery, ""
		v.Order.Freight, v.Order.Shipping = ctMoney(2000), &apporder.StoreShippingChoice{Name: "Correios SEDEX", Days: 3}
		v.Order.Shipments = []apporder.ClientShipmentView{{
			Carrier: shipping.CarrierCorreios, CarrierName: "Correios", ServiceName: "SEDEX", Code: "AA123456789BR",
			Site: "https://rastreamento.correios.com.br/", State: apporder.ShipmentPosted, PostedAt: &ctWhen,
			Events: []apporder.ClientEventView{{Kind: shipping.EventPosted, At: ctWhen}},
		}}
	}
	if !u.noPix {
		v.Pix = &storefront.PixView{Kind: portal.PixPhone, Key: "+5592999990000"}
	}
	return v, nil
}

func (u *storeCases) Claim(_ context.Context, token shared.Secret) (apporder.ClaimResult, error) {
	u.record(token)
	return apporder.ClaimResult{Outcome: apporder.ClaimClaimed}, u.err
}

func (u *storeCases) Photo(_ context.Context, id shared.PhotoID) (string, error) {
	u.record(id)
	return u.photoKey, u.err
}

func (u *storeCases) Head(context.Context) (storefront.HeadView, error) {
	u.record(nil)
	return u.head, u.err
}

// photoSigner is a fake PhotoSigner.
type photoSigner struct {
	key string
	ttl time.Duration
	err error
}

func (s *photoSigner) SignGet(_ context.Context, key string, ttl time.Duration) (string, time.Time, error) {
	s.key, s.ttl = key, ttl
	return "https://files.example/" + key + "?sig=1", time.Time{}, s.err
}

// spLimiter counts the calls and refuses once refuse is set.
type spLimiter struct {
	mu     sync.Mutex
	keys   []string
	refuse bool
}

func (l *spLimiter) Allow(_ context.Context, key string, _ int, _ time.Duration) (bool, time.Duration) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.keys = append(l.keys, key)
	if l.refuse {
		return false, 30 * time.Second
	}
	return true, 0
}

type spHarness struct {
	uc      *storeCases
	limiter *spLimiter
	signer  *photoSigner
	h       *handler.Store
}

func newStoreHarness(t *testing.T) *spHarness {
	t.Helper()
	p, err := ratelimit.NewPseudonyms([]byte(strings.Repeat("k", ratelimit.MinKeyLength)))
	if err != nil {
		t.Fatal(err)
	}
	s := &spHarness{uc: &storeCases{photoKey: "t/x/portal/logo/1"}, limiter: &spLimiter{}, signer: &photoSigner{}}
	s.h, err = handler.NewStore(handler.StoreDeps{
		UseCases: s.uc, Limiter: s.limiter, Pseudonyms: p, Photos: s.signer, Log: slog.New(slog.DiscardHandler),
	})
	if err != nil {
		t.Fatal(err)
	}
	return s
}

// spRequest is one call of the store page: its path, a body, a client
// logged in or not.
type spRequest struct {
	method, path, body string
	client             bool
	// other is a second client account, for a call that tells accounts apart.
	other   bool
	headers map[string]string
}

// serve sends q through a mux of the store routes, in a store page scope
// as the Host middleware sets it, and checks the answer against the
// contract.
func (s *spHarness) serve(t *testing.T, q spRequest) (*httptest.ResponseRecorder, *http.Request) {
	t.Helper()
	mux := http.NewServeMux()
	const base = "/api/v1/store"
	for pattern, fn := range map[string]http.HandlerFunc{
		"GET " + base + "/page":                 s.h.Page,
		"GET " + base + "/catalog":              s.h.Catalog,
		"GET " + base + "/kits/{kitId}":         s.h.Kit,
		"POST " + base + "/quote":               s.h.Quote,
		"POST " + base + "/shipping/quote":      s.h.ShippingQuote,
		"POST " + base + "/orders":              s.h.Place,
		"GET " + base + "/track/{token}":        s.h.Track,
		"POST " + base + "/track/{token}/claim": s.h.Claim,
		"GET " + base + "/photos/{photoId}":     s.h.Photo,
		"GET " + base + "/head":                 s.h.Head,
	} {
		mux.HandleFunc(pattern, fn)
	}
	var r *http.Request
	if q.body == "" {
		r = httptest.NewRequest(q.method, q.path, nil)
	} else {
		r = httptest.NewRequest(q.method, q.path, strings.NewReader(q.body))
		r.Header.Set("Content-Type", "application/json")
	}
	for k, v := range q.headers {
		r.Header.Set(k, v)
	}
	ctx := appshared.WithScope(r.Context(), appshared.Scope{TenantID: spStore, Store: true})
	if q.client || q.other {
		account := clientID
		if q.other {
			account = shared.ClientAccountID(ctID(999))
		}
		p, err := shared.NewClientPrincipal(account)
		if err != nil {
			t.Fatal(err)
		}
		ctx = authz.WithPrincipal(ctx, p)
	}
	r = r.WithContext(ctx)
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, r)
	return rec, r
}

// call is serve plus the contract check.
func (s *spHarness) call(t *testing.T, q spRequest) *httptest.ResponseRecorder {
	t.Helper()
	rec, r := s.serve(t, q)
	checkContract(t, r, rec)
	return rec
}

func spPath(id fmt.Stringer, format string) string { return fmt.Sprintf(format, id) }

const spOrderBody = `{"lines":[{"itemId":"01936d1e-8b5a-7c2e-9f3a-000000000301","quantity":1}],"handover":"pickup",` +
	`"contact":{"name":"Maria Souza","phone":"5592988887777","email":"maria@example.com","note":"Sem pressa","document":{"kind":"cpf","value":"529.982.247-25"}},` +
	`"expected":{"totalCents":195000,"readyBy":"2026-12-28"}}`

func TestStorePage_Published(t *testing.T) {
	t.Parallel()
	s := newStoreHarness(t)
	rec := s.call(t, spRequest{method: "GET", path: "/api/v1/store/page"})
	body := rec.Body.String()
	if rec.Code != 200 || !strings.Contains(body, `"logo":{"url":"/api/v1/store/photos/`+spPhoto.String()+`"}`) ||
		!strings.Contains(body, `"filter":{`) || !strings.Contains(body, `"whatsappUrl":"https://wa.me/`) ||
		!strings.Contains(body, `"presentationKey":"motos_sport"`) ||
		!strings.Contains(body, `"hero":{"title":"Alta RPM","text":"Tudo para a sua moto.","cta":"kits","focalPoint":{"x":30,"y":70}}`) {
		t.Errorf("%d %s", rec.Code, body)
	}
	s.uc.unpublished = true
	rec = s.call(t, spRequest{method: "GET", path: "/api/v1/store/page", client: true})
	body = rec.Body.String()
	if rec.Code != 200 || !strings.Contains(body, `"published":false`) || strings.Contains(body, `"sections"`) || strings.Contains(body, `"info"`) ||
		strings.Contains(body, `"hero"`) || !strings.Contains(body, `"presentationKey":"motos_sport"`) {
		t.Errorf("an unpublished page = %d %s", rec.Code, body)
	}
}

func TestStoreCatalog(t *testing.T) {
	t.Parallel()
	s := newStoreHarness(t)
	rec := s.call(t, spRequest{method: "GET", path: "/api/v1/store/catalog"})
	if body := rec.Body.String(); rec.Code != 200 || !strings.Contains(body, `"/api/v1/store/photos/`) || strings.Contains(body, "attributes") {
		t.Errorf("%d %s", rec.Code, body)
	}
	rec = s.call(t, spRequest{method: "GET", path: "/api/v1/store/catalog?fits=" + spValue.String()})
	if got, _ := s.uc.got.(shared.AttributeValueID); rec.Code != 200 || got != spValue {
		t.Errorf("fits = %v, want %v (%d)", s.uc.got, spValue, rec.Code)
	}
	rec = s.call(t, spRequest{method: "GET", path: "/api/v1/store/catalog?fits=nope"})
	if p := clientProblem(t, rec); rec.Code != 400 || p["code"] != "invalid" {
		t.Errorf("a bad fits = %d %v", rec.Code, p)
	}
	s.uc.err = storefront.ErrNotPublished
	rec = s.call(t, spRequest{method: "GET", path: "/api/v1/store/catalog"})
	if p := clientProblem(t, rec); rec.Code != 404 || p["code"] != "store_not_published" {
		t.Errorf("an unpublished catalog = %d %v", rec.Code, p)
	}
}

func TestStoreKit(t *testing.T) {
	t.Parallel()
	s := newStoreHarness(t)
	rec := s.call(t, spRequest{method: "GET", path: spPath(spKit, "/api/v1/store/kits/%s")})
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), `"swapDiscount":"keep"`) {
		t.Errorf("%d %s", rec.Code, rec.Body.String())
	}
	for name, c := range map[string]struct {
		path string
		err  error
		code string
	}{
		"not an id":   {"/api/v1/store/kits/xyz", nil, "not_found"},
		"no such kit": {spPath(spKit, "/api/v1/store/kits/%s"), shared.ErrNotFound, "not_found"},
	} {
		s.uc.err = c.err
		rec := s.call(t, spRequest{method: "GET", path: c.path})
		if p := clientProblem(t, rec); rec.Code != 404 || p["code"] != c.code {
			t.Errorf("%s: %d %v", name, rec.Code, p)
		}
	}
}

func TestStoreQuote(t *testing.T) {
	t.Parallel()
	s := newStoreHarness(t)
	body := `{"lines":[{"itemId":"` + spItem.String() + `","quantity":1}],"handover":"delivery"}`
	rec := s.call(t, spRequest{method: "POST", path: "/api/v1/store/quote", body: body})
	in, _ := s.uc.got.(apporder.StoreQuoteInput)
	if rec.Code != 200 || in.Handover != order.HandoverDelivery || len(in.Lines) != 1 || !strings.Contains(rec.Body.String(), `"freightToAgree":true`) {
		t.Errorf("%d %s, input %+v", rec.Code, rec.Body.String(), in)
	}
	for name, c := range map[string]struct {
		body string
		err  error
		want int
		code string
	}{
		"no lines":      {`{"handover":"pickup"}`, nil, 400, "invalid"},
		"unknown field": {`{"lines":[],"handover":"pickup","terms":{}}`, nil, 400, "invalid"},
		"not on store":  {body, &appcatalog.NotOnStoreError{Line: 0}, 404, "not_on_store"},
		"unpublished":   {body, storefront.ErrNotPublished, 404, "store_not_published"},
	} {
		s.uc.err = c.err
		rec := s.call(t, spRequest{method: "POST", path: "/api/v1/store/quote", body: c.body})
		if p := clientProblem(t, rec); rec.Code != c.want || p["code"] != c.code {
			t.Errorf("%s: %d %v", name, rec.Code, p)
		}
	}
}

func TestStorePlace_Created(t *testing.T) {
	t.Parallel()
	s := newStoreHarness(t)
	rec := s.call(t, spRequest{method: "POST", path: "/api/v1/store/orders", body: spOrderBody, headers: map[string]string{"Idempotency-Key": "k-1"}})
	in, _ := s.uc.got.(apporder.StorePlaceInput)
	body := rec.Body.String()
	if rec.Code != 201 || !strings.Contains(body, `"trackingUrl":"https://altarpm.encomendo.com.br/p/abc"`) || !strings.Contains(body, `"pix":{`) ||
		in.Idempotency.Key != "k-1" || in.Expected.TotalCents != 195000 || in.Contact.Phone != "5592988887777" {
		t.Errorf("%d %s, input %+v", rec.Code, body, in)
	}
	wantNoStore(t, rec)
	// The email address and the note are not echoed back.
	for _, leak := range []string{"maria@example.com", "Sem pressa", "Maria"} {
		if strings.Contains(body, leak) {
			t.Errorf("the answer repeats %q: %s", leak, body)
		}
	}
	// One phone is counted: the per-phone limit.
	if len(s.limiter.keys) != 1 || !strings.HasPrefix(s.limiter.keys[0], "g:rl:store-order:phone:") {
		t.Errorf("limiter keys = %v, want one store-order phone key", s.limiter.keys)
	}
}

func TestStorePlace_ReplayHasNoLink(t *testing.T) {
	t.Parallel()
	s := newStoreHarness(t)
	s.uc.noPix = true
	rec := s.call(t, spRequest{method: "POST", path: "/api/v1/store/orders", body: spOrderBody, headers: map[string]string{"Idempotency-Key": "replay"}})
	if body := rec.Body.String(); rec.Code != 201 || strings.Contains(body, "trackingUrl") || !strings.Contains(body, `"replayed":true`) || strings.Contains(body, `"pix"`) {
		t.Errorf("%d %s", rec.Code, body)
	}
}

func TestStorePlace_Refusals(t *testing.T) {
	t.Parallel()
	key := map[string]string{"Idempotency-Key": "k-1"}
	changed := &apporder.QuoteChangedError{Quote: spQuoteView()}
	for name, c := range map[string]struct {
		body    string
		err     error
		headers map[string]string
		want    int
		code    string
	}{
		"honeypot filled": {strings.Replace(spOrderBody, `"expected"`, `"website":"http://spam.example","expected"`, 1), nil, key, 400, "invalid"},
		"no contact":      {`{"lines":[{"itemId":"` + spItem.String() + `","quantity":1}],"handover":"pickup","expected":{"totalCents":1,"readyBy":"2026-12-28"}}`, nil, key, 400, "invalid"},
		"bad date":        {strings.Replace(spOrderBody, "2026-12-28", "28/12", 1), nil, key, 400, "invalid"},
		"quote changed":   {spOrderBody, fmt.Errorf("place store order: %w", changed), key, 409, "store_quote_changed"},
		"not on store":    {spOrderBody, fmt.Errorf("place: %w", &appcatalog.NotOnStoreError{Line: 0}), key, 404, "not_on_store"},
		"unpublished":     {spOrderBody, storefront.ErrNotPublished, key, 404, "store_not_published"},
		"no key":          {spOrderBody, apporder.ErrIdempotencyKeyRequired, nil, 400, "idempotency_key_required"},
		"key reused":      {spOrderBody, appshared.ErrIdempotencyKeyReused, key, 422, "idempotency_key_reused"},
	} {
		s := newStoreHarness(t)
		s.uc.err = c.err
		rec := s.call(t, spRequest{method: "POST", path: "/api/v1/store/orders", body: c.body, headers: c.headers})
		p := clientProblem(t, rec)
		if rec.Code != c.want || p["code"] != c.code {
			t.Errorf("%s: %d %v, want %d %s", name, rec.Code, p, c.want, c.code)
		}
		if c.code == "store_quote_changed" {
			if q, _ := p["quote"].(map[string]any); q == nil || q["freightToAgree"] != true {
				t.Errorf("store_quote_changed carries %v, want the new quote", p["quote"])
			}
		}
		if c.code == "not_on_store" {
			if e, _ := p["errors"].([]any); len(e) != 1 || e[0].(map[string]any)["field"] != "lines[0]" {
				t.Errorf("not_on_store errors = %v, want lines[0]", p["errors"])
			}
		}
	}
}

// The idempotency hash covers who placed the order: the same key and body
// from a visitor, from one client account and from another hash differently,
// so no one replays another's order (ADR 0033, security review of 7.13).
func TestStorePlace_KeyHashCoversTheClientAccount(t *testing.T) {
	t.Parallel()
	keyFor := func(q spRequest) [32]byte {
		s := newStoreHarness(t)
		q.method, q.path, q.body = "POST", "/api/v1/store/orders", spOrderBody
		q.headers = map[string]string{"Idempotency-Key": "k-1"}
		if rec := s.call(t, q); rec.Code != 201 {
			t.Fatalf("%d %s", rec.Code, rec.Body.String())
		}
		in, _ := s.uc.got.(apporder.StorePlaceInput)
		return in.Idempotency.RequestHash
	}
	visitor, a, b := keyFor(spRequest{}), keyFor(spRequest{client: true}), keyFor(spRequest{other: true})
	if visitor == a || visitor == b || a == b {
		t.Errorf("a visitor, account A and account B hashed alike: %x %x %x", visitor, a, b)
	}
	if again := keyFor(spRequest{client: true}); again != a {
		t.Error("the same account's retry hashed differently")
	}
}

// A honeypot answer never reaches the use case, and a phone limit that is
// used up answers 429 before it.
func TestStorePlace_PhoneLimit(t *testing.T) {
	t.Parallel()
	s := newStoreHarness(t)
	s.limiter.refuse = true
	rec := s.call(t, spRequest{method: "POST", path: "/api/v1/store/orders", body: spOrderBody, headers: map[string]string{"Idempotency-Key": "k-1"}})
	if p := clientProblem(t, rec); rec.Code != 429 || p["code"] != "rate_limited" || rec.Header().Get("Retry-After") != "30" || s.uc.calls != 0 {
		t.Errorf("%d %v, %d calls", rec.Code, p, s.uc.calls)
	}
}

func TestStoreTrack(t *testing.T) {
	t.Parallel()
	s := newStoreHarness(t)
	rec := s.call(t, spRequest{method: "GET", path: "/api/v1/store/track/" + spToken.Reveal()})
	body := rec.Body.String()
	if got, _ := s.uc.got.(shared.Secret); rec.Code != 200 || got != spToken || !strings.Contains(body, `"awaitingDeposit":true`) ||
		strings.Contains(body, "deliveryDate") || !strings.Contains(body, `"pix":{`) {
		t.Errorf("%d %s", rec.Code, body)
	}
	wantNoStore(t, rec)
	// Every failure, the token's shape included, is the same 404.
	for name, c := range map[string]struct {
		token string
		err   error
	}{
		"malformed": {"abc", nil}, "too long": {strings.Repeat("A", 200), nil}, "not found": {spToken.Reveal(), apporder.ErrTrackingNotFound},
		"another store's, wrapped": {spToken.Reveal(), fmt.Errorf("track: %w", apporder.ErrTrackingNotFound)},
	} {
		s.uc.err = c.err
		s.uc.calls = 0
		rec := s.call(t, spRequest{method: "GET", path: "/api/v1/store/track/" + c.token})
		p := clientProblem(t, rec)
		if rec.Code != 404 || p["code"] != "tracking_not_found" {
			t.Errorf("%s: %d %v, want 404 tracking_not_found", name, rec.Code, p)
		}
		if name == "malformed" && s.uc.calls != 0 {
			t.Error("a malformed token reached the use case")
		}
	}
}

func TestStoreClaim(t *testing.T) {
	t.Parallel()
	path := "/api/v1/store/track/" + spToken.Reveal() + "/claim"
	s := newStoreHarness(t)
	rec := s.call(t, spRequest{method: "POST", path: path, body: `{}`, client: true})
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), `"result":"claimed"`) {
		t.Errorf("%d %s", rec.Code, rec.Body.String())
	}
	if len(s.limiter.keys) != 1 || !strings.HasPrefix(s.limiter.keys[0], "g:rl:store-claim:client:") {
		t.Errorf("limiter keys = %v, want one store-claim client key", s.limiter.keys)
	}
	// No client: 401 before the account's budget or the use case.
	s = newStoreHarness(t)
	rec = s.call(t, spRequest{method: "POST", path: path, body: `{}`})
	if p := clientProblem(t, rec); rec.Code != 401 || p["code"] != "unauthenticated" || s.uc.calls != 0 || len(s.limiter.keys) != 0 || rec.Header().Get("WWW-Authenticate") == "" {
		t.Errorf("no client = %d %v, %d calls", rec.Code, p, s.uc.calls)
	}
	for name, c := range map[string]struct {
		err  error
		want int
		code string
	}{
		"another account": {fmt.Errorf("claim: %w", order.ErrClaimedByOther), 409, "claimed_by_other"},
		"unknown":         {apporder.ErrTrackingNotFound, 404, "tracking_not_found"},
	} {
		s := newStoreHarness(t)
		s.uc.err = c.err
		rec := s.call(t, spRequest{method: "POST", path: path, body: `{}`, client: true})
		if p := clientProblem(t, rec); rec.Code != c.want || p["code"] != c.code {
			t.Errorf("%s: %d %v", name, rec.Code, p)
		}
	}
	// A body with a field is refused: the call takes none.
	s = newStoreHarness(t)
	if rec := s.call(t, spRequest{method: "POST", path: path, body: `{"x":1}`, client: true}); rec.Code != 400 {
		t.Errorf("a body with a field = %d", rec.Code)
	}
	s.limiter.refuse = true
	if rec := s.call(t, spRequest{method: "POST", path: path, body: `{}`, client: true}); rec.Code != 429 {
		t.Errorf("a used-up claim budget = %d", rec.Code)
	}
}

func TestStorePhoto_Redirects(t *testing.T) {
	t.Parallel()
	s := newStoreHarness(t)
	rec := s.call(t, spRequest{method: "GET", path: spPath(spPhoto, "/api/v1/store/photos/%s")})
	h := rec.Header()
	if rec.Code != 302 || h.Get("Location") != "https://files.example/t/x/portal/logo/1?sig=1" || h.Get("Cache-Control") != "public, max-age=600" ||
		h.Get("Cross-Origin-Resource-Policy") != "same-site" || s.signer.ttl != time.Hour || s.signer.key != "t/x/portal/logo/1" {
		t.Errorf("%d %v, signed %q for %v", rec.Code, h, s.signer.key, s.signer.ttl)
	}
	for name, c := range map[string]struct {
		path string
		err  error
		code string
	}{
		"not an id":   {"/api/v1/store/photos/xyz", nil, "not_found"},
		"not a photo": {spPath(spPhoto, "/api/v1/store/photos/%s"), appcatalogPhotoMissing(), "not_found"},
		"unpublished": {spPath(spPhoto, "/api/v1/store/photos/%s"), storefront.ErrNotPublished, "store_not_published"},
	} {
		s := newStoreHarness(t)
		s.uc.err = c.err
		rec := s.call(t, spRequest{method: "GET", path: c.path})
		p := clientProblem(t, rec)
		if rec.Code != 404 || p["code"] != c.code || rec.Header().Get("Location") != "" {
			t.Errorf("%s: %d %v", name, rec.Code, p)
		}
	}
	// A signing failure is a failure, never a redirect to nowhere.
	s = newStoreHarness(t)
	s.signer.err = shared.ErrUnavailable
	if rec := s.call(t, spRequest{method: "GET", path: spPath(spPhoto, "/api/v1/store/photos/%s")}); rec.Code != 503 {
		t.Errorf("a failed signature = %d", rec.Code)
	}
}

func appcatalogPhotoMissing() error { return catalog.ErrPhotoNotFound }
