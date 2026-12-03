package storefront_test

import (
	"context"
	"errors"
	"net/url"
	"strings"
	"testing"

	appcatalog "github.com/bergsantana/encomendo/backend/internal/app/catalog"
	apporder "github.com/bergsantana/encomendo/backend/internal/app/order"
	apportal "github.com/bergsantana/encomendo/backend/internal/app/portal"
	appshared "github.com/bergsantana/encomendo/backend/internal/app/shared"
	"github.com/bergsantana/encomendo/backend/internal/app/shared/authz"
	"github.com/bergsantana/encomendo/backend/internal/app/storefront"
	"github.com/bergsantana/encomendo/backend/internal/app/storefront/fake"
	apptenancy "github.com/bergsantana/encomendo/backend/internal/app/tenancy"
	"github.com/bergsantana/encomendo/backend/internal/domain/catalog"
	"github.com/bergsantana/encomendo/backend/internal/domain/portal"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
	"github.com/bergsantana/encomendo/backend/internal/testkit"
)

const storePhone = "5592999990000"

type rig struct {
	tenant  shared.TenantID
	pages   *fake.Pages
	catalog *fake.Catalog
	orders  *fake.Orders
	mail    *fake.Confirmations
	limiter *fake.Limiter
	svc     *storefront.Service
}

// newRig is a published store "Alta RPM" with a PIX key, a WhatsApp number
// and a placed order answer with an email.
func newRig(t *testing.T) *rig {
	t.Helper()
	r := &rig{
		tenant: shared.TenantID(testkit.NextID()), pages: fake.NewPages(), catalog: fake.NewCatalog(),
		orders: &fake.Orders{}, mail: &fake.Confirmations{}, limiter: fake.NewLimiter(3),
	}
	r.pages.Facts = apportal.PageFacts{
		Published: true, Name: "Alta RPM", Words: portal.GenericWords(), WhatsAppPhone: storePhone,
		Info: &portal.Info{Description: "Peças para a sua moto."},
	}
	r.pages.Key = portal.PixKey{Kind: portal.PixEmail, Value: "loja@altarpm.com.br", Receiver: "Alta RPM"}
	r.orders.QuoteView = apporder.StoreQuoteView{Lines: []apporder.StoreQuoteLine{{
		Price: testkit.BRL(t, 20000),
		Items: []apporder.StoreQuoteItem{{Name: "Banco", Quantity: 2, UnitPrice: testkit.BRL(t, 10000), Options: []string{"Cor: Preto"}}},
	}}}
	r.orders.PlacedView = apporder.StorePlacedView{
		Number: "P-0231", Total: testkit.BRL(t, 20000), Deposit: testkit.BRL(t, 6000), ReadyBy: testkit.Date(t, "2026-12-10"),
		Lines:       r.orders.QuoteView.Lines,
		TrackingURL: "https://altarpm.encomendo.com.br/p/abc", ContactEmail: "maria@example.com",
	}
	r.svc = storefront.NewService(storefront.Deps{
		Pages: r.pages, Catalog: r.catalog, Orders: r.orders,
		Store:         &fake.Store{Defaults: apptenancy.StoreDefaultsView{Slug: "altarpm", StoreName: "Alta RPM"}},
		Confirmations: r.mail, Links: fake.Links{}, Limiter: r.limiter, BaseDomain: "encomendo.com.br",
	})
	return r
}

// page is a store page request, with nobody logged in.
func (r *rig) page() context.Context {
	return appshared.WithScope(context.Background(), appshared.Scope{TenantID: r.tenant, Store: true})
}

func (r *rig) unpublish() {
	r.pages.Facts = apportal.PageFacts{Name: "Alta RPM", Words: portal.GenericWords(), WhatsAppPhone: storePhone}
}

func placeIn(email string) apporder.StorePlaceInput {
	return apporder.StorePlaceInput{
		Contact: apporder.ContactInput{Name: "Maria Souza", Phone: "5592988887777", Email: email, Note: "Sem pressa, obrigada"},
	}
}

// text is the wa.me text of link, decoded.
func text(t *testing.T, link string) string {
	t.Helper()
	u, err := url.Parse(link)
	if err != nil {
		t.Fatal(err)
	}
	return u.Query().Get("text")
}

func TestPage_Unpublished(t *testing.T) {
	t.Parallel()
	r := newRig(t)
	logo := shared.PhotoID(testkit.NextID())
	r.unpublish()
	r.pages.Facts.Logo = &logo
	// A port that returned more than an unpublished page may show.
	r.pages.Facts.Sections = &portal.Sections{}
	r.pages.Facts.Info = &portal.Info{Description: "x"}
	r.pages.Facts.Filter = &apportal.PageFilter{}
	r.pages.Facts.PresentationKey = portal.MotosSport
	r.pages.Facts.Hero = &apportal.PageHero{Title: "Olá"}
	r.pages.Facts.Header = &apportal.PageHeader{Brand: portal.HeaderName, Links: []apportal.PageLink{{Label: "Kits", Target: portal.TargetKits}}}
	r.pages.Facts.Strip = &apportal.PageStrip{}
	r.pages.Facts.CatalogDisplay = &portal.CatalogDisplay{}
	r.pages.Facts.Footer = &apportal.PageFooter{}
	footer := shared.PhotoID(testkit.NextID())
	r.pages.Facts.FooterImage = &footer
	portHeader := r.pages.Facts.Header

	got, err := r.svc.Page(r.page())
	if err != nil {
		t.Fatal(err)
	}
	if got.Hero != nil || got.PresentationKey != portal.MotosSport {
		t.Errorf("an unpublished page has hero %+v, style %q; want no hero and its style", got.Hero, got.PresentationKey)
	}
	if got.Published || got.Name != "Alta RPM" || got.Logo == nil || got.Words.Items != "Itens" {
		t.Errorf("page = %+v", got)
	}
	if got.Sections != nil || got.Info != nil || got.Filter != nil {
		t.Errorf("an unpublished page shows sections, filter or information: %+v", got)
	}
	if got.Strip != nil || got.CatalogDisplay != nil || got.Footer != nil || got.FooterImage != nil {
		t.Errorf("an unpublished page shows its strip, price display or footer: %+v", got)
	}
	if got.Header == nil || len(got.Header.Links) != 0 {
		t.Errorf("an unpublished page's header = %+v, want it without links", got.Header)
	}
	if len(portHeader.Links) != 1 {
		t.Errorf("dropping the links changed the port's header: %+v", portHeader)
	}
	if want := "https://wa.me/" + storePhone; !strings.HasPrefix(got.WhatsAppURL, want) {
		t.Errorf("whatsapp = %q, want a link to %s", got.WhatsAppURL, want)
	}
	if text(t, got.WhatsAppURL) != "Olá! Vim pela página da loja." {
		t.Errorf("whatsapp text = %q", text(t, got.WhatsAppURL))
	}
}

func TestPage_PublishedPassesTheStyleAndHeroThrough(t *testing.T) {
	t.Parallel()
	r := newRig(t)
	r.pages.Facts.PresentationKey = portal.MotosSport
	r.pages.Facts.Hero = &apportal.PageHero{Title: "Olá", CTA: portal.CTAKits}

	got, err := r.svc.Page(r.page())

	if err != nil || got.PresentationKey != portal.MotosSport || got.Hero == nil || got.Hero.Title != "Olá" {
		t.Errorf("page = key %q, hero %+v, %v", got.PresentationKey, got.Hero, err)
	}
}

func TestPage_NoWhatsAppNoLink(t *testing.T) {
	t.Parallel()
	r := newRig(t)
	r.pages.Facts.WhatsAppPhone = ""
	got, err := r.svc.Page(r.page())
	if err != nil || got.WhatsAppURL != "" {
		t.Errorf("Page = %+v, %v; want no link", got, err)
	}
}

func TestPage_NoTenant(t *testing.T) {
	t.Parallel()
	r := newRig(t)
	if _, err := r.svc.Page(context.Background()); !errors.Is(err, authz.ErrNotStore) {
		t.Errorf("err = %v, want ErrNotStore", err)
	}
}

// Every store page read refuses a scope that isn't the store page's, even
// though its data is public: a staff or unmarked tenant scope never reads the
// store page (security review of 7.9). Head answers Encomendo's own tags.
func TestReads_StoreScopeOnly(t *testing.T) {
	t.Parallel()
	r := newRig(t)
	unmarked := appshared.WithScope(context.Background(), appshared.Scope{TenantID: r.tenant})
	if _, err := r.svc.Page(unmarked); !errors.Is(err, authz.ErrNotStore) {
		t.Errorf("Page = %v", err)
	}
	if _, err := r.svc.Catalog(unmarked, shared.AttributeValueID{}); !errors.Is(err, authz.ErrNotStore) {
		t.Errorf("Catalog = %v", err)
	}
	if _, err := r.svc.Kit(unmarked, shared.KitID{}); !errors.Is(err, authz.ErrNotStore) {
		t.Errorf("Kit = %v", err)
	}
	if _, err := r.svc.Photo(unmarked, shared.PhotoID{}); !errors.Is(err, authz.ErrNotStore) {
		t.Errorf("Photo = %v", err)
	}
	head, err := r.svc.Head(unmarked)
	if err != nil || !head.Default {
		t.Errorf("Head = %+v, %v; want the default tags", head, err)
	}
}

func TestCatalog_UnpublishedRefused(t *testing.T) {
	t.Parallel()
	r := newRig(t)
	r.unpublish()
	kit := shared.KitID(testkit.NextID())
	r.catalog.Content.Kits = []appcatalog.StoreKit{{ID: kit, Name: "Kit"}}

	if _, err := r.svc.Catalog(r.page(), shared.AttributeValueID{}); !errors.Is(err, storefront.ErrNotPublished) {
		t.Errorf("Catalog err = %v, want ErrNotPublished", err)
	}
	if _, err := r.svc.Kit(r.page(), kit); !errors.Is(err, storefront.ErrNotPublished) {
		t.Errorf("Kit err = %v, want ErrNotPublished", err)
	}
	if !errors.Is(storefront.ErrNotPublished, shared.ErrNotFound) {
		t.Error("ErrNotPublished does not match ErrNotFound")
	}
}

func TestCatalog_FitsFilter(t *testing.T) {
	t.Parallel()
	r := newRig(t)
	cb := shared.AttributeValueID(testkit.NextID())
	xre := shared.AttributeValueID(testkit.NextID())
	r.catalog.Content = appcatalog.StoreCatalog{
		Items: []appcatalog.StoreItem{
			{Name: "Banco CB", AttributeValueIDs: []shared.AttributeValueID{cb}},
			{Name: "Banco XRE", AttributeValueIDs: []shared.AttributeValueID{xre}},
			{Name: "Capa universal", AttributeValueIDs: []shared.AttributeValueID{cb, xre}},
			{Name: "Sem campo"},
		},
		Kits: []appcatalog.StoreKit{
			{Name: "Kit CB", AttributeValueIDs: []shared.AttributeValueID{cb}},
			{Name: "Kit XRE", AttributeValueIDs: []shared.AttributeValueID{xre}},
		},
	}

	got, err := r.svc.Catalog(r.page(), cb)
	if err != nil {
		t.Fatal(err)
	}
	if names := itemNames(got.Items); strings.Join(names, ",") != "Banco CB,Capa universal" {
		t.Errorf("items = %v", names)
	}
	if len(got.Kits) != 1 || got.Kits[0].Name != "Kit CB" {
		t.Errorf("kits = %+v", got.Kits)
	}
	all, err := r.svc.Catalog(r.page(), shared.AttributeValueID{})
	if err != nil || len(all.Items) != 4 || len(all.Kits) != 2 {
		t.Errorf("no filter: %d items, %d kits, %v", len(all.Items), len(all.Kits), err)
	}
	// The source (the cache's copy) is untouched by a filtered read.
	if len(r.catalog.Content.Items) != 4 {
		t.Error("the filter changed the catalog's own list")
	}
	none, err := r.svc.Catalog(r.page(), shared.AttributeValueID(testkit.NextID()))
	if err != nil || len(none.Items) != 0 || len(none.Kits) != 0 {
		t.Errorf("unknown value: %+v, %v", none, err)
	}
}

func itemNames(items []appcatalog.StoreItem) []string {
	out := make([]string, len(items))
	for i, it := range items {
		out[i] = it.Name
	}
	return out
}

func TestKit_Published(t *testing.T) {
	t.Parallel()
	r := newRig(t)
	id := shared.KitID(testkit.NextID())
	r.catalog.Content.Kits = []appcatalog.StoreKit{{ID: id, Name: "Kit Scrambler"}}
	got, err := r.svc.Kit(r.page(), id)
	if err != nil || got.Name != "Kit Scrambler" {
		t.Errorf("Kit = %+v, %v", got, err)
	}
	if _, err := r.svc.Kit(r.page(), shared.KitID(testkit.NextID())); !errors.Is(err, shared.ErrNotFound) {
		t.Errorf("unknown kit err = %v, want ErrNotFound", err)
	}
}

func TestQuote_UnpublishedRefused(t *testing.T) {
	t.Parallel()
	r := newRig(t)
	r.unpublish()
	_, err := r.svc.Quote(r.page(), apporder.StoreQuoteInput{})
	if !errors.Is(err, storefront.ErrNotPublished) {
		t.Errorf("err = %v, want ErrNotPublished", err)
	}
	if r.orders.Quotes != 0 {
		t.Error("the quote reached orders")
	}
}

func TestQuote_Published(t *testing.T) {
	t.Parallel()
	r := newRig(t)
	got, err := r.svc.Quote(r.page(), apporder.StoreQuoteInput{})
	if err != nil || len(got.Lines) != 1 {
		t.Errorf("Quote = %+v, %v", got, err)
	}
}

// Open finding H1 of the 7.8 review: an unpublished page must refuse a
// order before anything is read or written.
func TestPlace_UnpublishedRefused(t *testing.T) {
	t.Parallel()
	r := newRig(t)
	r.unpublish()
	_, err := r.svc.Place(r.page(), placeIn("maria@example.com"))
	if !errors.Is(err, storefront.ErrNotPublished) {
		t.Errorf("err = %v, want ErrNotPublished", err)
	}
	if r.orders.Places != 0 || r.orders.Quotes != 0 || r.pages.PixReads != 0 || len(r.mail.Sent()) != 0 {
		t.Errorf("an unpublished page went on: places %d, quotes %d, pix reads %d, mails %d",
			r.orders.Places, r.orders.Quotes, r.pages.PixReads, len(r.mail.Sent()))
	}
}

func TestPlace_StoreScopeOnly(t *testing.T) {
	t.Parallel()
	r := newRig(t)
	staff := authz.WithPrincipal(context.Background(), testkit.Staff(t, r.tenant, shared.RoleOwner))
	for name, ctx := range map[string]context.Context{
		"staff":   staff,
		"nobody":  context.Background(),
		"no mark": appshared.WithScope(context.Background(), appshared.Scope{TenantID: r.tenant}),
	} {
		if _, err := r.svc.Place(ctx, placeIn("")); !errors.Is(err, authz.ErrNotStore) {
			t.Errorf("%s: Place err = %v, want ErrNotStore", name, err)
		}
		if _, err := r.svc.Quote(ctx, apporder.StoreQuoteInput{}); !errors.Is(err, authz.ErrNotStore) {
			t.Errorf("%s: Quote err = %v, want ErrNotStore", name, err)
		}
		if _, err := r.svc.Track(ctx, shared.Secret{}); !errors.Is(err, authz.ErrNotStore) {
			t.Errorf("%s: Track err = %v, want ErrNotStore", name, err)
		}
		if _, err := r.svc.Claim(ctx, shared.Secret{}); !errors.Is(err, authz.ErrNotStore) {
			t.Errorf("%s: Claim err = %v, want ErrNotStore", name, err)
		}
	}
	if r.orders.Places+r.orders.Quotes+r.orders.Tracks+r.orders.Claims != 0 {
		t.Error("a refused call reached orders")
	}
}

func TestPlace_SendsConfirmationOnce(t *testing.T) {
	t.Parallel()
	r := newRig(t)
	got, err := r.svc.Place(r.page(), placeIn("maria@example.com"))
	if err != nil {
		t.Fatal(err)
	}
	sent := r.mail.Sent()
	if len(sent) != 1 || !got.ConfirmationEmail {
		t.Fatalf("sent %d emails, ConfirmationEmail %v; want one", len(sent), got.ConfirmationEmail)
	}
	if sent[0].To != "maria@example.com" || sent[0].Subject != "Pedido P-0231 na Alta RPM" {
		t.Errorf("email = %q %q", sent[0].To, sent[0].Subject)
	}
	if !strings.Contains(sent[0].Body, "https://altarpm.encomendo.com.br/p/abc") || !strings.Contains(sent[0].Body, "2× Banco (Cor: Preto)") {
		t.Errorf("body = %s", sent[0].Body)
	}
	if got.Number != "P-0231" || got.Pix == nil || got.Pix.Key != "loja@altarpm.com.br" {
		t.Errorf("placed = %+v", got)
	}
	// The email lists the lines Place priced: the cart is never quoted twice.
	if r.orders.Quotes != 0 {
		t.Errorf("Place quoted the cart %d more times", r.orders.Quotes)
	}
}

func TestPlace_RecipientLimit(t *testing.T) {
	t.Parallel()
	r := newRig(t)
	for i := 0; i < 5; i++ {
		got, err := r.svc.Place(r.page(), placeIn("Maria@Example.com"))
		if err != nil {
			t.Fatal(err)
		}
		if want := i < 3; got.ConfirmationEmail != want {
			t.Errorf("order %d: ConfirmationEmail = %v, want %v", i+1, got.ConfirmationEmail, want)
		}
	}
	if len(r.mail.Sent()) != 3 {
		t.Errorf("sent %d emails to one recipient, want 3 an hour", len(r.mail.Sent()))
	}
}

func TestPlace_LimiterFailureSendsNothing(t *testing.T) {
	t.Parallel()
	r := newRig(t)
	r.limiter.Err = errors.New("redis down")
	got, err := r.svc.Place(r.page(), placeIn("maria@example.com"))
	if err != nil {
		t.Fatalf("the order was lost to the limiter: %v", err)
	}
	if got.ConfirmationEmail || len(r.mail.Sent()) != 0 {
		t.Error("an email went out without the limiter")
	}
}

func TestPlace_NoEmailNoSend(t *testing.T) {
	t.Parallel()
	r := newRig(t)
	r.orders.PlacedView.ContactEmail = ""
	got, err := r.svc.Place(r.page(), placeIn(""))
	if err != nil {
		t.Fatal(err)
	}
	if got.ConfirmationEmail || len(r.mail.Sent()) != 0 {
		t.Error("an email went out with no address")
	}
	if r.orders.Quotes != 0 {
		t.Error("a cart was quoted for an email nobody gets")
	}
}

func TestPlace_ReplaySendsNothing(t *testing.T) {
	t.Parallel()
	r := newRig(t)
	r.orders.PlacedView.Replayed, r.orders.PlacedView.TrackingURL, r.orders.PlacedView.ContactEmail = true, "", ""
	got, err := r.svc.Place(r.page(), placeIn("maria@example.com"))
	if err != nil {
		t.Fatal(err)
	}
	if got.ConfirmationEmail || len(r.mail.Sent()) != 0 {
		t.Error("a replay sent an email")
	}
	if got.Pix == nil || got.WhatsAppURL == "" {
		t.Errorf("a replay lost the PIX key or the link: %+v", got)
	}
}

func TestPlace_ConfirmationHasNoNameOrNote(t *testing.T) {
	t.Parallel()
	r := newRig(t)
	if _, err := r.svc.Place(r.page(), placeIn("maria@example.com")); err != nil {
		t.Fatal(err)
	}
	sent := r.mail.Sent()
	if len(sent) != 1 {
		t.Fatalf("sent %d emails", len(sent))
	}
	for _, leak := range []string{"Maria", "Souza", "Sem pressa", "5592988887777", "5592"} {
		if strings.Contains(sent[0].Subject+sent[0].Body, leak) {
			t.Errorf("the email carries %q:\n%s", leak, sent[0].Body)
		}
	}
}

func TestPlace_WhatsappUsesThePlacedContact(t *testing.T) {
	t.Parallel()
	t.Run("with a PIX key", func(t *testing.T) {
		t.Parallel()
		r := newRig(t)
		got, err := r.svc.Place(r.page(), placeIn("maria@example.com"))
		if err != nil {
			t.Fatal(err)
		}
		if !strings.HasPrefix(got.WhatsAppURL, "https://wa.me/"+storePhone+"?text=") {
			t.Errorf("link = %q", got.WhatsAppURL)
		}
		want := "Olá! Fiz o pedido P-0231 pela página da loja. Segue o comprovante do sinal de R$ 60,00."
		if text(t, got.WhatsAppURL) != want {
			t.Errorf("text = %q, want %q", text(t, got.WhatsAppURL), want)
		}
	})
	t.Run("without a PIX key", func(t *testing.T) {
		t.Parallel()
		r := newRig(t)
		r.pages.Key = portal.PixKey{}
		got, err := r.svc.Place(r.page(), placeIn(""))
		if err != nil {
			t.Fatal(err)
		}
		if got.Pix != nil {
			t.Errorf("pix = %+v, want none", got.Pix)
		}
		if want := "Olá! Fiz o pedido P-0231 pela página da loja."; text(t, got.WhatsAppURL) != want {
			t.Errorf("text = %q, want %q", text(t, got.WhatsAppURL), want)
		}
	})
	t.Run("no store number", func(t *testing.T) {
		t.Parallel()
		r := newRig(t)
		r.pages.Facts.WhatsAppPhone = ""
		got, err := r.svc.Place(r.page(), placeIn(""))
		if err != nil || got.WhatsAppURL != "" {
			t.Errorf("link = %q, %v; want none", got.WhatsAppURL, err)
		}
	})
	t.Run("no name in the link", func(t *testing.T) {
		t.Parallel()
		r := newRig(t)
		got, err := r.svc.Place(r.page(), placeIn("maria@example.com"))
		if err != nil {
			t.Fatal(err)
		}
		for _, leak := range []string{"Maria", "Souza", "Sem pressa", "5592988887777"} {
			if strings.Contains(text(t, got.WhatsAppURL), leak) {
				t.Errorf("the link carries %q", leak)
			}
		}
	})
}

func TestPlace_QuoteChangedPassesThrough(t *testing.T) {
	t.Parallel()
	r := newRig(t)
	r.orders.PlaceErr = &apporder.QuoteChangedError{Quote: r.orders.QuoteView}
	_, err := r.svc.Place(r.page(), placeIn("maria@example.com"))
	var changed *apporder.QuoteChangedError
	if !errors.As(err, &changed) || !errors.Is(err, apporder.ErrQuoteChanged) {
		t.Fatalf("err = %v, want a *QuoteChangedError", err)
	}
	if len(r.mail.Sent()) != 0 {
		t.Error("a refused order sent an email")
	}
}

func deposit(t *testing.T, cents int64) apporder.ClientOrderView {
	t.Helper()
	return apporder.ClientOrderView{
		Number: "P-0231", AwaitingDeposit: true, Total: testkit.BRL(t, 20000), Paid: testkit.BRL(t, 20000-cents),
		DepositDue: testkit.BRL(t, cents),
	}
}

func TestTrack_PixOnlyWhileDepositDue(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		edit    func(*apporder.ClientOrderView)
		hasKey  bool
		wantPix bool
	}{
		"sinal due":        {func(*apporder.ClientOrderView) {}, true, true},
		"sinal due no key": {func(*apporder.ClientOrderView) {}, false, false},
		"sinal paid":       {func(v *apporder.ClientOrderView) { v.DepositDue = testkit.BRL(t, 0); v.AwaitingDeposit = false }, true, false},
		"cancelled":        {func(v *apporder.ClientOrderView) { v.Cancelled = true }, true, false},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			r := newRig(t)
			r.orders.Tracked = deposit(t, 6000)
			tc.edit(&r.orders.Tracked)
			if !tc.hasKey {
				r.pages.Key = portal.PixKey{}
			}
			got, err := r.svc.Track(r.page(), shared.Secret{})
			if err != nil {
				t.Fatal(err)
			}
			if (got.Pix != nil) != tc.wantPix {
				t.Errorf("pix = %+v, want present %v", got.Pix, tc.wantPix)
			}
			if !tc.wantPix && tc.hasKey && r.pages.PixReads != 0 {
				t.Error("the PIX key was read for an order that does not show it")
			}
		})
	}
}

func TestTrack_WorksUnpublishedAndNamesTheOrder(t *testing.T) {
	t.Parallel()
	r := newRig(t)
	r.unpublish()
	r.orders.Tracked = deposit(t, 6000)
	got, err := r.svc.Track(r.page(), shared.Secret{})
	if err != nil {
		t.Fatalf("tracking an unpublished store: %v", err)
	}
	if want := "Olá! Sobre o pedido P-0231."; text(t, got.WhatsAppURL) != want {
		t.Errorf("text = %q, want %q", text(t, got.WhatsAppURL), want)
	}
	if got.Pix == nil {
		t.Error("an unpublished store shows no PIX key while the sinal is due")
	}
}

func TestClaim_PassesThrough(t *testing.T) {
	t.Parallel()
	r := newRig(t)
	r.unpublish()
	r.orders.Claimed = apporder.ClaimResult{Outcome: apporder.ClaimClaimed}
	got, err := r.svc.Claim(r.page(), shared.Secret{})
	if err != nil || got.Outcome != apporder.ClaimClaimed {
		t.Errorf("Claim = %+v, %v", got, err)
	}
}

func TestPhoto_LogoWhenUnpublished(t *testing.T) {
	t.Parallel()
	r := newRig(t)
	r.unpublish()
	logo, item := shared.PhotoID(testkit.NextID()), shared.PhotoID(testkit.NextID())
	r.pages.Photos[logo] = "t/x/portal/logo/1"
	r.catalog.Photos[item] = "t/x/items/1"

	if key, err := r.svc.Photo(r.page(), logo); err != nil || key != "t/x/portal/logo/1" {
		t.Errorf("logo = %q, %v", key, err)
	}
	if _, err := r.svc.Photo(r.page(), item); !errors.Is(err, shared.ErrNotFound) {
		t.Errorf("catalog photo of an unpublished store err = %v, want not found", err)
	}
}

func TestPhoto_CatalogOnlyWhilePublished(t *testing.T) {
	t.Parallel()
	r := newRig(t)
	item, other := shared.PhotoID(testkit.NextID()), shared.PhotoID(testkit.NextID())
	r.catalog.Photos[item] = "t/x/items/1"

	if key, err := r.svc.Photo(r.page(), item); err != nil || key != "t/x/items/1" {
		t.Errorf("item photo = %q, %v", key, err)
	}
	if _, err := r.svc.Photo(r.page(), other); !errors.Is(err, catalog.ErrPhotoNotFound) {
		t.Errorf("unknown photo err = %v, want ErrPhotoNotFound", err)
	}
	r.unpublish()
	if _, err := r.svc.Photo(r.page(), item); err == nil {
		t.Error("a catalog photo showed after the page was taken down")
	}
}

func TestHead_Unpublished(t *testing.T) {
	t.Parallel()
	r := newRig(t)
	r.unpublish()
	got, err := r.svc.Head(r.page())
	if err != nil {
		t.Fatal(err)
	}
	if !got.Default || got.Title != "Encomendo" || got.URL != "" || got.Image != nil || strings.Contains(got.Description, "Alta RPM") {
		t.Errorf("head = %+v, want Encomendo's own", got)
	}
	// An unknown store: no tenant in the scope.
	got, err = r.svc.Head(context.Background())
	if err != nil || !got.Default {
		t.Errorf("unknown store head = %+v, %v", got, err)
	}
}

func TestHead_URLFromSlug(t *testing.T) {
	t.Parallel()
	r := newRig(t)
	cover, logo := shared.PhotoID(testkit.NextID()), shared.PhotoID(testkit.NextID())
	r.pages.Facts.Cover, r.pages.Facts.Logo = &cover, &logo

	got, err := r.svc.Head(r.page())
	if err != nil {
		t.Fatal(err)
	}
	if got.Default || got.Title != "Alta RPM" || got.Description != "Peças para a sua moto." {
		t.Errorf("head = %+v", got)
	}
	if got.URL != "https://altarpm.encomendo.com.br" {
		t.Errorf("url = %q, want it built from the resolved slug", got.URL)
	}
	if got.Image == nil || *got.Image != cover {
		t.Errorf("image = %v, want the cover", got.Image)
	}
	r.pages.Facts.Cover = nil
	if got, _ = r.svc.Head(r.page()); got.Image == nil || *got.Image != logo {
		t.Errorf("image = %v, want the logo without a cover", got.Image)
	}
	r.pages.Facts.Info = nil
	if got, _ = r.svc.Head(r.page()); got.Description != "Faça seu pedido na Alta RPM." {
		t.Errorf("description = %q", got.Description)
	}
}

// Once the store's Asaas account is approved the manual PIX key is not
// shown after an order or on the tracking page while the sinal is paid
// online (ADR 0039 sections 1 and 12). A failure to tell is a failure, never
// a leak of the key.
func TestPix_HiddenOnceTheAsaasAccountIsApproved(t *testing.T) {
	t.Parallel()
	r := newRig(t)
	pay := &fake.Payments{Online: true}
	r.svc = storefront.NewService(storefront.Deps{
		Pages: r.pages, Catalog: r.catalog, Orders: r.orders,
		Store:         &fake.Store{Defaults: apptenancy.StoreDefaultsView{Slug: "altarpm", StoreName: "Alta RPM"}},
		Confirmations: r.mail, Links: fake.Links{}, Limiter: r.limiter, Payments: pay, BaseDomain: "encomendo.com.br",
	})
	placed, err := r.svc.Place(r.page(), placeIn("maria@example.com"))
	if err != nil || placed.Pix != nil {
		t.Fatalf("Place: pix %+v, %v; want no key", placed.Pix, err)
	}
	r.orders.Tracked = deposit(t, 6000)
	tracked, err := r.svc.Track(r.page(), shared.Secret{})
	if err != nil || tracked.Pix != nil {
		t.Fatalf("Track: pix %+v, %v; want no key", tracked.Pix, err)
	}

	pay.Online = false
	if tracked, err = r.svc.Track(r.page(), shared.Secret{}); err != nil || tracked.Pix == nil {
		t.Errorf("Track before approval: pix %+v, %v; want the key", tracked.Pix, err)
	}

	pay.Err = errors.New("db down")
	if _, err := r.svc.Track(r.page(), shared.Secret{}); err == nil {
		t.Error("Track answered although the account could not be read")
	}
	before := r.orders.Places
	if _, err := r.svc.Place(r.page(), placeIn("maria@example.com")); err == nil || r.orders.Places != before {
		t.Errorf("Place with an unreadable account: %v, places %d -> %d; want a refusal before the order", err, before, r.orders.Places)
	}
}

// Below Asaas's minimum (R$ 5,00) an approved store keeps the manual flow:
// the PIX key stays on the confirmation and the tracking page, and the
// email carries it instead of the link (ADR 0039 section 13).
func TestPix_StaysBelowTheOnlineMinimumOfAnApprovedStore(t *testing.T) {
	t.Parallel()
	r := newRig(t)
	r.svc = storefront.NewService(storefront.Deps{
		Pages: r.pages, Catalog: r.catalog, Orders: r.orders,
		Store:         &fake.Store{Defaults: apptenancy.StoreDefaultsView{Slug: "altarpm", StoreName: "Alta RPM"}},
		Confirmations: r.mail, Links: fake.Links{}, Limiter: r.limiter, Payments: &fake.Payments{Online: true}, BaseDomain: "encomendo.com.br",
	})
	r.orders.PlacedView.Deposit = testkit.BRL(t, 499)
	placed, err := r.svc.Place(r.page(), placeIn("maria@example.com"))
	if err != nil || placed.Pix == nil {
		t.Fatalf("Place of a R$ 4,99 sinal: pix %+v, %v; want the key", placed.Pix, err)
	}
	if body := r.mail.Sent()[0].Body; !strings.Contains(body, "Chave PIX") || strings.Contains(body, "Pague o sinal pelo link") {
		t.Errorf("email = %q, want the key and no link", body)
	}
	r.orders.PlacedView.Deposit = testkit.BRL(t, 500)
	if placed, err = r.svc.Place(r.page(), placeIn("ana@example.com")); err != nil || placed.Pix != nil {
		t.Fatalf("Place of a R$ 5,00 sinal: pix %+v, %v; want none", placed.Pix, err)
	}
	if body := r.mail.Sent()[1].Body; strings.Contains(body, "Chave PIX") || !strings.Contains(body, "Pague o sinal pelo link do pedido: https://altarpm.encomendo.com.br/p/abc") {
		t.Errorf("email = %q, want the link and no key", body)
	}

	r.orders.Tracked = deposit(t, 499)
	if tracked, err := r.svc.Track(r.page(), shared.Secret{}); err != nil || tracked.Pix == nil {
		t.Errorf("Track of a R$ 4,99 sinal: pix %+v, %v; want the key", tracked.Pix, err)
	}
	r.orders.Tracked = deposit(t, 500)
	if tracked, err := r.svc.Track(r.page(), shared.Secret{}); err != nil || tracked.Pix != nil {
		t.Errorf("Track of a R$ 5,00 sinal: pix %+v, %v; want none", tracked.Pix, err)
	}
}

// An order with no sinal due is confirmed at once: the email says so, has no
// sinal line, no PIX key and no link to pay it.
func TestPlace_NoSinalDueEmailSaysItIsConfirmed(t *testing.T) {
	t.Parallel()
	r := newRig(t)
	r.orders.PlacedView.Deposit = testkit.BRL(t, 0)
	r.orders.PlacedView.NoDepositDue = true
	placed, err := r.svc.Place(r.page(), placeIn("maria@example.com"))
	if err != nil || placed.Pix != nil {
		t.Fatalf("Place with no sinal: pix %+v, %v; want no key", placed.Pix, err)
	}
	body := r.mail.Sent()[0].Body
	for _, want := range []string{"Seu pedido está confirmado.", "Pronto até 10/12/2026.\n"} {
		if !strings.Contains(body, want) {
			t.Errorf("email = %q, missing %q", body, want)
		}
	}
	for _, bad := range []string{"Sinal", "sinal", "Chave PIX"} {
		if strings.Contains(body, bad) {
			t.Errorf("email = %q, must not say %q", body, bad)
		}
	}
}
