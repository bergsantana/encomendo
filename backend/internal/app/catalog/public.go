package catalog

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"time"

	appshared "github.com/bergsantana/encomendo/backend/internal/app/shared"
	"github.com/bergsantana/encomendo/backend/internal/app/shared/authz"
	"github.com/bergsantana/encomendo/backend/internal/domain/catalog"
	"github.com/bergsantana/encomendo/backend/internal/domain/charge"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// storeCatalogTTL is how long the store page catalog stays cached. Writes
// drop it at once; the TTL only bounds what a missed invalidation (a cache
// down during the write) can leave behind (backend/CLAUDE.md, Redis).
const storeCatalogTTL = 5 * time.Minute

// The store page types. They are their own types, not admin views with
// fields left empty, and none of them has a supplier, cost, margin or
// lead-time-by-supplier field, at any depth (docs/product/design-document.md,
// System rules; ADR 0025). They go through the cache as JSON, hence the
// tags. Photos join them in milestone 7, with the public read path ADR 0024
// plans; admin photo URLs are signed per caller and never cached.

// StoreCatalog is everything the store page shows: the store's categories
// and item fields, and its published items and kits that are not archived.
type StoreCatalog struct {
	Categories []StoreCategory  `json:"categories"`
	Attributes []StoreAttribute `json:"attributes"`
	Items      []StoreItem      `json:"items"`
	Kits       []StoreKit       `json:"kits"`
}

// StoreCategory is a category, for the store page's filter.
type StoreCategory struct {
	ID       shared.CategoryID `json:"id"`
	Name     string            `json:"name"`
	Position int               `json:"position"`
}

// StoreAttribute is an item field and its values, for the store page's
// filter ("Serve em").
type StoreAttribute struct {
	ID       shared.AttributeID    `json:"id"`
	Name     string                `json:"name"`
	Position int                   `json:"position"`
	Values   []StoreAttributeValue `json:"values"`
}

// StoreAttributeValue is one value of an item field.
type StoreAttributeValue struct {
	ID    shared.AttributeValueID `json:"id"`
	Label string                  `json:"label"`
}

// StoreChoice is one choice of a customization option.
type StoreChoice struct {
	ID         shared.ChoiceID `json:"id"`
	Label      string          `json:"label"`
	ExtraPrice shared.Money    `json:"extraPrice"`
	ExtraDays  int             `json:"extraDays"`
}

// StoreOption is a customization option the client picks from.
type StoreOption struct {
	ID       shared.OptionID `json:"id"`
	Name     string          `json:"name"`
	Required bool            `json:"required"`
	Choices  []StoreChoice   `json:"choices"`
}

// StorePhotoRef names one photo of a published item or kit, cover first. The
// HTTP layer turns it into /api/v1/store/photos/{id}; the storage key stays
// out of every store page type and is rebuilt by StorePhoto.
type StorePhotoRef struct {
	ID shared.PhotoID `json:"id"`
}

// StoreItem is a published item. ReadyDays is the days it needs before it is
// ready, whatever its sourcing, so the client learns no lead time of a
// supplier. CategoryID is the zero id ("") for "Sem categoria".
//
// An item on request ("Preço sob consulta", ADR 0037) has PriceOnRequest set
// and a Price that means nothing: the contract leaves it out. InquiryURL is
// its "Consultar produto" link; it depends on the store's WhatsApp number,
// so it is never cached (json "-") and is filled after the cache by the
// store page's use case (app/storefront), empty without a number.
type StoreItem struct {
	ID             shared.ItemID     `json:"id"`
	Name           string            `json:"name"`
	Description    string            `json:"description"`
	CategoryID     shared.CategoryID `json:"categoryId"`
	Price          shared.Money      `json:"price"`
	PriceOnRequest bool              `json:"priceOnRequest"`
	InquiryURL     string            `json:"-"`
	// Card is the card installment line of an approved store (ADR 0039),
	// added by app/storefront after the cache, never inside it.
	Card              *charge.CardOffer         `json:"-"`
	ReadyDays         int                       `json:"readyDays"`
	AttributeValueIDs []shared.AttributeValueID `json:"attributeValueIds"`
	Options           []StoreOption             `json:"options"`
	Photos            []StorePhotoRef           `json:"photos"`
}

// StoreKitAlternative is an item the client may take in place of a kit
// item, at its single-item price. KitPrice and KitTotalDays are the kit's
// price and days with this one swap, computed by the domain in the kit's own
// swap mode, so the store page never prices a swap itself.
type StoreKitAlternative struct {
	ItemID       shared.ItemID `json:"itemId"`
	ItemName     string        `json:"itemName"`
	UnitPrice    shared.Money  `json:"unitPrice"`
	ReadyDays    int           `json:"readyDays"`
	KitPrice     shared.Money  `json:"kitPrice"`
	KitTotalDays int           `json:"kitTotalDays"`
}

// StoreKitItem is one item of a published kit, shown even when the item is
// not published on its own: the kit's contents are what the owner
// published. Alternatives lists only items that are published and not
// archived, and whose swap the kit can price: a client never swaps to any
// other (ADR 0027). Options are the item's own customization options.
type StoreKitItem struct {
	ItemID       shared.ItemID         `json:"itemId"`
	ItemName     string                `json:"itemName"`
	Quantity     int                   `json:"quantity"`
	UnitPrice    shared.Money          `json:"unitPrice"`
	ReadyDays    int                   `json:"readyDays"`
	Swappable    bool                  `json:"swappable"`
	Alternatives []StoreKitAlternative `json:"alternatives"`
	Options      []StoreOption         `json:"options"`
}

// StoreKit is a published kit. TotalDays is its "Prazo calculado" (slowest
// item + assembly + safety margin), given as a total only: how much of it
// is the store's safety margin is the store's business.
//
// A kit on request has PriceOnRequest set, a Price and Discount that mean
// nothing (the contract leaves them out), and items that cannot be swapped:
// it is never sold. InquiryURL is as StoreItem's, never cached.
type StoreKit struct {
	ID                shared.KitID              `json:"id"`
	Name              string                    `json:"name"`
	Description       string                    `json:"description"`
	Price             shared.Money              `json:"price"`
	PriceOnRequest    bool                      `json:"priceOnRequest"`
	InquiryURL        string                    `json:"-"`
	Card              *charge.CardOffer         `json:"-"` // as StoreItem's
	SingleItemsTotal  shared.Money              `json:"singleItemsTotal"`
	Discount          shared.Money              `json:"discount"`
	SwapDiscount      catalog.SwapMode          `json:"swapDiscount"`
	TotalDays         int                       `json:"totalDays"`
	Items             []StoreKitItem            `json:"items"`
	AttributeValueIDs []shared.AttributeValueID `json:"attributeValueIds"`
	Photos            []StorePhotoRef           `json:"photos"`
}

// PublicCatalog returns the store page catalog of the store in the scope:
// categories, fields, and the published items and kits that are not
// archived. It needs only a tenant in the scope, with no principal (the
// store page middleware sets it from the subdomain), and returns
// authz.ErrTenantRequired without one and appshared.ErrInvalidScope for a
// scope that mixes a client account with a tenant, before the cache is
// read. A staff scope may call it too (a store preview) and gets the same
// public data. It is cached under t:{tenant}:catalog:store for 5 minutes; a
// cache that fails is a miss, and the catalog is read from the
// repositories. Kit days may lag a change of the store's defaults by up to
// those 5 minutes (ADR 0027).
func (s *Service) PublicCatalog(ctx context.Context) (StoreCatalog, error) {
	scope := appshared.ScopeFrom(ctx)
	if err := scope.Validate(); err != nil {
		return StoreCatalog{}, err
	}
	tenant := scope.TenantID
	if tenant.IsZero() {
		return StoreCatalog{}, authz.ErrTenantRequired
	}
	key, err := catalogKey(tenant, "store")
	if err != nil {
		return StoreCatalog{}, err
	}
	var cached StoreCatalog
	// A cache error is a miss: the adapter logs it and the catalog is read
	// from Postgres (backend/CLAUDE.md, Redis).
	if hit, err := s.cache.Get(ctx, key, &cached); err == nil && hit {
		return cached, nil
	}
	out, err := s.readStoreCatalog(ctx, tenant)
	if err != nil {
		return StoreCatalog{}, err
	}
	// A failed Set only costs the next request a read; it never fails this
	// one.
	_ = s.cache.Set(ctx, key, out, storeCatalogTTL)
	return out, nil
}

// PublicKit returns one kit of the store page catalog, through the same
// cache. It returns catalog.ErrKitNotFound for a kit that is not published,
// archived, or another store's, and the scope errors of PublicCatalog.
func (s *Service) PublicKit(ctx context.Context, id shared.KitID) (StoreKit, error) {
	c, err := s.PublicCatalog(ctx)
	if err != nil {
		return StoreKit{}, err
	}
	i := slices.IndexFunc(c.Kits, func(k StoreKit) bool { return k.ID == id })
	if i < 0 {
		return StoreKit{}, fmt.Errorf("store kit %s: %w", id, catalog.ErrKitNotFound)
	}
	return c.Kits[i], nil
}

// storeRows is what one read of the store page catalog loads.
type storeRows struct {
	categories []*catalog.Category
	attributes []PlacedAttribute
	items      []PublishedItem
	kits       []*catalog.Kit
	facts      map[shared.ItemID]ItemFacts
}

// readStoreCatalog loads the catalog in one transaction, through methods
// that never read a staff-only table, and builds the store page types.
func (s *Service) readStoreCatalog(ctx context.Context, tenant shared.TenantID) (StoreCatalog, error) {
	d, err := s.storeDefaults(ctx)
	if err != nil {
		return StoreCatalog{}, err
	}
	var rows storeRows
	err = s.tx.WithinTx(ctx, func(ctx context.Context) error {
		read, err := s.loadStoreRows(ctx, tenant)
		if err != nil {
			return err
		}
		rows = read
		return nil
	})
	if err != nil {
		return StoreCatalog{}, err
	}
	return storeCatalogOf(rows, d)
}

// loadStoreRows reads the rows of the store page catalog inside the
// transaction.
func (s *Service) loadStoreRows(ctx context.Context, tenant shared.TenantID) (storeRows, error) {
	var rows storeRows
	var err error
	if rows.categories, err = s.categories.List(ctx, tenant); err != nil {
		return storeRows{}, fmt.Errorf("list categories: %w", err)
	}
	if rows.attributes, err = s.attributes.List(ctx, tenant); err != nil {
		return storeRows{}, fmt.Errorf("list attributes: %w", err)
	}
	if rows.items, err = s.items.Published(ctx, tenant); err != nil {
		return storeRows{}, fmt.Errorf("list published items: %w", err)
	}
	if rows.kits, err = s.kits.Published(ctx, tenant); err != nil {
		return storeRows{}, fmt.Errorf("list published kits: %w", err)
	}
	var members []catalog.KitItem
	for _, k := range rows.kits {
		members = append(members, k.Items()...)
	}
	if rows.facts, err = s.publicKitFacts(ctx, tenant, members); err != nil {
		return storeRows{}, err
	}
	return rows, nil
}

func storeCatalogOf(rows storeRows, d Defaults) (StoreCatalog, error) {
	out := StoreCatalog{
		Categories: make([]StoreCategory, 0, len(rows.categories)),
		Attributes: make([]StoreAttribute, 0, len(rows.attributes)),
		Items:      make([]StoreItem, 0, len(rows.items)),
		Kits:       make([]StoreKit, 0, len(rows.kits)),
	}
	for _, c := range rows.categories {
		out.Categories = append(out.Categories, StoreCategory{ID: c.ID(), Name: c.Name(), Position: c.Position()})
	}
	for _, p := range rows.attributes {
		a := StoreAttribute{ID: p.Attribute.ID(), Name: p.Attribute.Name(), Position: p.Position, Values: []StoreAttributeValue{}}
		for _, v := range p.Attribute.Values() {
			a.Values = append(a.Values, StoreAttributeValue{ID: v.ID(), Label: v.Label()})
		}
		out.Attributes = append(out.Attributes, a)
	}
	for _, it := range rows.items {
		out.Items = append(out.Items, storeItem(it))
	}
	for _, k := range rows.kits {
		sk, err := storeKit(k, rows.facts, d)
		if err != nil {
			return StoreCatalog{}, err
		}
		out.Kits = append(out.Kits, sk)
	}
	return out, nil
}

func storeItem(it PublishedItem) StoreItem {
	values := it.AttributeValues
	if values == nil {
		values = []shared.AttributeValueID{}
	}
	return StoreItem{
		ID: it.ID, Name: it.Name, Description: it.Description, CategoryID: it.Category, Price: it.Price,
		PriceOnRequest: it.PriceOnRequest, ReadyDays: it.ReadyDays, AttributeValueIDs: values, Options: storeOptions(it.Options), Photos: photoRefs(it.Photos),
	}
}

// storeOptions is the store page's form of an item's options: the same
// names, prices and days, none of the stock flags.
func storeOptions(list []catalog.CustomizationOption) []StoreOption {
	options := make([]StoreOption, 0, len(list))
	for _, o := range optionViews(list) {
		so := StoreOption{ID: o.ID, Name: o.Name, Required: o.Required, Choices: make([]StoreChoice, 0, len(o.Choices))}
		for _, c := range o.Choices {
			so.Choices = append(so.Choices, StoreChoice(c))
		}
		options = append(options, so)
	}
	return options
}

// photoRefs lists the photos' ids in order; never nil, so the JSON is [].
func photoRefs(photos []catalog.Photo) []StorePhotoRef {
	out := make([]StorePhotoRef, 0, len(photos))
	for _, p := range photos {
		out = append(out, StorePhotoRef{ID: p.ID()})
	}
	return out
}

// storeKit builds the store page kit. Its totals never use a cost: the
// facts may carry one in a staff scope, and nothing here reads it.
func storeKit(k *catalog.Kit, facts map[shared.ItemID]ItemFacts, d Defaults) (StoreKit, error) {
	t, err := totalsOf(k, lookupOf(facts), d, false)
	if err != nil {
		return StoreKit{}, err
	}
	values := k.AttributeValueIDs()
	if values == nil {
		values = []shared.AttributeValueID{}
	}
	out := StoreKit{
		ID: k.ID(), Name: k.Name(), Description: k.Description(), Price: k.Price(), PriceOnRequest: k.PriceOnRequest(),
		SingleItemsTotal: t.single, Discount: t.discount, SwapDiscount: k.SwapMode(), TotalDays: t.days.Total,
		Items: make([]StoreKitItem, 0, len(k.Items())), AttributeValueIDs: values, Photos: photoRefs(k.Photos()),
	}
	lookup := lookupOf(facts)
	for _, ki := range k.Items() {
		f := facts[ki.Item]
		item := StoreKitItem{
			ItemID: ki.Item, ItemName: f.Name, Quantity: ki.Quantity, UnitPrice: f.Facts.Price,
			ReadyDays: f.Facts.ReadyDays, Alternatives: []StoreKitAlternative{}, Options: storeOptions(f.Options),
		}
		// A kit on request is never sold, so nothing in it is swapped.
		if ki.Swappable && !k.PriceOnRequest() {
			alts, err := storeAlternatives(k, ki, facts, lookup, d)
			if err != nil {
				return StoreKit{}, err
			}
			item.Alternatives = alts
		}
		// A kit item left with no alternative to offer cannot be swapped.
		item.Swappable = ki.Swappable && len(item.Alternatives) > 0
		out.Items = append(out.Items, item)
	}
	return out, nil
}

// storeAlternatives lists what the client may take in place of ki: the
// published, unarchived alternatives the kit can price as a swap. Each one
// carries the kit's price and days with that one swap, from the domain's own
// swap pricing, in the kit's swap mode. An alternative the kit cannot take
// (the swap would leave a price of zero or less, the kit already holds it,
// or it was marked on request since the kit was saved) is left out, so the
// store page never offers a swap that the order would refuse.
func storeAlternatives(k *catalog.Kit, ki catalog.KitItem, facts map[shared.ItemID]ItemFacts, lookup catalog.ItemLookup, d Defaults) ([]StoreKitAlternative, error) {
	out := []StoreKitAlternative{}
	for _, alt := range ki.Alternatives {
		af := facts[alt]
		if af.Facts.Archived || !af.Published {
			continue
		}
		swaps := []catalog.Swap{{Item: ki.Item, With: alt}}
		price, err := k.PriceWithSwaps(lookup, swaps)
		if errors.Is(err, catalog.ErrSwapPriceNotPositive) || errors.Is(err, catalog.ErrSwapNotAllowed) ||
			errors.Is(err, catalog.ErrPriceOnRequest) {
			continue
		}
		if err != nil {
			return nil, fmt.Errorf("kit %s swap of %s for %s: %w", k.ID(), ki.Item, alt, err)
		}
		days, err := k.DaysWithSwaps(lookup, swaps, d.AssemblyDays, d.SafetyMarginDays)
		if err != nil {
			return nil, fmt.Errorf("kit %s days with swap of %s for %s: %w", k.ID(), ki.Item, alt, err)
		}
		out = append(out, StoreKitAlternative{
			ItemID: alt, ItemName: af.Name, UnitPrice: af.Facts.Price, ReadyDays: af.Facts.ReadyDays,
			KitPrice: price, KitTotalDays: days.Total,
		})
	}
	return out, nil
}
