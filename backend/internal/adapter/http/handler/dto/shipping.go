package dto

import (
	"bytes"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	apporder "github.com/bergsantana/encomendo/backend/internal/app/order"
	apppurchasing "github.com/bergsantana/encomendo/backend/internal/app/purchasing"
	appshared "github.com/bergsantana/encomendo/backend/internal/app/shared"
	appshipping "github.com/bergsantana/encomendo/backend/internal/app/shipping"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
	"github.com/bergsantana/encomendo/backend/internal/domain/shipping"
)

// The shipping DTOs mirror the contract's schemas of ADR 0038: the Envio
// settings, the Melhor Envio connection, quotes, shipments and labels. The
// account, the balance, a label's cost and a package are staff data (the
// owner's, for the first three); the client's own types are in
// store_responses.go and never take a field from here.

// --- requests ---

// TrackingRequest is the TrackingInput schema: a carrier and a code staff
// typed. Its errors name carrier, carrierName and trackingCode under the
// prefix of the request that carried it.
type TrackingRequest struct {
	Carrier      *string `json:"carrier"`
	CarrierName  string  `json:"carrierName"`
	TrackingCode *string `json:"trackingCode"`
}

// orderTracking returns the order context's input; the domain checks the
// carrier and the code and answers its pt-BR message.
func (r TrackingRequest) orderTracking(f *fields, prefix string) apporder.TrackingInput {
	return apporder.TrackingInput{
		Carrier: need(f, r.Carrier, prefix+".carrier"), CarrierName: r.CarrierName, Code: need(f, r.TrackingCode, prefix+".trackingCode"),
	}
}

// purchasingTracking returns the purchasing context's input.
func (r TrackingRequest) purchasingTracking(f *fields, prefix string) apppurchasing.TrackingInput {
	return apppurchasing.TrackingInput{
		Carrier: need(f, r.Carrier, prefix+".carrier"), CarrierName: r.CarrierName, Code: need(f, r.TrackingCode, prefix+".trackingCode"),
	}
}

// TrackingCodeRequest is POST /orders/{orderId}/shipments.
type TrackingCodeRequest struct {
	Tracking *TrackingRequest `json:"tracking"`
	Version  *int             `json:"version"`
}

// Input returns the use case's input for the order, or a ValidationError.
func (r TrackingCodeRequest) Input(id shared.OrderID) (apporder.TrackingCodeInput, error) {
	var f fields
	in := apporder.TrackingCodeInput{Order: id, Version: needVersion(&f, r.Version)}
	if r.Tracking == nil {
		f.add("tracking", msgRequired)
	} else {
		in.Tracking = r.Tracking.orderTracking(&f, "tracking")
	}
	return in, f.err()
}

// BuyLabelRequest is POST /orders/{orderId}/shipments/label. The CPF goes to
// Melhor Envio and nowhere else: it is never stored or logged, and the
// idempotency hash is made without it (BuyLabelHashBody).
type BuyLabelRequest struct {
	RecipientDocument string `json:"recipientDocument"`
	InvoiceKey        string `json:"invoiceKey"`
}

// Input returns the use case's input with the idempotency key.
func (r BuyLabelRequest) Input(id shared.OrderID, key appshared.IdempotencyKey) apporder.LabelInput {
	return apporder.LabelInput{Order: id, RecipientDocument: r.RecipientDocument, InvoiceKey: r.InvoiceKey, Idempotency: key}
}

// BuyLabelHashBody returns body as the idempotency hash must see it: the
// request with recipientDocument removed, so no CPF can be recovered from
// idempotency_keys.request_hash by trying CPFs (code design section 11, M2).
// A body that is not a JSON object is returned as it is: the decoder then
// refuses it.
func BuyLabelHashBody(body []byte) []byte {
	return HashBodyWithout(body, []string{"recipientDocument"})
}

// HashBodyWithout returns body as an idempotency hash must see it: without
// each key path of paths, such as ["contact", "document"], so no CPF or CNPJ
// can be recovered from idempotency_keys.request_hash by trying documents
// (ADR 0042). encoding/json matches keys without regard to case, so every
// spelling of a key on the path is the same field to the decoder and leaves
// the hash too. A path whose parent is not an object is left alone. body
// comes back unchanged when nothing was removed, and when it is not a JSON
// object: the decoder then refuses it.
func HashBodyWithout(body []byte, paths ...[]string) []byte {
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(body, &fields); err != nil || fields == nil {
		return body
	}
	removed := false
	for _, path := range paths {
		removed = dropPath(fields, path) || removed
	}
	if !removed {
		return body
	}
	out, err := json.Marshal(fields)
	if err != nil {
		return body
	}
	return out
}

// dropPath removes path from fields, matching each key without regard to
// case, and reports whether it removed anything.
func dropPath(fields map[string]json.RawMessage, path []string) bool {
	if len(path) == 0 {
		return false
	}
	removed := false
	for key, raw := range fields {
		if !strings.EqualFold(key, path[0]) {
			continue
		}
		if len(path) == 1 {
			delete(fields, key)
			removed = true
			continue
		}
		var inner map[string]json.RawMessage
		if json.Unmarshal(raw, &inner) != nil || inner == nil || !dropPath(inner, path[1:]) {
			continue
		}
		out, err := json.Marshal(inner)
		if err != nil {
			continue
		}
		fields[key] = out
		removed = true
	}
	return removed
}

// SupplierOrderTrackingRequest is PUT /supplier-orders/{id}/tracking.
type SupplierOrderTrackingRequest struct {
	Version  *int             `json:"version"`
	Tracking *TrackingRequest `json:"tracking"`
}

// Input returns the use case's input, or a ValidationError. A missing
// tracking removes the code.
func (r SupplierOrderTrackingRequest) Input(id shared.SupplierOrderID) (apppurchasing.SetTrackingInput, error) {
	var f fields
	in := apppurchasing.SetTrackingInput{ID: id, Version: needVersion(&f, r.Version)}
	if r.Tracking != nil {
		t := r.Tracking.purchasingTracking(&f, "tracking")
		in.Tracking = &t
	}
	return in, f.err()
}

// InTransitRequest is POST /supplier-orders/{id}/in-transit.
type InTransitRequest struct {
	Version  *int             `json:"version"`
	Tracking *TrackingRequest `json:"tracking"`
}

// Input returns the use case's input, or a ValidationError.
func (r InTransitRequest) Input(id shared.SupplierOrderID) (apppurchasing.InTransitInput, error) {
	var f fields
	in := apppurchasing.InTransitInput{ID: id, Version: needVersion(&f, r.Version)}
	if r.Tracking != nil {
		t := r.Tracking.purchasingTracking(&f, "tracking")
		in.Tracking = &t
	}
	return in, f.err()
}

// PackageRequest is the Package schema ("Peso e medidas"). A field left out
// is for the use case to refuse: "Preencha peso, altura, largura e
// comprimento, ou deixe todos em branco."
type PackageRequest struct {
	WeightGrams *int `json:"weightGrams"`
	HeightCm    *int `json:"heightCm"`
	WidthCm     *int `json:"widthCm"`
	LengthCm    *int `json:"lengthCm"`
}

func (r *PackageRequest) input() *shipping.PackageInput {
	if r == nil {
		return nil
	}
	return &shipping.PackageInput{WeightGrams: r.WeightGrams, HeightCm: r.HeightCm, WidthCm: r.WidthCm, LengthCm: r.LengthCm}
}

// OriginRequest is the ShippingOriginInput schema ("Endereço de envio").
type OriginRequest struct {
	Name       *string `json:"name"`
	Document   *string `json:"document"`
	Phone      *string `json:"phone"`
	Email      *string `json:"email"`
	PostalCode *string `json:"postalCode"`
	Street     *string `json:"street"`
	Number     *string `json:"number"`
	Complement string  `json:"complement"`
	District   *string `json:"district"`
	City       *string `json:"city"`
	State      *string `json:"state"`
}

func (r OriginRequest) input(f *fields) shipping.OriginInput {
	return shipping.OriginInput{
		Name: need(f, r.Name, "origin.name"), Document: need(f, r.Document, "origin.document"),
		Phone: need(f, r.Phone, "origin.phone"), Email: need(f, r.Email, "origin.email"),
		PostalCode: need(f, r.PostalCode, "origin.postalCode"), Street: need(f, r.Street, "origin.street"),
		Number: need(f, r.Number, "origin.number"), Complement: r.Complement, District: need(f, r.District, "origin.district"),
		City: need(f, r.City, "origin.city"), State: need(f, r.State, "origin.state"),
	}
}

// PostingFeeRequest is the PostingFeeInput schema: the "Remuneração por
// postagem" (ADR 0040).
type PostingFeeRequest struct {
	BasisPoints *int   `json:"basisPoints"`
	FixedCents  *int64 `json:"fixedCents"`
}

func (r *PostingFeeRequest) input(f *fields) shipping.PostingFeeInput {
	if r == nil {
		f.add("postingFee", msgRequired)
		return shipping.PostingFeeInput{}
	}
	return shipping.PostingFeeInput{
		BasisPoints: need(f, r.BasisPoints, "postingFee.basisPoints"), FixedCents: need(f, r.FixedCents, "postingFee.fixedCents"),
	}
}

// SavePostingFeeRequest is PUT /shipping/posting-fee: the fee, zero for
// none, and the settings' version.
type SavePostingFeeRequest struct {
	PostingFee *PostingFeeRequest `json:"postingFee"`
	Version    *int               `json:"version"`
}

// Input returns the use case's input, or a ValidationError.
func (r SavePostingFeeRequest) Input() (appshipping.SavePostingFeeInput, error) {
	var f fields
	in := appshipping.SavePostingFeeInput{PostingFee: r.PostingFee.input(&f), Version: needVersion(&f, r.Version)}
	return in, f.err()
}

// SaveShippingSettingsRequest is PUT /shipping/settings. The origin is
// required but may be null, which clears it.
type SaveShippingSettingsRequest struct {
	Origin       Optional[json.RawMessage] `json:"origin"`
	DeclareValue *bool                     `json:"declareValue"`
	Version      *int                      `json:"version"`
}

// Input returns the use case's input, or a ValidationError.
func (r SaveShippingSettingsRequest) Input() (appshipping.SaveSettingsInput, error) {
	var f fields
	in := appshipping.SaveSettingsInput{DeclareValue: need(&f, r.DeclareValue, "declareValue"), Version: needVersion(&f, r.Version)}
	needKey(&f, r.Origin, "origin")
	if r.Origin.Set && !r.Origin.Null {
		var req OriginRequest
		dec := json.NewDecoder(bytes.NewReader(r.Origin.Value))
		dec.DisallowUnknownFields()
		if err := dec.Decode(&req); err != nil {
			f.add("origin", "Use o endereço de envio completo, ou null para apagá-lo.")
		} else {
			o := req.input(&f)
			in.Origin = &o
		}
	}
	return in, f.err()
}

// CepRangeRequest is the CepRange schema.
type CepRangeRequest struct {
	From *string `json:"from"`
	To   *string `json:"to"`
}

// ShippingRuleRequest is the ShippingRuleInput schema.
type ShippingRuleRequest struct {
	ID             *string           `json:"id"`
	Label          *string           `json:"label"`
	Region         *string           `json:"region"`
	States         []string          `json:"states"`
	CepRanges      []CepRangeRequest `json:"cepRanges"`
	PriceCents     *int64            `json:"priceCents"`
	Days           *int              `json:"days"`
	FreeAboveCents *int64            `json:"freeAboveCents"`
}

func (r ShippingRuleRequest) input(f *fields, at string) shipping.RuleInput {
	in := shipping.RuleInput{
		Label: need(f, r.Label, at+".label"), Region: shipping.RegionKind(need(f, r.Region, at+".region")),
		States: r.States, PriceCents: need(f, r.PriceCents, at+".priceCents"), Days: need(f, r.Days, at+".days"),
		FreeAbove: r.FreeAboveCents,
	}
	if r.ID != nil {
		in.ID = parseID[shared.ShippingRuleID](f, *r.ID, at+".id")
	}
	for j, c := range r.CepRanges {
		in.CEPRanges = append(in.CEPRanges, shipping.CEPRange{
			From: need(f, c.From, fmt.Sprintf("%s.cepRanges[%d].from", at, j)), To: need(f, c.To, fmt.Sprintf("%s.cepRanges[%d].to", at, j)),
		})
	}
	return in
}

// SaveShippingRulesRequest is PUT /shipping/rules.
type SaveShippingRulesRequest struct {
	Rules   []ShippingRuleRequest `json:"rules"`
	Version *int                  `json:"version"`
}

// Input returns the use case's input, or a ValidationError.
func (r SaveShippingRulesRequest) Input() (appshipping.SaveRulesInput, error) {
	var f fields
	in := appshipping.SaveRulesInput{Version: needVersion(&f, r.Version)}
	for i, rule := range needList(&f, r.Rules, "rules") {
		in.Rules = append(in.Rules, rule.input(&f, fmt.Sprintf("rules[%d]", i)))
	}
	return in, f.err()
}

// OrderShippingQuoteRequest is POST /orders/shipping-quote. The UF the
// contract lets the client send is read and ignored: a rule matches on the
// CEP's own UF (code design section 11, H1).
type OrderShippingQuoteRequest struct {
	Lines   []LineRequest `json:"lines"`
	CEP     *string       `json:"cep"`
	State   *string       `json:"state"`
	OrderID *string       `json:"orderId"`
}

// Input returns the use case's input, or a ValidationError.
func (r OrderShippingQuoteRequest) Input() (apporder.ShippingQuoteInput, error) {
	var f fields
	in := apporder.ShippingQuoteInput{Lines: linesInput(&f, r.Lines), PostalCode: need(&f, r.CEP, "cep")}
	if r.OrderID != nil {
		in.Order = parseID[shared.OrderID](&f, *r.OrderID, "orderId")
	}
	return in, f.err()
}

// StoreShippingQuoteRequest is POST /store/shipping/quote.
type StoreShippingQuoteRequest struct {
	Lines []LineRequest `json:"lines"`
	CEP   *string       `json:"cep"`
}

// Input returns the use case's input, or a ValidationError.
func (r StoreShippingQuoteRequest) Input() (apporder.StoreShippingInput, error) {
	var f fields
	in := apporder.StoreShippingInput{Lines: linesInput(&f, r.Lines), PostalCode: need(&f, r.CEP, "cep")}
	return in, f.err()
}

// StoreShippingPickRequest is the StoreShippingPick schema of a store quote.
type StoreShippingPickRequest struct {
	CEP      *string `json:"cep"`
	OptionID *string `json:"optionId"`
}

func (r *StoreShippingPickRequest) input(f *fields) *apporder.StoreShippingPick {
	if r == nil {
		return nil
	}
	return &apporder.StoreShippingPick{
		PostalCode: need(f, r.CEP, "shipping.cep"), Option: shipping.OptionID(need(f, r.OptionID, "shipping.optionId")),
	}
}

// --- responses ---

// TrackingRef is the TrackingRef schema: a carrier and its code, with the
// carrier's page.
type TrackingRef struct {
	Carrier      shipping.Carrier `json:"carrier"`
	CarrierName  string           `json:"carrierName"`
	TrackingCode string           `json:"trackingCode"`
	Site         string           `json:"site,omitempty"`
	SiteHasCode  bool             `json:"siteHasCode,omitempty"`
}

// newTrackingRef maps a code with its page; nil for no code yet (a label the
// carrier has not posted).
func newTrackingRef(carrier shipping.Carrier, name, code, site string, withCode bool) *TrackingRef {
	if carrier == "" || code == "" {
		return nil
	}
	return &TrackingRef{Carrier: carrier, CarrierName: name, TrackingCode: code, Site: site, SiteHasCode: withCode}
}

// ShipmentEvent is the ShipmentEvent schema.
type ShipmentEvent struct {
	Kind shipping.EventKind `json:"kind"`
	At   time.Time          `json:"at"`
}

// Shipment is the Shipment schema: one package, as staff see it. LabelCost
// is the owner's: the use cases leave it nil for every other role.
type Shipment struct {
	ID          shared.ShipmentID      `json:"id"`
	Kind        shipping.ShipmentKind  `json:"kind"`
	State       shipping.ShipmentState `json:"state"`
	Carrier     shipping.Carrier       `json:"carrier"`
	CarrierName string                 `json:"carrierName"`
	ServiceName string                 `json:"serviceName,omitempty"`
	Tracking    *TrackingRef           `json:"tracking,omitempty"`
	Volume      int                    `json:"volume,omitempty"`
	LabelCost   *shared.Money          `json:"labelCost,omitempty"`
	Events      []ShipmentEvent        `json:"events"`
	PostedAt    *time.Time             `json:"postedAt,omitempty"`
	DeliveredAt *time.Time             `json:"deliveredAt,omitempty"`
	CreatedAt   time.Time              `json:"createdAt"`
	CreatedBy   *Actor                 `json:"createdBy,omitempty"`
}

func timeOrNil(t time.Time) *time.Time {
	if t.IsZero() {
		return nil
	}
	u := t.UTC()
	return &u
}

// newShipment maps a stored shipment. A cancelled label's event is staff-only
// in the domain and outside the contract's list, so only the kinds a client
// may see are written. names gives the staff member's name, or none.
func newShipment(rec shipping.ShipmentRecord, cost *shared.Money, site string, withCode bool, events []shipping.TrackingEvent, names map[shared.UserID]string) Shipment {
	out := Shipment{
		ID: rec.ID, Kind: rec.Kind, State: rec.State, Carrier: rec.Ref.Carrier(), CarrierName: rec.Ref.CarrierName(),
		ServiceName: rec.ServiceName, Tracking: newTrackingRef(rec.Ref.Carrier(), rec.Ref.CarrierName(), rec.Ref.Code(), site, withCode),
		LabelCost: cost, Events: make([]ShipmentEvent, 0, len(events)), PostedAt: timeOrNil(rec.PostedAt),
		DeliveredAt: timeOrNil(rec.DeliveredAt), CreatedAt: rec.CreatedAt.UTC(),
	}
	if rec.Kind == shipping.ShipmentLabel {
		out.Volume = rec.Volume
	}
	for _, e := range events {
		if e.Kind.ForClient() {
			out.Events = append(out.Events, ShipmentEvent{Kind: e.Kind, At: e.At.UTC()})
		}
	}
	if name, ok := names[rec.CreatedBy]; ok && !rec.CreatedBy.IsZero() {
		out.CreatedBy = &Actor{ID: rec.CreatedBy, Name: name}
	}
	return out
}

// NewShipment maps a shipping context's shipment (cancelLabel).
func NewShipment(v appshipping.ShipmentView, names map[shared.UserID]string) Shipment {
	return newShipment(v.Record, v.LabelCost, v.Site, v.SiteWithCode, v.Events, names)
}

// NewOrderShipment maps the order context's shipment (a typed code or a
// label purchase), whose events are on the record.
func NewOrderShipment(v apporder.ShipmentView, names map[shared.UserID]string) Shipment {
	return newShipment(v.Record, v.Record.LabelCost, v.Site, v.SiteWithCode, v.Record.Events, names)
}

// OrderShipments is the OrderShipments schema. LabelCostTotal, PostingFee
// and FreightEarned are the Dono's: the use case fills them for the owner
// only (rule 7, ADR 0040).
type OrderShipments struct {
	Shipments          []Shipment    `json:"shipments"`
	Connection         string        `json:"connection"`
	MelhorEnvioEnabled bool          `json:"melhorEnvioEnabled"`
	LabelCostTotal     *shared.Money `json:"labelCostTotal,omitempty"`
	PostingFee         *shared.Money `json:"postingFee,omitempty"`
	FreightEarned      *shared.Money `json:"freightEarned,omitempty"`
}

// NewOrderShipments maps the order's shipments. A draft purchase that never
// reached Melhor Envio is not answered.
func NewOrderShipments(v appshipping.OrderShipmentsView, names map[shared.UserID]string) OrderShipments {
	out := OrderShipments{
		Shipments: make([]Shipment, 0, len(v.Shipments)), Connection: v.Connection.State,
		MelhorEnvioEnabled: v.Connection.Enabled, LabelCostTotal: v.LabelCostTotal,
		PostingFee: v.PostingFee, FreightEarned: v.FreightEarned,
	}
	for _, s := range v.Shipments {
		if s.Record.State != shipping.StateDraft {
			out.Shipments = append(out.Shipments, NewShipment(s, names))
		}
	}
	return out
}

// TrackingCodeAdded is the TrackingCodeAdded schema.
type TrackingCodeAdded struct {
	Order       Order    `json:"order"`
	Shipment    Shipment `json:"shipment"`
	WhatsAppURL string   `json:"whatsappUrl,omitempty"`
}

// NewTrackingCodeAdded maps a typed code.
func NewTrackingCodeAdded(v apporder.TrackingCodeView, sees bool, names map[shared.UserID]string) TrackingCodeAdded {
	return TrackingCodeAdded{Order: NewOrder(v.Order, sees), Shipment: NewOrderShipment(v.Shipment, names), WhatsAppURL: v.WhatsAppURL}
}

// LabelPurchase is the LabelPurchase schema.
type LabelPurchase struct {
	Shipments      []Shipment    `json:"shipments"`
	LabelCostTotal *shared.Money `json:"labelCostTotal,omitempty"`
}

// NewLabelPurchase maps a purchase: the cost is the owner's only.
func NewLabelPurchase(v apporder.LabelView, names map[shared.UserID]string) LabelPurchase {
	out := LabelPurchase{Shipments: make([]Shipment, 0, len(v.Shipments)), LabelCostTotal: v.LabelCostTotal}
	for _, s := range v.Shipments {
		out.Shipments = append(out.Shipments, NewOrderShipment(s, names))
	}
	return out
}

// LabelPrint is the LabelPrint schema.
type LabelPrint struct {
	URL string `json:"url"`
}

// ShipmentMessage is the ShipmentMessage schema.
type ShipmentMessage struct {
	WhatsAppURL string `json:"whatsappUrl"`
}

// MelhorEnvioAuthorization is the MelhorEnvioAuthorization schema.
type MelhorEnvioAuthorization struct {
	AuthorizeURL string `json:"authorizeUrl"`
}

// ShippingOrigin is the ShippingOrigin schema: the Dono's.
type ShippingOrigin struct {
	Name       string `json:"name"`
	Document   string `json:"document"`
	Phone      string `json:"phone"`
	Email      string `json:"email"`
	PostalCode string `json:"postalCode"`
	Street     string `json:"street"`
	Number     string `json:"number"`
	Complement string `json:"complement,omitempty"`
	District   string `json:"district"`
	City       string `json:"city"`
	State      string `json:"state"`
}

// CepRange is the CepRange schema.
type CepRange struct {
	From string `json:"from"`
	To   string `json:"to"`
}

// ShippingRule is the ShippingRule schema.
type ShippingRule struct {
	ID        shared.ShippingRuleID `json:"id"`
	Label     string                `json:"label"`
	Region    shipping.RegionKind   `json:"region"`
	States    []string              `json:"states"`
	CepRanges []CepRange            `json:"cepRanges"`
	Price     shared.Money          `json:"price"`
	Days      int                   `json:"days"`
	FreeAbove *shared.Money         `json:"freeAbove,omitempty"`
}

// PostingFee is the PostingFee schema: the "Remuneração por postagem".
type PostingFee struct {
	BasisPoints int          `json:"basisPoints"`
	Fixed       shared.Money `json:"fixed"`
}

func newPostingFee(f shipping.PostingFee) PostingFee {
	return PostingFee{BasisPoints: f.BasisPoints(), Fixed: f.Fixed()}
}

// ShippingPostingFee is the ShippingPostingFee schema: the fee form, with
// the settings' version and nothing else of them.
type ShippingPostingFee struct {
	PostingFee PostingFee `json:"postingFee"`
	Version    int        `json:"version"`
}

// NewShippingPostingFee maps the fee form.
func NewShippingPostingFee(v appshipping.PostingFeeView) ShippingPostingFee {
	return ShippingPostingFee{PostingFee: newPostingFee(v.PostingFee), Version: v.Version}
}

// ShippingSettings is the ShippingSettings schema.
type ShippingSettings struct {
	Origin             *ShippingOrigin  `json:"origin"`
	DeclareValue       bool             `json:"declareValue"`
	PostingFee         PostingFee       `json:"postingFee"`
	Rules              []ShippingRule   `json:"rules"`
	Version            int              `json:"version"`
	MelhorEnvioEnabled bool             `json:"melhorEnvioEnabled"`
	Connection         ShippingStateRef `json:"connection"`
}

// ShippingStateRef is the connection object of ShippingSettings.
type ShippingStateRef struct {
	State string `json:"state"`
}

// NewShippingSettings maps Configurações › Envio.
func NewShippingSettings(v appshipping.SettingsView) ShippingSettings {
	out := ShippingSettings{
		DeclareValue: v.DeclareValue, Rules: make([]ShippingRule, 0, len(v.Rules)), Version: v.Version,
		PostingFee:         newPostingFee(v.PostingFee),
		MelhorEnvioEnabled: v.Connection.Enabled, Connection: ShippingStateRef{State: v.Connection.State},
	}
	if o := v.Origin; o != nil {
		out.Origin = &ShippingOrigin{
			Name: o.Name, Document: o.Document, Phone: o.Phone, Email: o.Email, PostalCode: o.PostalCode, Street: o.Street,
			Number: o.Number, Complement: o.Complement, District: o.District, City: o.City, State: o.State,
		}
	}
	for _, r := range v.Rules {
		rule := ShippingRule{
			ID: r.ID(), Label: r.Label(), Region: r.Region(), States: r.States(), CepRanges: make([]CepRange, 0), Price: r.Price(), Days: r.Days(),
		}
		if rule.States == nil {
			rule.States = []string{}
		}
		for _, c := range r.CEPRanges() {
			rule.CepRanges = append(rule.CepRanges, CepRange{From: c.From, To: c.To})
		}
		if m, ok := r.FreeAbove(); ok {
			rule.FreeAbove = &m
		}
		out.Rules = append(out.Rules, rule)
	}
	return out
}

// ShippingConnection is the ShippingConnection schema: the Dono's. It never
// carries a token.
type ShippingConnection struct {
	State         string               `json:"state"`
	AccountName   string               `json:"accountName,omitempty"`
	AccountEmail  string               `json:"accountEmail,omitempty"`
	ConnectedBy   *Actor               `json:"connectedBy,omitempty"`
	ConnectedAt   *time.Time           `json:"connectedAt,omitempty"`
	AccessExpires *time.Time           `json:"accessExpiresAt,omitempty"`
	Balance       *Owned[shared.Money] `json:"balance,omitempty"`
}

// NewShippingConnection maps the account. Without a connection only the state
// is written.
func NewShippingConnection(v appshipping.ConnectionView, names map[shared.UserID]string) ShippingConnection {
	out := ShippingConnection{State: v.Summary.State}
	if v.Summary.State == appshipping.StateNone {
		return out
	}
	out.AccountName, out.AccountEmail = v.AccountName, v.AccountEmail
	out.ConnectedAt, out.AccessExpires = timeOrNil(v.ConnectedAt), timeOrNil(v.AccessExpires)
	if name, ok := names[v.ConnectedBy]; ok && !v.ConnectedBy.IsZero() {
		out.ConnectedBy = &Actor{ID: v.ConnectedBy, Name: name}
	}
	if v.Summary.State == appshipping.StateConnected {
		out.Balance = Own(v.Balance)
	}
	return out
}

// ShippingOption is the ShippingOption schema, as staff see it.
type ShippingOption struct {
	ID                     shipping.OptionID `json:"id"`
	Source                 shipping.Source   `json:"source"`
	Carrier                shipping.Carrier  `json:"carrier,omitempty"`
	CarrierName            string            `json:"carrierName,omitempty"`
	ServiceName            string            `json:"serviceName"`
	Price                  shared.Money      `json:"price"`
	Days                   int               `json:"days"`
	Free                   bool              `json:"free"`
	NeedsRecipientDocument bool              `json:"needsRecipientDocument,omitempty"`
}

// ShippingQuote is the ShippingQuote schema.
type ShippingQuote struct {
	Options     []ShippingOption       `json:"options"`
	MelhorEnvio shipping.ProviderState `json:"melhorEnvio"`
	Missing     []string               `json:"missing,omitempty"`
	HasTable    bool                   `json:"hasTable"`
}

// NewShippingQuote maps the frete calculator.
func NewShippingQuote(v apporder.ShippingQuoteView) ShippingQuote {
	out := ShippingQuote{Options: make([]ShippingOption, 0, len(v.Options)), MelhorEnvio: v.Provider, Missing: v.Missing, HasTable: v.HasTable}
	for _, o := range v.Options {
		out.Options = append(out.Options, ShippingOption{
			ID: o.ID, Source: o.Source, Carrier: o.Carrier, CarrierName: o.CarrierName, ServiceName: o.ServiceName,
			Price: o.Price, Days: o.Days, Free: o.Free, NeedsRecipientDocument: o.NeedsRecipientDocument,
		})
	}
	return out
}

// OrderShippingChoice is the OrderShippingChoice schema: what the order took.
type OrderShippingChoice struct {
	Source                 shipping.Source  `json:"source"`
	Carrier                shipping.Carrier `json:"carrier,omitempty"`
	CarrierName            string           `json:"carrierName,omitempty"`
	ServiceName            string           `json:"serviceName"`
	Price                  shared.Money     `json:"price"`
	Days                   int              `json:"days"`
	PostalCode             string           `json:"postalCode"`
	QuotedAt               time.Time        `json:"quotedAt"`
	Stale                  bool             `json:"stale"`
	NeedsRecipientDocument bool             `json:"needsRecipientDocument,omitempty"`
}

func newOrderShippingChoice(c *apporder.ShippingChoiceView) *OrderShippingChoice {
	if c == nil {
		return nil
	}
	return &OrderShippingChoice{
		Source: c.Source, Carrier: c.Carrier, CarrierName: c.CarrierName, ServiceName: c.ServiceName, Price: c.Price, Days: c.Days,
		PostalCode: c.PostalCode, QuotedAt: c.QuotedAt.UTC(), Stale: c.Stale, NeedsRecipientDocument: c.NeedsRecipientDocument,
	}
}

// NewShippingQuoteChanged is the extra a 409 shipping_quote_changed carries:
// the options as they are now.
func NewShippingQuoteChanged(e *apporder.ShippingQuoteChangedError) ShippingQuote {
	return NewShippingQuote(e.Quote)
}

// StoreShippingOption is the StoreShippingOption schema, in the client's
// words: a name, a price and a time, never a carrier id or a cost.
type StoreShippingOption struct {
	ID    shipping.OptionID `json:"id"`
	Name  string            `json:"name"`
	Price shared.Money      `json:"price"`
	Days  int               `json:"days"`
	Free  bool              `json:"free"`
}

// StoreShippingQuote is the StoreShippingQuote schema. It never says why
// Melhor Envio gave nothing, and carries no package, account or cost.
type StoreShippingQuote struct {
	Options       []StoreShippingOption `json:"options"`
	CarrierFailed bool                  `json:"carrierFailed"`
	ToAgree       bool                  `json:"toAgree"`
}

// NewStoreShippingQuote maps the store page's frete calculator.
func NewStoreShippingQuote(v apporder.StoreShippingView) StoreShippingQuote {
	out := StoreShippingQuote{Options: make([]StoreShippingOption, 0, len(v.Options)), CarrierFailed: v.CarrierFailed, ToAgree: v.ToAgree}
	for _, o := range v.Options {
		out.Options = append(out.Options, StoreShippingOption{ID: o.ID, Name: o.Name, Price: o.Price, Days: o.Days, Free: o.Free})
	}
	return out
}

// StoreShippingChoice is the StoreShippingChoice schema: the frete the client
// chose, in the client's words.
type StoreShippingChoice struct {
	Name string `json:"name"`
	Days int    `json:"days"`
}

func newStoreShippingChoice(c *apporder.StoreShippingChoice) *StoreShippingChoice {
	if c == nil {
		return nil
	}
	return &StoreShippingChoice{Name: c.Name, Days: c.Days}
}

// moneyOrNil is m, or nil when it holds no currency, so the key is left out.
func moneyOrNil(m shared.Money) *shared.Money {
	if m.Currency() == "" {
		return nil
	}
	return &m
}

// ClientShipment is the ClientShipment schema: a package as its client sees
// it. It has no field for a label's cost, an id of Melhor Envio, a
// supplier's code or the store's document (rule 7).
type ClientShipment struct {
	Carrier     shipping.Carrier             `json:"carrier,omitempty"`
	CarrierName string                       `json:"carrierName"`
	ServiceName string                       `json:"serviceName,omitempty"`
	Tracking    *TrackingRef                 `json:"tracking,omitempty"`
	State       apporder.ClientShipmentState `json:"state"`
	Events      []ShipmentEvent              `json:"events"`
}

func newClientShipments(in []apporder.ClientShipmentView) []ClientShipment {
	out := make([]ClientShipment, 0, len(in))
	for _, s := range in {
		c := ClientShipment{
			Carrier: s.Carrier, CarrierName: s.CarrierName, ServiceName: s.ServiceName, State: s.State,
			Tracking: newTrackingRef(s.Carrier, s.CarrierName, s.Code, s.Site, s.SiteWithCode), Events: make([]ShipmentEvent, 0, len(s.Events)),
		}
		for _, e := range s.Events {
			c.Events = append(c.Events, ShipmentEvent{Kind: e.Kind, At: e.At.UTC()})
		}
		out = append(out, c)
	}
	return out
}

// Package is the Package schema ("Peso e medidas"): staff data, never in a
// client's answer.
type Package struct {
	WeightGrams int `json:"weightGrams"`
	HeightCm    int `json:"heightCm"`
	WidthCm     int `json:"widthCm"`
	LengthCm    int `json:"lengthCm"`
}

func newPackage(p *shipping.Package) *Package {
	if p == nil {
		return nil
	}
	return &Package{WeightGrams: p.WeightGrams(), HeightCm: p.HeightCm(), WidthCm: p.WidthCm(), LengthCm: p.LengthCm()}
}

// newSupplierTracking maps the code a supplier gave, nil for none.
func newSupplierTracking(t *apppurchasing.TrackingView) *TrackingRef {
	if t == nil {
		return nil
	}
	return newTrackingRef(t.Carrier, t.CarrierName, t.Code, t.Site, t.SiteWithCode)
}
