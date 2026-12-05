// Package fake holds in-memory fakes of the ports of internal/app/storefront,
// for use case tests:
//   - Pages, Catalog and Store answer what a test sets, as the cached reads
//     of the portal, the catalog and tenancy do, and need a tenant in the
//     scope like them.
//   - Orders fakes apporder.ForStorefront with the authorization of the real
//     one (a store page scope) and counts the calls that reached it, so a
//     test can prove a refused call never got that far.
//   - Confirmations records the emails; Links builds the wa.me link as the
//     real builder does; Limiter allows a fixed number of emails an hour
//     per recipient.
package fake

import (
	"context"
	"fmt"
	"net/url"
	"strings"
	"sync"

	appcatalog "github.com/bergsantana/encomendo/backend/internal/app/catalog"
	apporder "github.com/bergsantana/encomendo/backend/internal/app/order"
	apportal "github.com/bergsantana/encomendo/backend/internal/app/portal"
	appshared "github.com/bergsantana/encomendo/backend/internal/app/shared"
	"github.com/bergsantana/encomendo/backend/internal/app/shared/authz"
	"github.com/bergsantana/encomendo/backend/internal/app/storefront"
	apptenancy "github.com/bergsantana/encomendo/backend/internal/app/tenancy"
	"github.com/bergsantana/encomendo/backend/internal/domain/catalog"
	"github.com/bergsantana/encomendo/backend/internal/domain/charge"
	"github.com/bergsantana/encomendo/backend/internal/domain/portal"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

var (
	_ storefront.Pages            = (*Pages)(nil)
	_ storefront.Catalog          = (*Catalog)(nil)
	_ storefront.Orders           = (*Orders)(nil)
	_ storefront.Store            = (*Store)(nil)
	_ storefront.Confirmations    = (*Confirmations)(nil)
	_ storefront.Links            = Links{}
	_ storefront.RecipientLimiter = (*Limiter)(nil)
)

// needTenant is the check every real read of the store page makes first.
func needTenant(ctx context.Context) error {
	if appshared.ScopeFrom(ctx).TenantID.IsZero() {
		return authz.ErrTenantRequired
	}
	return nil
}

// Pages is the portal's store page side with one set of facts.
type Pages struct {
	mu     sync.Mutex
	Facts  apportal.PageFacts
	Key    portal.PixKey
	Photos map[shared.PhotoID]string // the logo and the cover
	// PixReads counts the reads of the PIX key; PixErr, when set, is what
	// reading it returns.
	PixReads int
	PixErr   error
}

// NewPages returns an unpublished page with no key.
func NewPages() *Pages { return &Pages{Photos: map[shared.PhotoID]string{}} }

// Page implements storefront.Pages.
func (p *Pages) Page(ctx context.Context) (apportal.PageFacts, error) {
	if err := needTenant(ctx); err != nil {
		return apportal.PageFacts{}, err
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.Facts, nil
}

// Pix implements storefront.Pages.
func (p *Pages) Pix(ctx context.Context) (portal.PixKey, error) {
	if err := needTenant(ctx); err != nil {
		return portal.PixKey{}, err
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	p.PixReads++
	return p.Key, p.PixErr
}

// Photo implements storefront.Pages.
func (p *Pages) Photo(ctx context.Context, id shared.PhotoID) (string, error) {
	if err := needTenant(ctx); err != nil {
		return "", err
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if key, ok := p.Photos[id]; ok {
		return key, nil
	}
	return "", fmt.Errorf("fake: portal photo %s: %w", id, shared.ErrNotFound)
}

// Catalog is the catalog's store page side with one published catalog.
type Catalog struct {
	mu      sync.Mutex
	Content appcatalog.StoreCatalog
	Photos  map[shared.PhotoID]string
}

// NewCatalog returns an empty catalog.
func NewCatalog() *Catalog { return &Catalog{Photos: map[shared.PhotoID]string{}} }

// PublicCatalog implements storefront.Catalog.
func (c *Catalog) PublicCatalog(ctx context.Context) (appcatalog.StoreCatalog, error) {
	if err := needTenant(ctx); err != nil {
		return appcatalog.StoreCatalog{}, err
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.Content, nil
}

// PublicKit implements storefront.Catalog.
func (c *Catalog) PublicKit(ctx context.Context, id shared.KitID) (appcatalog.StoreKit, error) {
	if err := needTenant(ctx); err != nil {
		return appcatalog.StoreKit{}, err
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	for _, k := range c.Content.Kits {
		if k.ID == id {
			return k, nil
		}
	}
	return appcatalog.StoreKit{}, fmt.Errorf("fake: kit %s: %w", id, shared.ErrNotFound)
}

// StorePhoto implements storefront.Catalog.
func (c *Catalog) StorePhoto(ctx context.Context, id shared.PhotoID) (string, error) {
	if err := needTenant(ctx); err != nil {
		return "", err
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if key, ok := c.Photos[id]; ok {
		return key, nil
	}
	return "", fmt.Errorf("fake: catalog photo %s: %w", id, catalog.ErrPhotoNotFound)
}

// Store answers StoreDefaults with one set of facts.
type Store struct {
	Defaults apptenancy.StoreDefaultsView
}

// StoreDefaults implements storefront.Store.
func (s *Store) StoreDefaults(ctx context.Context) (apptenancy.StoreDefaultsView, error) {
	if err := needTenant(ctx); err != nil {
		return apptenancy.StoreDefaultsView{}, err
	}
	return s.Defaults, nil
}

// Orders is the store page side of orders with canned answers. Like the
// real one every method needs a store page scope.
type Orders struct {
	mu         sync.Mutex
	QuoteView  apporder.StoreQuoteView
	PlacedView apporder.StorePlacedView
	Tracked    apporder.ClientOrderView
	Claimed    apporder.ClaimResult
	// Shipping is what ShippingQuote answers.
	Shipping apporder.StoreShippingView
	// PlaceErr, when set, is what Place returns with PlacedView; Err is what
	// Quote, Track and Claim return.
	PlaceErr, Err error
	// Placed is the last input Place got; the calls are counted.
	Placed                         apporder.StorePlaceInput
	Quotes, Places, Tracks, Claims int
	// ShippingQuotes counts ShippingQuote calls.
	ShippingQuotes int
}

// Quote implements storefront.Orders.
func (o *Orders) Quote(ctx context.Context, _ apporder.StoreQuoteInput) (apporder.StoreQuoteView, error) {
	if _, err := authz.RequireStore(ctx); err != nil {
		return apporder.StoreQuoteView{}, err
	}
	o.mu.Lock()
	defer o.mu.Unlock()
	o.Quotes++
	return o.QuoteView, o.Err
}

// Place implements storefront.Orders.
func (o *Orders) Place(ctx context.Context, in apporder.StorePlaceInput) (apporder.StorePlacedView, error) {
	if _, err := authz.RequireStore(ctx); err != nil {
		return apporder.StorePlacedView{}, err
	}
	o.mu.Lock()
	defer o.mu.Unlock()
	o.Places++
	o.Placed = in
	return o.PlacedView, o.PlaceErr
}

// Track implements storefront.Orders.
func (o *Orders) Track(ctx context.Context, _ shared.Secret) (apporder.ClientOrderView, error) {
	if _, err := authz.RequireStore(ctx); err != nil {
		return apporder.ClientOrderView{}, err
	}
	o.mu.Lock()
	defer o.mu.Unlock()
	o.Tracks++
	return o.Tracked, o.Err
}

// Claim implements storefront.Orders.
func (o *Orders) Claim(ctx context.Context, _ shared.Secret) (apporder.ClaimResult, error) {
	if _, err := authz.RequireStore(ctx); err != nil {
		return apporder.ClaimResult{}, err
	}
	o.mu.Lock()
	defer o.mu.Unlock()
	o.Claims++
	return o.Claimed, o.Err
}

// ShippingQuote implements storefront.Orders.
func (o *Orders) ShippingQuote(ctx context.Context, _ apporder.StoreShippingInput) (apporder.StoreShippingView, error) {
	if _, err := authz.RequireStore(ctx); err != nil {
		return apporder.StoreShippingView{}, err
	}
	o.mu.Lock()
	defer o.mu.Unlock()
	o.ShippingQuotes++
	return o.Shipping, o.Err
}

// Confirmations records the emails it is asked to send.
type Confirmations struct {
	mu   sync.Mutex
	sent []storefront.OrderConfirmation
}

// SendOrderConfirmation implements storefront.Confirmations.
func (c *Confirmations) SendOrderConfirmation(_ context.Context, e storefront.OrderConfirmation) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.sent = append(c.sent, e)
}

// Sent returns the emails sent, oldest first.
func (c *Confirmations) Sent() []storefront.OrderConfirmation {
	c.mu.Lock()
	defer c.mu.Unlock()
	return append([]storefront.OrderConfirmation(nil), c.sent...)
}

// Links builds links like the real builder: https://wa.me/{phone}?text={text}
// with the text percent-encoded, and a refusal for a phone that is not digits.
type Links struct{}

// Link implements storefront.Links.
func (Links) Link(phone, text string) (string, error) {
	if phone == "" || strings.Trim(phone, "0123456789") != "" {
		return "", fmt.Errorf("fake: wa.me link: invalid phone: %w", shared.ErrInvalid)
	}
	if text == "" {
		return "https://wa.me/" + phone, nil
	}
	return "https://wa.me/" + phone + "?text=" + strings.ReplaceAll(url.QueryEscape(text), "+", "%20"), nil
}

// Limiter allows Max emails per recipient, like the 3 an hour of the real
// rule. Err, when set, is what every call returns.
type Limiter struct {
	mu    sync.Mutex
	Max   int
	Err   error
	count map[string]int
}

// NewLimiter returns a limiter that allows max emails per recipient.
func NewLimiter(max int) *Limiter { return &Limiter{Max: max, count: map[string]int{}} }

// Allow implements storefront.RecipientLimiter.
func (l *Limiter) Allow(_ context.Context, recipient string) (bool, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.Err != nil {
		return false, l.Err
	}
	if l.count[recipient] >= l.Max {
		return false, nil
	}
	l.count[recipient]++
	return true, nil
}

// Payments is a fake storefront.OnlinePayments.
type Payments struct {
	// Online is the answer; Err, when set, is returned instead. ClientPays
	// makes the client pay the installment cost, the store otherwise.
	// ClientPaysAnticipation turns anticipation on with the client paying
	// it (ADR 0048 choice H).
	Online, ClientPays, ClientPaysAnticipation bool
	Err                                        error
	// Reads counts the calls.
	Reads int
}

// Settings implements storefront.OnlinePayments.
func (p *Payments) Settings(context.Context) (storefront.OnlineSettings, error) {
	p.Reads++
	who := charge.InstallmentCostStore
	if p.ClientPays {
		who = charge.InstallmentCostClient
	}
	out := storefront.OnlineSettings{Approved: p.Online, InstallmentCost: who, AnticipationPayer: charge.AnticipationPayerStore}
	if p.ClientPaysAnticipation {
		out.Anticipation, out.AnticipationPayer = true, charge.AnticipationPayerClient
	}
	return out, p.Err
}

var _ storefront.OnlinePayments = (*Payments)(nil)
