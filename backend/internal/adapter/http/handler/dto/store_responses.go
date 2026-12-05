package dto

import (
	"strings"
	"time"

	appcatalog "github.com/bergsantana/encomendo/backend/internal/app/catalog"
	apporder "github.com/bergsantana/encomendo/backend/internal/app/order"
	apportal "github.com/bergsantana/encomendo/backend/internal/app/portal"
	"github.com/bergsantana/encomendo/backend/internal/app/storefront"
	"github.com/bergsantana/encomendo/backend/internal/domain/catalog"
	"github.com/bergsantana/encomendo/backend/internal/domain/charge"
	"github.com/bergsantana/encomendo/backend/internal/domain/order"
	"github.com/bergsantana/encomendo/backend/internal/domain/portal"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// The types below are the store page, tracking and client area answers
// (ADR 0033). They are their own types, never admin types with fields left
// empty: none has a field for a supplier, a cost, a margin, an alert, an
// expected date, a check, a staff name or the history, and none may be added
// (docs/product/design-document.md, System rules). TestStoreDTOs_NoInternalFields
// walks them.

// StorePhotoPath is where a photo of the store page is read: stable, and it
// redirects to a signed URL (ADR 0033). It never carries a storage key.
func StorePhotoPath(id shared.PhotoID) string { return "/api/v1/store/photos/" + id.String() }

// StorePhoto is the StorePhoto schema.
type StorePhoto struct {
	URL string `json:"url"`
}

func newStorePhotos(refs []appcatalog.StorePhotoRef) []StorePhoto {
	out := make([]StorePhoto, 0, len(refs))
	for _, r := range refs {
		out = append(out, StorePhoto{URL: StorePhotoPath(r.ID)})
	}
	return out
}

func newPagePhoto(id *shared.PhotoID) *StorePhoto {
	if id == nil {
		return nil
	}
	return &StorePhoto{URL: StorePhotoPath(*id)}
}

// StoreWords is the StoreWords schema: the niche words of the template.
type StoreWords struct {
	Item         string  `json:"item"`
	Items        string  `json:"items"`
	Assembly     string  `json:"assembly"`
	Fits         *string `json:"fits"`
	FitsQuestion *string `json:"fitsQuestion"`
}

// NewStoreWords maps the words; an empty field and question are null.
func NewStoreWords(w portal.Words) StoreWords {
	return StoreWords{
		Item: w.Item, Items: w.Items, Assembly: w.Assembly, Fits: nullIfEmpty(w.Fits), FitsQuestion: nullIfEmpty(w.FitsQuestion),
	}
}

func nullIfEmpty(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}

// StoreSections is the StoreSections schema.
type StoreSections struct {
	Kits     bool `json:"kits"`
	Build    bool `json:"build"`
	Tracking bool `json:"tracking"`
}

func newStoreSections(s portal.Sections) StoreSections {
	return StoreSections{Kits: s.Kits, Build: s.Build, Tracking: s.Tracking}
}

// StoreInfoField is the StoreInfoField schema.
type StoreInfoField struct {
	Title string `json:"title"`
	Text  string `json:"text"`
}

// StoreInfo is the StoreInfo schema.
type StoreInfo struct {
	Description   string           `json:"description,omitempty"`
	Hours         string           `json:"hours,omitempty"`
	PickupAddress string           `json:"pickupAddress,omitempty"`
	Extra         []StoreInfoField `json:"extra"`
}

func newStoreInfo(i portal.Info) StoreInfo {
	out := StoreInfo{Description: i.Description, Hours: i.Hours, PickupAddress: i.PickupAddress, Extra: make([]StoreInfoField, 0, len(i.Extra))}
	for _, f := range i.Extra {
		out.Extra = append(out.Extra, StoreInfoField{Title: f.Title, Text: f.Text})
	}
	return out
}

// StoreFilterValue is one value of the page filter.
type StoreFilterValue struct {
	ID    shared.AttributeValueID `json:"id"`
	Label string                  `json:"label"`
}

// StoreFilter is the StoreFilter schema.
type StoreFilter struct {
	AttributeID shared.AttributeID `json:"attributeId"`
	Name        string             `json:"name"`
	Question    string             `json:"question"`
	Values      []StoreFilterValue `json:"values"`
}

func newStoreFilter(f *apportal.PageFilter) *StoreFilter {
	if f == nil {
		return nil
	}
	out := &StoreFilter{AttributeID: f.AttributeID, Name: f.Name, Question: f.Question, Values: make([]StoreFilterValue, 0, len(f.Values))}
	for _, v := range f.Values {
		out.Values = append(out.Values, StoreFilterValue{ID: v.ID, Label: v.Label})
	}
	return out
}

// StorePage is the StorePage schema. It never carries an internal setting.
type StorePage struct {
	Published   bool           `json:"published"`
	Name        string         `json:"name"`
	Words       StoreWords     `json:"words"`
	Colour      portal.Colour  `json:"colour"`
	Logo        *StorePhoto    `json:"logo,omitempty"`
	Cover       *StorePhoto    `json:"cover,omitempty"`
	Sections    *StoreSections `json:"sections,omitempty"`
	Filter      *StoreFilter   `json:"filter,omitempty"`
	Info        *StoreInfo     `json:"info,omitempty"`
	WhatsAppURL string         `json:"whatsappUrl,omitempty"`
	// PresentationKey and Hero are the page's style and "Capa" (ADR 0036).
	// Nothing else of the style's settings is public.
	PresentationKey portal.PresentationKey `json:"presentationKey,omitempty"`
	Hero            *StoreHero             `json:"hero,omitempty"`
	// The appearance settings (ADR 0037): theme and header also while
	// unpublished (the header without links), the rest only when published,
	// with only what the page shows. No setting carries a price, a cost or
	// anything internal.
	Theme          *StoreTheme      `json:"theme,omitempty"`
	Header         *StoreHeader     `json:"header,omitempty"`
	Strip          *StorePageStrip  `json:"strip,omitempty"`
	CatalogDisplay *CatalogDisplay  `json:"catalogDisplay,omitempty"`
	Footer         *StorePageFooter `json:"footer,omitempty"`
	// PrivacyNotice and MeasuresAds are present, and true, only when set
	// (ADR 0043, phase 4): never anything of the Meta connection.
	PrivacyNotice bool `json:"privacyNotice,omitempty"`
	MeasuresAds   bool `json:"measuresAds,omitempty"`
	// AsksWhatsappNews is present, and true, only when Finalizar shows the
	// box "Quero receber novidades da loja pelo WhatsApp" (ADR 0043, phase
	// 5): the only thing of campaigns the store page receives (rule 7).
	AsksWhatsappNews bool `json:"asksWhatsappNews,omitempty"`
	// TakesOrders says Finalizar's "Fazer pedido e pagar" is on (ADR 0048
	// choice I): always present, false while the store can't take online
	// payments ("Esta loja ainda não recebe pedidos pelo site.").
	TakesOrders bool `json:"takesOrders"`
}

// NewStorePage maps the page's view. An unpublished page has no sections,
// filter or information (the use case left them out).
func NewStorePage(v storefront.PageView) StorePage {
	out := StorePage{
		Published: v.Published, Name: v.Name, Words: NewStoreWords(v.Words), Colour: v.Colour,
		Logo: newPagePhoto(v.Logo), Cover: newPagePhoto(v.Cover), Filter: newStoreFilter(v.Filter), WhatsAppURL: v.WhatsAppURL,
	}
	if v.Sections != nil {
		s := newStoreSections(*v.Sections)
		out.Sections = &s
	}
	if v.Info != nil {
		i := newStoreInfo(*v.Info)
		out.Info = &i
	}
	out.PresentationKey = v.PresentationKey
	if h := v.Hero; h != nil {
		out.Hero = &StoreHero{Title: h.Title, Text: h.Text, CTA: h.CTA, Label: h.Label, Shade: h.Shade, Panel: h.Panel}
		if h.Focal != nil {
			out.Hero.FocalPoint = &FocalPoint{X: h.Focal.X, Y: h.Focal.Y}
		}
	}
	if v.Theme != nil {
		out.Theme = newStoreTheme(*v.Theme)
	}
	if v.CatalogDisplay != nil {
		out.CatalogDisplay = newCatalogDisplay(*v.CatalogDisplay)
	}
	out.Header, out.Strip = newPageHeader(v.Header), newPageStrip(v.Strip)
	out.Footer = newPageFooter(v.Footer, newPagePhoto(v.FooterImage), v.WhatsAppURL)
	out.PrivacyNotice, out.MeasuresAds = v.PrivacyNotice, v.MeasuresAds
	out.AsksWhatsappNews, out.TakesOrders = v.AsksWhatsappNews, v.TakesOrders
	return out
}

// StoreChoice is the StoreChoice schema.
type StoreChoice struct {
	ID         shared.ChoiceID `json:"id"`
	Label      string          `json:"label"`
	ExtraPrice shared.Money    `json:"extraPrice"`
	ExtraDays  int             `json:"extraDays"`
}

// StoreOption is the StoreOption schema.
type StoreOption struct {
	ID       shared.OptionID `json:"id"`
	Name     string          `json:"name"`
	Required bool            `json:"required"`
	Choices  []StoreChoice   `json:"choices"`
}

func newStoreOptions(in []appcatalog.StoreOption) []StoreOption {
	out := make([]StoreOption, 0, len(in))
	for _, o := range in {
		opt := StoreOption{ID: o.ID, Name: o.Name, Required: o.Required, Choices: make([]StoreChoice, 0, len(o.Choices))}
		for _, c := range o.Choices {
			opt.Choices = append(opt.Choices, StoreChoice{ID: c.ID, Label: c.Label, ExtraPrice: c.ExtraPrice, ExtraDays: c.ExtraDays})
		}
		out = append(out, opt)
	}
	return out
}

// StoreCategory is the StoreCategory schema.
type StoreCategory struct {
	ID   shared.CategoryID `json:"id"`
	Name string            `json:"name"`
}

// StoreCardOffer is the StoreCardOffer schema: the card line of a product of
// a store that takes online payment, "ou {count}x de R$ {installment} sem
// juros" (noInterest) or "ou até {count}x no cartão". Never a rate, a fee or
// what the client pays when the client pays the interest.
type StoreCardOffer struct {
	Count       int           `json:"count"`
	NoInterest  bool          `json:"noInterest"`
	Installment *shared.Money `json:"installment,omitempty"`
}

func newStoreCardOffer(o *charge.CardOffer) *StoreCardOffer {
	if o == nil {
		return nil
	}
	out := &StoreCardOffer{Count: o.Count, NoInterest: o.NoInterest}
	if o.NoInterest {
		out.Installment = &o.Installment
	}
	return out
}

// StoreItem is the StoreItem schema: a published item, with no supplier,
// cost, margin or stock count. An item on request has no price and may have
// an inquiryUrl (ADR 0037).
type StoreItem struct {
	ID               shared.ItemID             `json:"id"`
	Name             string                    `json:"name"`
	Description      string                    `json:"description,omitempty"`
	CategoryID       *shared.CategoryID        `json:"categoryId,omitempty"`
	Price            *shared.Money             `json:"price,omitempty"`
	PriceOnRequest   bool                      `json:"priceOnRequest"`
	InquiryURL       string                    `json:"inquiryUrl,omitempty"`
	CardInstallments *StoreCardOffer           `json:"cardInstallments,omitempty"`
	ReadyDays        int                       `json:"readyDays"`
	FitsValues       []shared.AttributeValueID `json:"fitsValueIds"`
	Options          []StoreOption             `json:"options"`
	Photos           []StorePhoto              `json:"photos"`
}

// StoreKitAlternative is one item a client may swap a kit item for.
type StoreKitAlternative struct {
	ItemID       shared.ItemID `json:"itemId"`
	Name         string        `json:"name"`
	UnitPrice    shared.Money  `json:"unitPrice"`
	ReadyDays    int           `json:"readyDays"`
	KitPrice     shared.Money  `json:"kitPrice"`
	KitTotalDays int           `json:"kitTotalDays"`
}

// StoreKitItem is the StoreKitItem schema.
type StoreKitItem struct {
	ItemID       shared.ItemID         `json:"itemId"`
	Name         string                `json:"name"`
	Quantity     int                   `json:"quantity"`
	UnitPrice    shared.Money          `json:"unitPrice"`
	ReadyDays    int                   `json:"readyDays"`
	Swappable    bool                  `json:"swappable"`
	Alternatives []StoreKitAlternative `json:"alternatives"`
	Options      []StoreOption         `json:"options"`
}

// StoreKit is the StoreKit schema. A kit on request has no price and no
// discount, and may have an inquiryUrl (ADR 0037).
type StoreKit struct {
	ID               shared.KitID              `json:"id"`
	Name             string                    `json:"name"`
	Description      string                    `json:"description,omitempty"`
	Price            *shared.Money             `json:"price,omitempty"`
	PriceOnRequest   bool                      `json:"priceOnRequest"`
	InquiryURL       string                    `json:"inquiryUrl,omitempty"`
	CardInstallments *StoreCardOffer           `json:"cardInstallments,omitempty"`
	SingleItemsTotal shared.Money              `json:"singleItemsTotal"`
	Discount         *shared.Money             `json:"discount,omitempty"`
	SwapDiscount     catalog.SwapMode          `json:"swapDiscount"`
	TotalDays        int                       `json:"totalDays"`
	Items            []StoreKitItem            `json:"items"`
	FitsValues       []shared.AttributeValueID `json:"fitsValueIds"`
	Photos           []StorePhoto              `json:"photos"`
}

// StoreCatalog is the StoreCatalog schema.
type StoreCatalog struct {
	Categories []StoreCategory `json:"categories"`
	Items      []StoreItem     `json:"items"`
	Kits       []StoreKit      `json:"kits"`
}

func fitsValues(in []shared.AttributeValueID) []shared.AttributeValueID {
	return append([]shared.AttributeValueID{}, in...)
}

// NewStoreItem maps a published item.
func NewStoreItem(i appcatalog.StoreItem) StoreItem {
	out := StoreItem{
		ID: i.ID, Name: i.Name, Description: i.Description, Price: priceUnless(i.Price, i.PriceOnRequest),
		PriceOnRequest: i.PriceOnRequest, InquiryURL: i.InquiryURL, CardInstallments: newStoreCardOffer(i.Card), ReadyDays: i.ReadyDays,
		FitsValues: fitsValues(i.AttributeValueIDs), Options: newStoreOptions(i.Options), Photos: newStorePhotos(i.Photos),
	}
	if !i.CategoryID.IsZero() {
		out.CategoryID = &i.CategoryID
	}
	return out
}

// NewStoreKit maps a published kit.
func NewStoreKit(k appcatalog.StoreKit) StoreKit {
	out := StoreKit{
		ID: k.ID, Name: k.Name, Description: k.Description, Price: priceUnless(k.Price, k.PriceOnRequest),
		PriceOnRequest: k.PriceOnRequest, InquiryURL: k.InquiryURL, CardInstallments: newStoreCardOffer(k.Card), SingleItemsTotal: k.SingleItemsTotal,
		Discount: priceUnless(k.Discount, k.PriceOnRequest), SwapDiscount: k.SwapDiscount, TotalDays: k.TotalDays,
		Items: make([]StoreKitItem, 0, len(k.Items)), FitsValues: fitsValues(k.AttributeValueIDs), Photos: newStorePhotos(k.Photos),
	}
	for _, it := range k.Items {
		ki := StoreKitItem{
			ItemID: it.ItemID, Name: it.ItemName, Quantity: it.Quantity, UnitPrice: it.UnitPrice, ReadyDays: it.ReadyDays,
			Swappable: it.Swappable, Alternatives: make([]StoreKitAlternative, 0, len(it.Alternatives)), Options: newStoreOptions(it.Options),
		}
		for _, a := range it.Alternatives {
			ki.Alternatives = append(ki.Alternatives, StoreKitAlternative{
				ItemID: a.ItemID, Name: a.ItemName, UnitPrice: a.UnitPrice, ReadyDays: a.ReadyDays,
				KitPrice: a.KitPrice, KitTotalDays: a.KitTotalDays,
			})
		}
		out.Items = append(out.Items, ki)
	}
	return out
}

// NewStoreCatalog maps the published catalog. The item fields (Attributes)
// are not part of it: the page's filter carries the one the store chose.
func NewStoreCatalog(c appcatalog.StoreCatalog) StoreCatalog {
	out := StoreCatalog{
		Categories: make([]StoreCategory, 0, len(c.Categories)),
		Items:      make([]StoreItem, 0, len(c.Items)), Kits: make([]StoreKit, 0, len(c.Kits)),
	}
	for _, cat := range c.Categories {
		out.Categories = append(out.Categories, StoreCategory{ID: cat.ID, Name: cat.Name})
	}
	for _, i := range c.Items {
		out.Items = append(out.Items, NewStoreItem(i))
	}
	for _, k := range c.Kits {
		out.Kits = append(out.Kits, NewStoreKit(k))
	}
	return out
}

// PreviewPhotoIDs lists the id of every photo of the catalog, in order, for
// the signed read URLs NewPreviewCatalog takes.
func PreviewPhotoIDs(c appcatalog.StoreCatalog) []shared.PhotoID {
	var ids []shared.PhotoID
	for _, i := range c.Items {
		for _, p := range i.Photos {
			ids = append(ids, p.ID)
		}
	}
	for _, k := range c.Kits {
		for _, p := range k.Photos {
			ids = append(ids, p.ID)
		}
	}
	return ids
}

// NewPreviewCatalog maps the published catalog for the page builder's
// preview: the same answer as NewStoreCatalog, but each photo is the signed
// read URL in urls instead of the store page path, which only works on a
// store host and not on the admin host the preview runs in. A photo with no
// URL (not published, or not found) is left out. The URLs are for the staff
// member who asked; the store page itself never sends one.
func NewPreviewCatalog(c appcatalog.StoreCatalog, urls map[shared.PhotoID]string) StoreCatalog {
	out := NewStoreCatalog(c)
	for i, item := range c.Items {
		out.Items[i].Photos = previewPhotos(item.Photos, urls)
	}
	for i, kit := range c.Kits {
		out.Kits[i].Photos = previewPhotos(kit.Photos, urls)
	}
	return out
}

func previewPhotos(refs []appcatalog.StorePhotoRef, urls map[shared.PhotoID]string) []StorePhoto {
	out := make([]StorePhoto, 0, len(refs))
	for _, r := range refs {
		if url, ok := urls[r.ID]; ok {
			out = append(out, StorePhoto{URL: url})
		}
	}
	return out
}

// StorePreview is the StorePreview schema.
type StorePreview struct {
	Page    StorePage    `json:"page"`
	Catalog StoreCatalog `json:"catalog"`
}

// StoreQuoteKit names a kit line's kit.
type StoreQuoteKit struct {
	ID   shared.KitID `json:"id"`
	Name string       `json:"name"`
}

// StoreQuoteItem is one item of a cart line.
type StoreQuoteItem struct {
	Name      string       `json:"name"`
	Quantity  int          `json:"quantity"`
	UnitPrice shared.Money `json:"unitPrice"`
	Options   []string     `json:"options"`
	ReadyNow  bool         `json:"readyNow"`
}

// StoreQuoteLine is one line of the cart.
type StoreQuoteLine struct {
	Kit   *StoreQuoteKit   `json:"kit,omitempty"`
	Price shared.Money     `json:"price"`
	Items []StoreQuoteItem `json:"items"`
}

// StoreQuote is the StoreQuote schema: the cart's total, sinal and
// ready-by date. It never shows the assembly days or the margin.
type StoreQuote struct {
	// Freight, Shipping and ShippingGone are the frete the client chose
	// (ADR 0038): in the client's words, never a cost or an account.
	Freight        *shared.Money        `json:"freight,omitempty"`
	Shipping       *StoreShippingChoice `json:"shipping,omitempty"`
	ShippingGone   bool                 `json:"shippingGone,omitempty"`
	Lines          []StoreQuoteLine     `json:"lines"`
	Total          shared.Money         `json:"total"`
	Deposit        shared.Money         `json:"deposit"`
	DepositPercent int                  `json:"depositPercent"`
	// NoDepositDue is "Sem sinal": the order is confirmed when it is made
	// (ADR 0039 section 9).
	NoDepositDue   bool             `json:"noDepositDue"`
	ReadyBy        shared.CivilDate `json:"readyBy"`
	FreightToAgree bool             `json:"freightToAgree"`
	// Checkout, Minimum and BelowMinimum are ADR 0046's: what "Pagar ao
	// fazer o pedido" asks at once, and the store page's minimum order.
	Checkout     *StoreCheckoutDue `json:"checkout,omitempty"`
	Minimum      *shared.Money     `json:"minimum,omitempty"`
	BelowMinimum bool              `json:"belowMinimum,omitempty"`
	// MissingToMinimum is with BelowMinimum only: minimum less the items.
	MissingToMinimum *shared.Money `json:"missingToMinimum,omitempty"`
}

// StoreCheckoutDue is the StoreCheckoutDue schema. Raised and WholeOrder
// are present only when true, and never together (ADR 0048 choice D: a
// sinal whose saldo would be below the minimum asks the whole order).
type StoreCheckoutDue struct {
	Kind       order.PaymentKind `json:"kind"`
	Amount     shared.Money      `json:"amount"`
	Raised     bool              `json:"raised,omitempty"`
	WholeOrder bool              `json:"wholeOrder,omitempty"`
}

// StoreCheckout is the StoreCheckout schema: the payment a placed order
// waits for, until when.
type StoreCheckout struct {
	Kind       order.PaymentKind `json:"kind"`
	Amount     shared.Money      `json:"amount"`
	ExpiresAt  time.Time         `json:"expiresAt"`
	WholeOrder bool              `json:"wholeOrder,omitempty"`
}

func newStoreCheckout(c *apporder.StoreCheckoutView) *StoreCheckout {
	if c == nil {
		return nil
	}
	return &StoreCheckout{Kind: c.Kind, Amount: c.Amount, ExpiresAt: c.ExpiresAt.UTC(), WholeOrder: c.Whole}
}

func newStoreQuoteLines(in []apporder.StoreQuoteLine) []StoreQuoteLine {
	out := make([]StoreQuoteLine, 0, len(in))
	for _, l := range in {
		line := StoreQuoteLine{Price: l.Price, Items: make([]StoreQuoteItem, 0, len(l.Items))}
		if l.Kit != nil {
			line.Kit = &StoreQuoteKit{ID: l.Kit.ID, Name: l.Kit.Name}
		}
		for _, it := range l.Items {
			line.Items = append(line.Items, StoreQuoteItem{
				Name: it.Name, Quantity: it.Quantity, UnitPrice: it.UnitPrice,
				Options: append([]string{}, it.Options...), ReadyNow: it.ReadyNow,
			})
		}
		out = append(out, line)
	}
	return out
}

// NewStoreQuote maps a quote.
func NewStoreQuote(q apporder.StoreQuoteView) StoreQuote {
	out := StoreQuote{
		Lines: newStoreQuoteLines(q.Lines), Total: q.Total, Deposit: q.Deposit, DepositPercent: q.DepositPercent,
		NoDepositDue: q.NoDepositDue, ReadyBy: q.ReadyBy, FreightToAgree: q.FreightToAgree,
		Shipping: newStoreShippingChoice(q.Shipping), ShippingGone: q.ShippingGone,
		Minimum: moneyOrNil(q.Minimum), BelowMinimum: q.BelowMinimum,
	}
	if q.PayNow != nil {
		out.Checkout = &StoreCheckoutDue{Kind: q.PayNow.Kind, Amount: q.PayNow.Amount, Raised: q.PayNow.Raised, WholeOrder: q.PayNow.Whole}
	}
	if q.BelowMinimum {
		out.MissingToMinimum = moneyOrNil(q.ShortOfMinimum)
	}
	if q.Shipping != nil {
		out.Freight = moneyOrNil(q.Freight)
	}
	return out
}

// Pix is the Pix schema: the store's key, which anyone who places an order
// there is shown (ADR 0033).
type Pix struct {
	Kind     portal.PixKind `json:"kind"`
	Key      string         `json:"key"`
	Receiver string         `json:"receiver,omitempty"`
}

func newPix(p *storefront.PixView) *Pix {
	if p == nil {
		return nil
	}
	return &Pix{Kind: p.Kind, Key: p.Key, Receiver: p.Receiver}
}

// StorePlacedOrder is the StorePlacedOrder schema.
type StorePlacedOrder struct {
	// Freight and Shipping are the frete in Total (ADR 0038); both are left
	// out when the frete is "a combinar".
	Freight  *shared.Money        `json:"freight,omitempty"`
	Shipping *StoreShippingChoice `json:"shipping,omitempty"`
	Number   string               `json:"number"`
	Total    shared.Money         `json:"total"`
	Deposit  shared.Money         `json:"deposit"`
	// NoDepositDue is "Pedido confirmado!": nothing is awaited (ADR 0039).
	NoDepositDue      bool             `json:"noDepositDue"`
	ReadyBy           shared.CivilDate `json:"readyBy"`
	TrackingURL       string           `json:"trackingUrl,omitempty"`
	Replayed          bool             `json:"replayed"`
	Pix               *Pix             `json:"pix,omitempty"`
	WhatsAppURL       string           `json:"whatsappUrl,omitempty"`
	ConfirmationEmail bool             `json:"confirmationEmail"`
	// Checkout is the payment the order waits for (ADR 0046).
	Checkout *StoreCheckout `json:"checkout,omitempty"`
}

// NewStorePlacedOrder maps a placed order. The email address typed, the
// lines and the contact stay out of it.
func NewStorePlacedOrder(v storefront.PlacedView) StorePlacedOrder {
	out := StorePlacedOrder{
		Number: v.Number, Total: v.Total, Deposit: v.Deposit, NoDepositDue: v.NoDepositDue, ReadyBy: v.ReadyBy, TrackingURL: v.TrackingURL,
		Replayed: v.Replayed, Pix: newPix(v.Pix), WhatsAppURL: v.WhatsAppURL, ConfirmationEmail: v.ConfirmationEmail,
		Shipping: newStoreShippingChoice(v.Shipping), Checkout: newStoreCheckout(v.PaymentTerm),
	}
	if v.Shipping != nil || (!v.Freight.IsZero() && v.Freight.Currency() != "") {
		out.Freight = moneyOrNil(v.Freight)
	}
	return out
}

// ClientStore is the ClientStore schema.
type ClientStore struct {
	Name string      `json:"name"`
	Slug string      `json:"slug"`
	Logo *StorePhoto `json:"logo,omitempty"`
}

// StoreOrigins is where the stores live, as STORE_ORIGIN_TEMPLATE says it:
// "https://{slug}.encomendo.com.br". It builds the address of a store's page
// and the logo's address, which is relative on the store's own page (the zero
// value) and absolute on the store's host in the client area, which lives on
// another host (ADR 0033).
type StoreOrigins struct {
	Template string
}

// Origin returns the address of a store's page.
func (u StoreOrigins) Origin(slug string) string {
	return strings.TrimSuffix(strings.ReplaceAll(u.Template, "{slug}", slug), "/")
}

func (u StoreOrigins) store(s apporder.ClientStoreView) ClientStore {
	out := ClientStore{Name: s.Name, Slug: s.Slug}
	if s.Logo == nil {
		return out
	}
	path := StorePhotoPath(*s.Logo)
	if u.Template != "" {
		path = u.Origin(s.Slug) + path
	}
	out.Logo = &StorePhoto{URL: path}
	return out
}

// ClientStep is one status by its client label.
type ClientStep struct {
	Label string             `json:"label"`
	State apporder.StepState `json:"state"`
}

// ClientItem is one item in plain words.
type ClientItem struct {
	Name     string            `json:"name"`
	Quantity int               `json:"quantity"`
	Options  []string          `json:"options"`
	State    order.ClientState `json:"state,omitempty"`
}

// ClientOrder is the ClientOrder schema: the order as its client sees it.
// It has no field for a supplier, a cost, a margin, an alert, an expected
// date, a check, a staff name, the history, an address or what the store
// knows about the customer.
type ClientOrder struct {
	ID              *shared.OrderID   `json:"id,omitempty"`
	Store           ClientStore       `json:"store"`
	Number          string            `json:"number"`
	Steps           []ClientStep      `json:"steps"`
	Cancelled       bool              `json:"cancelled"`
	AwaitingDeposit bool              `json:"awaitingDeposit"`
	DeliveryDate    *shared.CivilDate `json:"deliveryDate,omitempty"`
	Handover        order.Handover    `json:"handover"`
	PickupAddress   string            `json:"pickupAddress,omitempty"`
	Items           []ClientItem      `json:"items"`
	Total           shared.Money      `json:"total"`
	Paid            shared.Money      `json:"paid"`
	BalanceDue      shared.Money      `json:"balanceDue"`
	DepositDue      shared.Money      `json:"depositDue"`
	Linked          bool              `json:"linked"`
	// Freight, Shipping and Shipments are the frete and the packages on
	// their way (ADR 0038), in the client's words: no label cost, no id of
	// Melhor Envio, no supplier's code, no document of the store.
	Freight   *shared.Money        `json:"freight,omitempty"`
	Shipping  *StoreShippingChoice `json:"shipping,omitempty"`
	Shipments []ClientShipment     `json:"shipments,omitempty"`
	// Checkout is the order's term under "Pagar ao fazer o pedido" while it
	// awaits or once it expired (ADR 0046): amounts and dates only.
	Checkout *ClientCheckout `json:"checkout,omitempty"`
}

// ClientCheckout is the ClientCheckout schema. The owner's "A devolver" of
// a late payment reads store_refunds to the client: the store gives it back.
type ClientCheckout struct {
	State       order.CheckoutState `json:"state"`
	Kind        order.PaymentKind   `json:"kind"`
	Amount      shared.Money        `json:"amount"`
	ExpiresAt   time.Time           `json:"expiresAt"`
	LatePayment string              `json:"latePayment,omitempty"`
	WholeOrder  bool                `json:"wholeOrder,omitempty"`
}

func newClientCheckout(c *apporder.ClientCheckoutView) *ClientCheckout {
	if c == nil {
		return nil
	}
	late := string(c.Late)
	if c.Late == order.LateToRefund {
		late = "store_refunds"
	}
	return &ClientCheckout{State: c.State, Kind: c.Kind, Amount: c.Amount, ExpiresAt: c.ExpiresAt.UTC(), LatePayment: late, WholeOrder: c.Whole}
}

// NewClientOrder maps the client's view of an order.
func (u StoreOrigins) NewClientOrder(v apporder.ClientOrderView) ClientOrder {
	out := ClientOrder{
		Store: u.store(v.Store), Number: v.Number, Steps: make([]ClientStep, 0, len(v.Steps)), Cancelled: v.Cancelled,
		AwaitingDeposit: v.AwaitingDeposit, DeliveryDate: v.DeliveryDate, Handover: v.Handover, PickupAddress: v.PickupAddress,
		Items: make([]ClientItem, 0, len(v.Items)), Total: v.Total, Paid: v.Paid, BalanceDue: v.BalanceDue,
		DepositDue: v.DepositDue, Linked: v.Linked, Checkout: newClientCheckout(v.PaymentTerm),
	}
	if !v.ID.IsZero() {
		out.ID = &v.ID
	}
	out.Freight, out.Shipping = moneyOrNil(v.Freight), newStoreShippingChoice(v.Shipping)
	if v.Handover == order.HandoverDelivery {
		out.Shipments = newClientShipments(v.Shipments)
	}
	for _, s := range v.Steps {
		out.Steps = append(out.Steps, ClientStep{Label: s.Label, State: s.State})
	}
	for _, i := range v.Items {
		out.Items = append(out.Items, ClientItem{Name: i.Name, Quantity: i.Quantity, Options: append([]string{}, i.Options...), State: i.State})
	}
	return out
}

// StoreTracking is the StoreTracking schema: the order, the PIX key while
// the sinal is due, and "Falar com a loja".
type StoreTracking struct {
	Order       ClientOrder `json:"order"`
	Pix         *Pix        `json:"pix,omitempty"`
	WhatsAppURL string      `json:"whatsappUrl,omitempty"`
	// PayViaLink is Minhas encomendas' only: pay on the link the store sent.
	PayViaLink bool `json:"payViaLink,omitempty"`
	// OrderDocument says the order keeps the CPF or CNPJ typed at
	// Finalizar (ADR 0042), never which.
	OrderDocument bool `json:"orderDocument,omitempty"`
}

// NewStoreTracking maps the tracking page's view.
func (u StoreOrigins) NewStoreTracking(v storefront.TrackingView) StoreTracking {
	return StoreTracking{Order: u.NewClientOrder(v.Order), Pix: newPix(v.Pix), WhatsAppURL: v.WhatsAppURL, OrderDocument: v.Order.OrderDocument}
}

// NewClientAreaOrder maps one order of Minhas encomendas: the same shape
// as tracking, with the PIX key while the sinal is due and the store's
// WhatsApp link, built by the caller from its number.
func (u StoreOrigins) NewClientAreaOrder(v apporder.ClientOrderView, whatsAppURL string) StoreTracking {
	out := StoreTracking{Order: u.NewClientOrder(v), WhatsAppURL: whatsAppURL, PayViaLink: v.PayViaLink}
	if v.Pix != nil {
		out.Pix = &Pix{Kind: v.Pix.Kind, Key: v.Pix.Value, Receiver: v.Pix.Receiver}
	}
	return out
}

// ClaimResult is the ClaimResult schema.
type ClaimResult struct {
	Result apporder.ClaimOutcome `json:"result"`
}

// ClientOrderSummary is the ClientOrderSummary schema: one card of Minhas
// encomendas.
type ClientOrderSummary struct {
	ID              shared.OrderID    `json:"id"`
	Store           ClientStore       `json:"store"`
	Number          string            `json:"number"`
	Step            string            `json:"step"`
	Cancelled       bool              `json:"cancelled"`
	AwaitingDeposit bool              `json:"awaitingDeposit"`
	AwaitingPayment bool              `json:"awaitingPayment,omitempty"`
	DeliveryDate    *shared.CivilDate `json:"deliveryDate,omitempty"`
	BalanceDue      shared.Money      `json:"balanceDue"`
}

// NewClientOrderPage maps one page of Minhas encomendas.
func (u StoreOrigins) NewClientOrderPage(p shared.Page[apporder.ClientOrderSummary]) Page[ClientOrderSummary] {
	return NewPage(p, func(s apporder.ClientOrderSummary) ClientOrderSummary {
		return ClientOrderSummary{
			ID: s.ID, Store: u.store(s.Store), Number: s.Number, Step: s.Step, Cancelled: s.Cancelled,
			AwaitingDeposit: s.AwaitingDeposit, AwaitingPayment: s.AwaitingPayment, DeliveryDate: s.DeliveryDate, BalanceDue: s.BalanceDue,
		}
	})
}
