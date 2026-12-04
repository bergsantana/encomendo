package models

import (
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"strings"
	"time"

	"gorm.io/gorm"

	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
	"github.com/bergsantana/encomendo/backend/internal/domain/shipping"
)

// ShippingSettings maps shipping_settings (0030): the origin, "Declarar o
// valor dos produtos" and (0031) the "Remuneração por postagem". The origin
// columns are all null or all set, the complement apart. created_at and
// updated_at take their database defaults.
type ShippingSettings struct {
	TenantID           string  `gorm:"column:tenant_id"`
	OriginName         *string `gorm:"column:origin_name"`
	OriginDocumentKind *string `gorm:"column:origin_document_kind"`
	OriginDocument     *string `gorm:"column:origin_document"`
	OriginPhone        *string `gorm:"column:origin_phone"`
	OriginEmail        *string `gorm:"column:origin_email"`
	OriginPostalCode   *string `gorm:"column:origin_postal_code"`
	OriginStreet       *string `gorm:"column:origin_street"`
	OriginNumber       *string `gorm:"column:origin_number"`
	OriginComplement   *string `gorm:"column:origin_complement"`
	OriginDistrict     *string `gorm:"column:origin_district"`
	OriginCity         *string `gorm:"column:origin_city"`
	OriginState        *string `gorm:"column:origin_state"`
	DeclareValue       bool    `gorm:"column:declare_value"`
	PostingFeeBP       int     `gorm:"column:posting_fee_basis_points"`
	PostingFeeFixed    int64   `gorm:"column:posting_fee_fixed_cents"`
	Version            int     `gorm:"column:version"`
}

// TableName returns shipping_settings.
func (ShippingSettings) TableName() string { return "shipping_settings" }

// ShippingSettingsFromRecord returns the row of the settings with the given
// stored version.
func ShippingSettingsFromRecord(r shipping.SettingsRecord, version int) ShippingSettings {
	fee := r.PostingFee.Input()
	m := ShippingSettings{
		TenantID: r.Tenant.String(), DeclareValue: r.DeclareValue, Version: version,
		PostingFeeBP: fee.BasisPoints, PostingFeeFixed: fee.FixedCents,
	}
	if o := r.Origin; o != nil {
		kind := string(o.DocumentKind)
		m.OriginName, m.OriginDocumentKind, m.OriginDocument = &o.Name, &kind, &o.Document
		m.OriginPhone, m.OriginEmail, m.OriginPostalCode = &o.Phone, &o.Email, &o.PostalCode
		m.OriginStreet, m.OriginNumber, m.OriginComplement = &o.Street, &o.Number, optString(o.Complement)
		m.OriginDistrict, m.OriginCity, m.OriginState = &o.District, &o.City, &o.State
	}
	return m
}

// OriginColumns returns the sender's columns and "Declarar o valor dos
// produtos", as an update or an insert writes them.
func (m ShippingSettings) OriginColumns() map[string]any {
	return map[string]any{
		"origin_name": nilable(m.OriginName), "origin_document_kind": nilable(m.OriginDocumentKind),
		"origin_document": nilable(m.OriginDocument), "origin_phone": nilable(m.OriginPhone),
		"origin_email": nilable(m.OriginEmail), "origin_postal_code": nilable(m.OriginPostalCode),
		"origin_street": nilable(m.OriginStreet), "origin_number": nilable(m.OriginNumber),
		"origin_complement": nilable(m.OriginComplement), "origin_district": nilable(m.OriginDistrict),
		"origin_city": nilable(m.OriginCity), "origin_state": nilable(m.OriginState),
		"declare_value": m.DeclareValue,
	}
}

// FeeColumns returns the "Remuneração por postagem" columns (0031).
func (m ShippingSettings) FeeColumns() map[string]any {
	return map[string]any{"posting_fee_basis_points": m.PostingFeeBP, "posting_fee_fixed_cents": m.PostingFeeFixed}
}

// Columns returns every column of shipping_settings a save writes besides
// the tenant, the version and the times: the ones 0030 and 0031 grant.
func (m ShippingSettings) Columns() map[string]any {
	cols := m.OriginColumns()
	maps.Copy(cols, m.FeeColumns())
	return cols
}

// ToRecord returns the stored settings without their rules.
func (m ShippingSettings) ToRecord() (shipping.SettingsRecord, error) {
	tenant, err := parseID[shared.TenantID](m.TenantID)
	if err != nil {
		return shipping.SettingsRecord{}, err
	}
	fee, err := shipping.NewPostingFee(shipping.PostingFeeInput{BasisPoints: m.PostingFeeBP, FixedCents: m.PostingFeeFixed})
	if err != nil {
		return shipping.SettingsRecord{}, fmt.Errorf("settings of store %s posting fee: %w", m.TenantID, err)
	}
	r := shipping.SettingsRecord{Tenant: tenant, DeclareValue: m.DeclareValue, PostingFee: fee, Version: m.Version}
	if m.OriginName == nil {
		return r, nil
	}
	if m.OriginDocumentKind == nil || m.OriginDocument == nil || m.OriginPhone == nil || m.OriginEmail == nil ||
		m.OriginPostalCode == nil || m.OriginStreet == nil || m.OriginNumber == nil || m.OriginDistrict == nil ||
		m.OriginCity == nil || m.OriginState == nil {
		return r, fmt.Errorf("settings of store %s have part of an origin", m.TenantID)
	}
	o := shipping.Origin{
		Name: *m.OriginName, Document: *m.OriginDocument, DocumentKind: shipping.DocumentKind(*m.OriginDocumentKind),
		Phone: *m.OriginPhone, Email: *m.OriginEmail, PostalCode: *m.OriginPostalCode, Street: *m.OriginStreet,
		Number: *m.OriginNumber, District: *m.OriginDistrict, City: *m.OriginCity, State: *m.OriginState,
	}
	if m.OriginComplement != nil {
		o.Complement = *m.OriginComplement
	}
	r.Origin = &o
	return r, nil
}

// ShippingRuleColumns reads a shipping_rules row into ShippingRule: the UFs
// as comma separated text and the ranges as jsonb text, so no array type
// crosses the driver.
const ShippingRuleColumns = "id, position, label, region, array_to_string(states, ',') AS states, cep_ranges, price_cents, days, free_above_cents"

// ShippingRule maps shipping_rules (0030), one row of the Tabela de frete.
type ShippingRule struct {
	TenantID       string `gorm:"column:tenant_id"`
	ID             string `gorm:"column:id"`
	Position       int    `gorm:"column:position"`
	Label          string `gorm:"column:label"`
	Region         string `gorm:"column:region"`
	States         string `gorm:"column:states"`
	CEPRanges      []byte `gorm:"column:cep_ranges"`
	PriceCents     int64  `gorm:"column:price_cents"`
	Days           int    `gorm:"column:days"`
	FreeAboveCents *int64 `gorm:"column:free_above_cents"`
}

type storedRange struct {
	From string `json:"from"`
	To   string `json:"to"`
}

// ShippingRuleFromInput returns the row of rule number position.
func ShippingRuleFromInput(tenant shared.TenantID, position int, in shipping.RuleInput) (ShippingRule, error) {
	ranges := make([]storedRange, len(in.CEPRanges))
	for i, r := range in.CEPRanges {
		ranges[i] = storedRange{From: r.From, To: r.To}
	}
	raw, err := json.Marshal(ranges)
	if err != nil {
		return ShippingRule{}, fmt.Errorf("encode the CEP ranges: %w", err)
	}
	return ShippingRule{
		TenantID: tenant.String(), ID: in.ID.String(), Position: position, Label: in.Label, Region: string(in.Region),
		States: strings.Join(in.States, ","), CEPRanges: raw, PriceCents: in.PriceCents, Days: in.Days, FreeAboveCents: in.FreeAbove,
	}, nil
}

// ToInput returns the stored rule as the domain restores it.
func (m ShippingRule) ToInput() (shipping.RuleInput, error) {
	id, err := parseID[shared.ShippingRuleID](m.ID)
	if err != nil {
		return shipping.RuleInput{}, err
	}
	in := shipping.RuleInput{
		ID: id, Label: m.Label, Region: shipping.RegionKind(m.Region), PriceCents: m.PriceCents, Days: m.Days, FreeAbove: m.FreeAboveCents,
	}
	if m.States != "" {
		in.States = strings.Split(m.States, ",")
	}
	var ranges []storedRange
	if err := json.Unmarshal(m.CEPRanges, &ranges); err != nil {
		return in, fmt.Errorf("rule %s has bad CEP ranges: %w", m.ID, err)
	}
	for _, r := range ranges {
		in.CEPRanges = append(in.CEPRanges, shipping.CEPRange{From: r.From, To: r.To})
	}
	return in, nil
}

// ShippingConnection maps shipping_connections (0030): the store's Melhor
// Envio link with both tokens as ciphertext. provider takes its default, the
// only value there is.
type ShippingConnection struct {
	TenantID               string     `gorm:"column:tenant_id"`
	State                  string     `gorm:"column:state"`
	AccessTokenCiphertext  []byte     `gorm:"column:access_token_ciphertext"`
	RefreshTokenCiphertext []byte     `gorm:"column:refresh_token_ciphertext"`
	TokenKeyID             string     `gorm:"column:token_key_id"`
	AccessExpiresAt        time.Time  `gorm:"column:access_expires_at"`
	RefreshExpiresAt       time.Time  `gorm:"column:refresh_expires_at"`
	AccountName            *string    `gorm:"column:account_name"`
	AccountEmail           *string    `gorm:"column:account_email"`
	ConnectedBy            string     `gorm:"column:connected_by"`
	ConnectedAt            time.Time  `gorm:"column:connected_at"`
	RefreshedAt            *time.Time `gorm:"column:refreshed_at"`
	Version                int        `gorm:"column:version"`
}

// TableName returns shipping_connections.
func (ShippingConnection) TableName() string { return "shipping_connections" }

// ErrSplitKeys means a connection's two tokens are sealed under different
// keys, which the table's single token_key_id cannot hold.
var ErrSplitKeys = errors.New("models: the access and refresh tokens must be sealed under one key")

// ShippingConnectionFromRecord returns the row of the link. The table keeps
// one key id for both tokens, so a record whose tokens differ is refused.
func ShippingConnectionFromRecord(r shipping.ConnectionRecord) (ShippingConnection, error) {
	if r.Access.KeyID != r.Refresh.KeyID {
		return ShippingConnection{}, ErrSplitKeys
	}
	return ShippingConnection{
		TenantID: r.Tenant.String(), State: string(r.State), AccessTokenCiphertext: r.Access.Ciphertext,
		RefreshTokenCiphertext: r.Refresh.Ciphertext, TokenKeyID: r.Access.KeyID,
		AccessExpiresAt: r.AccessExpires.UTC(), RefreshExpiresAt: r.RefreshExpires.UTC(),
		AccountName: optString(r.AccountName), AccountEmail: optString(r.AccountEmail), ConnectedBy: r.ConnectedBy.String(),
		ConnectedAt: r.ConnectedAt.UTC(), RefreshedAt: timeOrNil(r.RefreshedAt), Version: r.Version,
	}, nil
}

// Update returns every column of shipping_connections an update may change
// (all but the store and the provider), with the new version.
func (m ShippingConnection) Update(version int) map[string]any {
	return map[string]any{
		"state": m.State, "access_token_ciphertext": m.AccessTokenCiphertext,
		"refresh_token_ciphertext": m.RefreshTokenCiphertext, "token_key_id": m.TokenKeyID,
		"access_expires_at": m.AccessExpiresAt, "refresh_expires_at": m.RefreshExpiresAt,
		"account_name": nilable(m.AccountName), "account_email": nilable(m.AccountEmail),
		"connected_by": m.ConnectedBy, "connected_at": m.ConnectedAt, "refreshed_at": nilable(m.RefreshedAt),
		"version": version, "updated_at": gorm.Expr("now()"),
	}
}

// ToRecord returns the stored link.
func (m ShippingConnection) ToRecord() (shipping.ConnectionRecord, error) {
	tenant, err := parseID[shared.TenantID](m.TenantID)
	if err != nil {
		return shipping.ConnectionRecord{}, err
	}
	by, err := parseID[shared.UserID](m.ConnectedBy)
	if err != nil {
		return shipping.ConnectionRecord{}, err
	}
	r := shipping.ConnectionRecord{
		Tenant: tenant, State: shipping.ConnectionState(m.State),
		Access:        shipping.Sealed{Ciphertext: m.AccessTokenCiphertext, KeyID: m.TokenKeyID},
		Refresh:       shipping.Sealed{Ciphertext: m.RefreshTokenCiphertext, KeyID: m.TokenKeyID},
		AccessExpires: m.AccessExpiresAt.UTC(), RefreshExpires: m.RefreshExpiresAt.UTC(),
		ConnectedBy: by, ConnectedAt: m.ConnectedAt.UTC(), RefreshedAt: zeroTime(m.RefreshedAt), Version: m.Version,
	}
	if m.AccountName != nil {
		r.AccountName = *m.AccountName
	}
	if m.AccountEmail != nil {
		r.AccountEmail = *m.AccountEmail
	}
	return r, nil
}

// ShipmentColumns reads a shipments row into Shipment.
const ShipmentColumns = "tenant_id, id, order_id, kind, state, carrier, carrier_name, tracking_code, service_ref, service_name, " +
	"provider_order_id, protocol, volume, volumes, label_cost_cents, lease_until, post_unconfirmed, posted_at, delivered_at, cancelled_at, " +
	"created_by, version, created_at"

// Shipment maps shipments (0030). The events of a shipment are rows of
// shipment_events, read apart.
type Shipment struct {
	TenantID        string     `gorm:"column:tenant_id"`
	ID              string     `gorm:"column:id"`
	OrderID         string     `gorm:"column:order_id"`
	Kind            string     `gorm:"column:kind"`
	State           string     `gorm:"column:state"`
	Carrier         *string    `gorm:"column:carrier"`
	CarrierName     *string    `gorm:"column:carrier_name"`
	TrackingCode    *string    `gorm:"column:tracking_code"`
	ServiceRef      *string    `gorm:"column:service_ref"`
	ServiceName     *string    `gorm:"column:service_name"`
	ProviderOrderID *string    `gorm:"column:provider_order_id"`
	Protocol        *string    `gorm:"column:protocol"`
	Volume          int        `gorm:"column:volume"`
	Volumes         int        `gorm:"column:volumes"`
	LabelCostCents  *int64     `gorm:"column:label_cost_cents"`
	LeaseUntil      *time.Time `gorm:"column:lease_until"`
	PostUnconfirmed bool       `gorm:"column:post_unconfirmed"`
	PostedAt        *time.Time `gorm:"column:posted_at"`
	DeliveredAt     *time.Time `gorm:"column:delivered_at"`
	CancelledAt     *time.Time `gorm:"column:cancelled_at"`
	CreatedBy       string     `gorm:"column:created_by"`
	Version         int        `gorm:"column:version"`
	CreatedAt       time.Time  `gorm:"column:created_at"`
}

// TableName returns shipments.
func (Shipment) TableName() string { return "shipments" }

// ShipmentFromRecord returns the row of the shipment. The carrier's name is
// always stored, the typed one for "other".
func ShipmentFromRecord(r shipping.ShipmentRecord) Shipment {
	m := Shipment{
		TenantID: r.Tenant.String(), ID: r.ID.String(), OrderID: r.Order.String(), Kind: string(r.Kind), State: string(r.State),
		ServiceRef: optString(r.Service), ServiceName: optString(r.ServiceName), ProviderOrderID: optString(r.ProviderOrderID),
		Protocol: optString(r.Protocol), Volume: r.Volume, Volumes: r.Volumes, LeaseUntil: timeOrNil(r.LeaseUntil), PostUnconfirmed: r.PostUnconfirmed,
		PostedAt: timeOrNil(r.PostedAt), DeliveredAt: timeOrNil(r.DeliveredAt), CancelledAt: timeOrNil(r.CancelledAt),
		CreatedBy: r.CreatedBy.String(), Version: r.Version, CreatedAt: r.CreatedAt.UTC(),
	}
	if !r.Ref.IsZero() {
		carrier, name := string(r.Ref.Carrier()), r.Ref.CarrierName()
		m.Carrier, m.CarrierName = &carrier, &name
	}
	m.TrackingCode = optString(r.Ref.Code())
	if r.LabelCost != nil {
		c := r.LabelCost.Cents()
		m.LabelCostCents = &c
	}
	return m
}

// Update returns the columns of shipments an update may change (the ones
// 0030 grants), with the new version.
func (m Shipment) Update(version int) map[string]any {
	return map[string]any{
		"state": m.State, "carrier": nilable(m.Carrier), "carrier_name": nilable(m.CarrierName),
		"tracking_code": nilable(m.TrackingCode), "service_name": nilable(m.ServiceName),
		"provider_order_id": nilable(m.ProviderOrderID), "protocol": nilable(m.Protocol),
		"label_cost_cents": nilable(m.LabelCostCents), "lease_until": nilable(m.LeaseUntil),
		"post_unconfirmed": m.PostUnconfirmed, "posted_at": nilable(m.PostedAt),
		"delivered_at": nilable(m.DeliveredAt), "cancelled_at": nilable(m.CancelledAt),
		"version": version, "updated_at": gorm.Expr("now()"),
	}
}

// ToRecord returns the stored shipment with the events it has applied.
func (m Shipment) ToRecord(events []shipping.TrackingEvent) (shipping.ShipmentRecord, error) {
	var err error
	r := shipping.ShipmentRecord{
		Kind: shipping.ShipmentKind(m.Kind), State: shipping.ShipmentState(m.State), Volume: m.Volume, Volumes: m.Volumes,
		LeaseUntil: zeroTime(m.LeaseUntil), PostUnconfirmed: m.PostUnconfirmed, PostedAt: zeroTime(m.PostedAt), DeliveredAt: zeroTime(m.DeliveredAt),
		CancelledAt: zeroTime(m.CancelledAt), Events: events, CreatedAt: m.CreatedAt.UTC(), Version: m.Version,
	}
	if r.Tenant, err = parseID[shared.TenantID](m.TenantID); err != nil {
		return r, err
	}
	if r.ID, err = parseID[shared.ShipmentID](m.ID); err != nil {
		return r, err
	}
	if r.Order, err = parseID[shared.OrderID](m.OrderID); err != nil {
		return r, err
	}
	if r.CreatedBy, err = parseID[shared.UserID](m.CreatedBy); err != nil {
		return r, err
	}
	r.Ref = m.ref(r.Kind)
	r.Service, r.ServiceName = deref(m.ServiceRef), deref(m.ServiceName)
	r.ProviderOrderID, r.Protocol = deref(m.ProviderOrderID), deref(m.Protocol)
	if m.LabelCostCents != nil {
		cost, err := shared.NewMoney(*m.LabelCostCents, shipping.Currency)
		if err != nil {
			return r, fmt.Errorf("shipment %s label cost: %w", m.ID, err)
		}
		r.LabelCost = &cost
	}
	return r, nil
}

// ref rebuilds the carrier and code. A typed shipment keeps the typed name
// for "other" only, as shipping.NewTrackingRef does; a label keeps the name
// it was made with.
func (m Shipment) ref(kind shipping.ShipmentKind) shipping.TrackingRef {
	if m.Carrier == nil {
		return shipping.TrackingRef{}
	}
	c := shipping.Carrier(*m.Carrier)
	name := deref(m.CarrierName)
	if kind == shipping.ShipmentTyped && c != shipping.CarrierOther {
		name = ""
	}
	return shipping.RestoreTrackingRef(c, name, deref(m.TrackingCode))
}

// ShipmentEventColumns reads a shipment_events row into ShipmentEvent.
const ShipmentEventColumns = "id, shipment_id, kind, occurred_at, source, tracking_code"

// ShipmentEvent maps shipment_events (0030).
type ShipmentEvent struct {
	TenantID     string    `gorm:"column:tenant_id"`
	ID           string    `gorm:"column:id"`
	ShipmentID   string    `gorm:"column:shipment_id"`
	Kind         string    `gorm:"column:kind"`
	OccurredAt   time.Time `gorm:"column:occurred_at"`
	Source       string    `gorm:"column:source"`
	TrackingCode *string   `gorm:"column:tracking_code"`
}

// TableName returns shipment_events.
func (ShipmentEvent) TableName() string { return "shipment_events" }

// ShipmentEventFromDomain returns the row of an event; received_at and
// applied_at are the caller's.
func ShipmentEventFromDomain(tenant shared.TenantID, id shared.ID, ship shared.ShipmentID, e shipping.TrackingEvent) ShipmentEvent {
	return ShipmentEvent{
		TenantID: tenant.String(), ID: id.String(), ShipmentID: ship.String(), Kind: string(e.Kind),
		OccurredAt: e.At.UTC().Truncate(time.Microsecond), Source: string(e.Source), TrackingCode: optString(e.Code),
	}
}

// ToDomain returns the event and the shipment it belongs to.
func (m ShipmentEvent) ToDomain() (shared.ShipmentID, shipping.TrackingEvent, error) {
	ship, err := parseID[shared.ShipmentID](m.ShipmentID)
	if err != nil {
		return shared.ShipmentID{}, shipping.TrackingEvent{}, err
	}
	e, err := shipping.NewTrackingEvent(shipping.EventKind(m.Kind), m.OccurredAt.UTC(), shipping.EventSource(m.Source), deref(m.TrackingCode))
	if err != nil {
		return ship, e, fmt.Errorf("stored event %s: %w", m.ID, err)
	}
	return ship, e, nil
}
