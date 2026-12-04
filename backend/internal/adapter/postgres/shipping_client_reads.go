package postgres

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	appshipping "github.com/bergsantana/encomendo/backend/internal/app/shipping"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
	"github.com/bergsantana/encomendo/backend/internal/domain/shipping"
)

// ShippingStoreSource implements appshipping.StoreSource through
// store_shipping_source() (0030), the one way the store page reaches the
// store's origin CEP, "Declarar o valor dos produtos", the "Remuneração por
// postagem" (0031) and Melhor Envio access token. The function answers a
// store page scope only and returns the token only while the connection is
// connected and unexpired.
type ShippingStoreSource struct{}

var _ appshipping.StoreSource = (*ShippingStoreSource)(nil)

// NewShippingStoreSource returns the store page's source reader.
func NewShippingStoreSource() *ShippingStoreSource { return &ShippingStoreSource{} }

type storeSourceRow struct {
	OriginPostalCode      *string    `gorm:"column:origin_postal_code"`
	DeclareValue          bool       `gorm:"column:declare_value"`
	PostingFeeBP          int        `gorm:"column:posting_fee_basis_points"`
	PostingFeeFixed       int64      `gorm:"column:posting_fee_fixed_cents"`
	ConnectionState       *string    `gorm:"column:connection_state"`
	AccessTokenCiphertext []byte     `gorm:"column:access_token_ciphertext"`
	TokenKeyID            *string    `gorm:"column:token_key_id"`
	AccessExpiresAt       *time.Time `gorm:"column:access_expires_at"`
}

// Get implements appshipping.StoreSource. A store with neither settings nor a
// connection has the defaults: no CEP, the switch on, no posting fee, not
// connected.
func (*ShippingStoreSource) Get(ctx context.Context) (appshipping.StoreSourceFacts, error) {
	db, err := conn(ctx)
	if err != nil {
		return appshipping.StoreSourceFacts{}, err
	}
	if !hasStore(ctx) {
		return appshipping.StoreSourceFacts{}, errShippingStoreScope
	}
	var rows []storeSourceRow
	err = db.Raw(`SELECT origin_postal_code, declare_value, posting_fee_basis_points, posting_fee_fixed_cents,
		connection_state, access_token_ciphertext, token_key_id, access_expires_at
		FROM store_shipping_source()`).Scan(&rows).Error
	if err != nil {
		return appshipping.StoreSourceFacts{}, wrap("read the store's shipping source", err)
	}
	facts := appshipping.StoreSourceFacts{DeclareValue: true}
	if len(rows) == 0 {
		return facts, nil
	}
	r := rows[0]
	facts.DeclareValue = r.DeclareValue
	if facts.PostingFee, err = shipping.NewPostingFee(shipping.PostingFeeInput{BasisPoints: r.PostingFeeBP, FixedCents: r.PostingFeeFixed}); err != nil {
		return appshipping.StoreSourceFacts{}, fmt.Errorf("the store's posting fee: %w", err)
	}
	if r.OriginPostalCode != nil {
		facts.OriginPostalCode = *r.OriginPostalCode
	}
	if r.AccessExpiresAt != nil {
		facts.AccessExpires = r.AccessExpiresAt.UTC()
	}
	if r.ConnectionState != nil && *r.ConnectionState == string(shipping.ConnectionConnected) && len(r.AccessTokenCiphertext) > 0 && r.TokenKeyID != nil {
		facts.Connected = true
		facts.Access = shipping.Sealed{Ciphertext: r.AccessTokenCiphertext, KeyID: *r.TokenKeyID}
	}
	return facts, nil
}

// ShippingClientReads implements appshipping.ClientReads through
// client_order_shipments (0030): the view picks the columns a client may see
// and filters its rows itself, a store page's own store or the client
// account's own orders. Nothing here reads shipments or shipment_events.
type ShippingClientReads struct{}

var _ appshipping.ClientReads = (*ShippingClientReads)(nil)

// NewShippingClientReads returns the client's shipments reader.
func NewShippingClientReads() *ShippingClientReads { return &ShippingClientReads{} }

// clientShipmentColumns are the view's columns the read selects, and nothing
// else: never a label cost, a Melhor Envio id, the protocol or the author.
const clientShipmentColumns = "carrier, carrier_name, tracking_code, service_name, state, posted_at, delivered_at, events"

type clientShipmentRow struct {
	Carrier      string     `gorm:"column:carrier"`
	CarrierName  string     `gorm:"column:carrier_name"`
	TrackingCode *string    `gorm:"column:tracking_code"`
	ServiceName  *string    `gorm:"column:service_name"`
	State        string     `gorm:"column:state"`
	PostedAt     *time.Time `gorm:"column:posted_at"`
	DeliveredAt  *time.Time `gorm:"column:delivered_at"`
	Events       []byte     `gorm:"column:events"`
}

// ByOrder implements appshipping.ClientReads, in a store page scope or a
// client area scope; any other is refused.
func (*ShippingClientReads) ByOrder(ctx context.Context, order shared.OrderID) ([]appshipping.ClientShipment, error) {
	db, err := conn(ctx)
	if err != nil {
		return nil, err
	}
	if !hasStore(ctx) && !hasClient(ctx) {
		return nil, errClientScope
	}
	var rows []clientShipmentRow
	err = db.Table("client_order_shipments").Select(clientShipmentColumns).
		Where("order_id = ?", order.String()).Order("created_at, id").Scan(&rows).Error
	if err != nil {
		return nil, wrap("read the client's shipments", err)
	}
	out := make([]appshipping.ClientShipment, len(rows))
	for i, r := range rows {
		if out[i], err = r.toClient(); err != nil {
			return nil, err
		}
	}
	return out, nil
}

func (r clientShipmentRow) toClient() (appshipping.ClientShipment, error) {
	c := appshipping.ClientShipment{
		Carrier: shipping.Carrier(r.Carrier), CarrierName: r.CarrierName, State: shipping.ShipmentState(r.State),
	}
	if r.TrackingCode != nil {
		c.Code = *r.TrackingCode
	}
	if r.ServiceName != nil {
		c.ServiceName = *r.ServiceName
	}
	if r.PostedAt != nil {
		c.PostedAt = r.PostedAt.UTC()
	}
	if r.DeliveredAt != nil {
		c.DeliveredAt = r.DeliveredAt.UTC()
	}
	var events []struct {
		Kind string    `json:"kind"`
		At   time.Time `json:"at"`
	}
	if err := json.Unmarshal(r.Events, &events); err != nil {
		return c, fmt.Errorf("the client view's events are not JSON: %w", err)
	}
	for _, e := range events {
		c.Events = append(c.Events, appshipping.ClientEvent{Kind: shipping.EventKind(e.Kind), At: e.At.UTC()})
	}
	return c, nil
}
