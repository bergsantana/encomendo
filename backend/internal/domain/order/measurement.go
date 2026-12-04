package order

import (
	"net/netip"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// The limits of measuring the store's Meta ads (ADR 0043, phase 4).
const (
	// MeasurementWindow is Meta's 7-day click window and its 7-day limit on
	// an event's time: an arrival older than this is dropped, the click id
	// is kept no longer, and a "Pagamento" is sent only within it of the
	// placing.
	MeasurementWindow = 7 * 24 * time.Hour
	// MaxUserAgent is the longest user agent kept for a Purchase; a longer
	// one is cut.
	MaxUserAgent = 512
	// measuredCurrency is the only currency Meta is sent a value in.
	measuredCurrency = "BRL"
)

// fbclidShape is the contract's StoreMeasurementInput.fbclid.
var fbclidShape = regexp.MustCompile(`^[A-Za-z0-9_-]{1,500}$`)

// AdVia says how an order came from one of the store's ads.
type AdVia string

// The ways an order comes from an ad (docs/api/openapi.yaml, OrderFromAd).
const (
	// AdViaStorePage: a store page order whose client answered "Aceitar"
	// on the measuring notice.
	AdViaStorePage AdVia = "store_page"
	// AdViaLeadForm: an order made with "Criar pedido" from an Interessado
	// of the ad's form. Nothing of it goes to Meta.
	AdViaLeadForm AdVia = "lead_form"
)

// Arrival is what the store page kept of the visitor's last arrival from an
// ad after "Aceitar": Meta's click id, the utm_campaign and when the visitor
// arrived by the browser's clock (zero: the time of the order).
type Arrival struct {
	FBClid   string
	Campaign string
	LandedAt time.Time
}

// AdSource is what an order keeps of the ad it came from and of the
// measuring consent (ADR 0043, phase 4). It is a plain record, made by
// NewStorePageSource or NewLeadFormSource and restored field by field by
// the repository; Stop is its one change. Only a store page source carries a
// consent, a click id and a stop; a lead form source keeps the ad only.
type AdSource struct {
	Order shared.OrderID
	Via   AdVia
	// Ad is the store's ad, or zero when the arrival named none.
	Ad shared.ID
	// ConsentAt is when the order was placed with "Aceitar".
	ConsentAt time.Time
	// FBC is Meta's click id, fb.1.{ms}.{fbclid}, and Phone the WhatsApp
	// typed at Finalizar (digits): what Meta matches the events by, kept
	// until MatchExpiresAt, MeasurementWindow after the placing.
	FBC            string
	Phone          string
	MatchExpiresAt time.Time
	// StoppedAt and StoppedBy are "Parar a medição".
	StoppedAt time.Time
	StoppedBy shared.UserID
}

// NewStorePageSource is the source of a store page order placed at now with
// "Aceitar", by a client who typed phone. Measuring never refuses an order:
// a landing in the future is now; one older than MeasurementWindow drops
// the click id and the campaign; an fbclid out of the contract's shape is
// dropped, and so is a phone that is not 10 to 13 digits. It returns the
// source, with no ad yet, and the campaign the caller looks the store's ad
// up by ("" for none).
func NewStorePageSource(id shared.OrderID, a Arrival, phone string, now time.Time) (AdSource, string) {
	src := AdSource{Order: id, Via: AdViaStorePage, ConsentAt: now}
	if d := shared.Digits(phone); len(d) >= 10 && len(d) <= 13 {
		src.Phone = d
	}
	landed := a.LandedAt
	if landed.IsZero() || landed.After(now) {
		landed = now
	}
	campaign := strings.TrimSpace(a.Campaign)
	if now.Sub(landed) > MeasurementWindow {
		campaign = ""
	} else if fbclidShape.MatchString(a.FBClid) {
		src.FBC = "fb.1." + strconv.FormatInt(landed.UnixMilli(), 10) + "." + a.FBClid
	}
	if src.FBC != "" || src.Phone != "" {
		src.MatchExpiresAt = now.Add(MeasurementWindow)
	}
	return src, campaign
}

// NewLeadFormSource is the source of an order made with "Criar pedido" from
// an Interessado of ad's form.
func NewLeadFormSource(id shared.OrderID, ad shared.ID) AdSource {
	return AdSource{Order: id, Via: AdViaLeadForm, Ad: ad}
}

// AdOfCampaign returns the ad id an utm_campaign names: Encomendo's links
// carry the ad's own id (ADR 0043, phase 2). Anything else names no ad.
func AdOfCampaign(campaign string) (shared.ID, bool) {
	id, err := shared.ParseID(campaign)
	if err != nil || id.IsZero() {
		return shared.ID{}, false
	}
	return id, true
}

// Measured reports whether the order's events may still go to Meta: a
// store page source with the client's consent, not stopped.
func (s AdSource) Measured() bool {
	return s.Via == AdViaStorePage && !s.ConsentAt.IsZero() && s.StoppedAt.IsZero()
}

// Stop is "Parar a medição" by by at now: the click id and the ad are
// forgotten and the stop recorded; the consent stays as the record. It
// reports false, changing nothing, for a source with no consent or one
// already stopped.
func (s *AdSource) Stop(by shared.UserID, now time.Time) bool {
	if !s.Measured() || by.IsZero() {
		return false
	}
	s.Ad, s.FBC, s.Phone, s.MatchExpiresAt = shared.ID{}, "", "", time.Time{}
	s.StoppedAt, s.StoppedBy = now, by
	return true
}

// ConversionKind is the event a conversion tells Meta.
type ConversionKind string

// The conversions (ADR 0043, phase 4).
const (
	// ConversionPurchase is Meta's "Purchase": the order was placed.
	ConversionPurchase ConversionKind = "purchase"
	// ConversionPayment is the custom event "Pagamento": the order's first
	// payment that counts was recorded within MeasurementWindow of placing.
	ConversionPayment ConversionKind = "payment"
)

// MetaName is the event's name at Meta.
func (k ConversionKind) MetaName() string {
	if k == ConversionPayment {
		return "Pagamento"
	}
	return "Purchase"
}

// Conversion is one event queued for Meta, a plain record made by
// NewPurchase or NewPayment and restored by the queue. It has no field for a
// document, a name, an address or the items: they can never be sent.
type Conversion struct {
	ID    shared.ID
	Order shared.OrderID
	Kind  ConversionKind
	At    time.Time
	// Value is the order's total, the frete included, at At.
	Value shared.Money
	// SourceURL, UserAgent and IP are a Purchase's only: the store page's
	// address and the placing request's client.
	SourceURL string
	UserAgent string
	IP        string
}

// EventID is Meta's deduplication key: the order's id and the event.
func (c Conversion) EventID() string { return c.Order.String() + ":" + string(c.Kind) }

// PurchaseSpec is what a Purchase is made of.
type PurchaseSpec struct {
	ID        shared.ID
	Source    AdSource
	Value     shared.Money
	SourceURL string
	UserAgent string
	IP        string
	At        time.Time
}

// NewPurchase is the Purchase of a store page order placed with consent. It
// reports false when there is nothing to send: no consent, a value that is
// not in reais, or no user agent (Meta requires one for a website event).
// The user agent is cut to MaxUserAgent and an IP that is not an address is
// left out.
func NewPurchase(s PurchaseSpec) (Conversion, bool) {
	ua := strings.TrimSpace(s.UserAgent)
	if !s.Source.Measured() || s.Value.Currency() != measuredCurrency || s.Value.IsNegative() || ua == "" || s.SourceURL == "" {
		return Conversion{}, false
	}
	return Conversion{
		ID: s.ID, Order: s.Source.Order, Kind: ConversionPurchase, At: s.At, Value: s.Value,
		SourceURL: s.SourceURL, UserAgent: cut(ua, MaxUserAgent), IP: cleanIP(s.IP),
	}, true
}

// NewPayment is the "Pagamento" of an order whose payment that counts was
// recorded at now. It reports false unless the order is still measured and
// now is within MeasurementWindow of its placing, and its value is in reais.
func NewPayment(id shared.ID, src AdSource, value shared.Money, now time.Time) (Conversion, bool) {
	if !src.Measured() || now.Sub(src.ConsentAt) > MeasurementWindow || value.Currency() != measuredCurrency || value.IsNegative() {
		return Conversion{}, false
	}
	return Conversion{ID: id, Order: src.Order, Kind: ConversionPayment, At: now, Value: value}, true
}

// NoteMeasurementStopped records "{Nome} parou a medição dos anúncios" in the
// order's history.
func (o *Order) NoteMeasurementStopped(by shared.UserID, now time.Time) {
	o.addHistory(HistoryEntry{Kind: HistoryMeasurementStopped, By: by, At: now})
}

func cut(s string, n int) string {
	if utf8.RuneCountInString(s) <= n {
		return s
	}
	return string([]rune(s)[:n])
}

func cleanIP(s string) string {
	addr, err := netip.ParseAddr(strings.TrimSpace(s))
	if err != nil {
		return ""
	}
	return addr.Unmap().WithZone("").String()
}
