package postgres

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"gorm.io/gorm"

	"github.com/bergsantana/encomendo/backend/internal/adapter/postgres/models"
	apporder "github.com/bergsantana/encomendo/backend/internal/app/order"
	"github.com/bergsantana/encomendo/backend/internal/domain/order"
	"github.com/bergsantana/encomendo/backend/internal/domain/portal"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
	"github.com/bergsantana/encomendo/backend/internal/domain/workflow"
)

// The client reads: the tracking page (a store page scope) and Minhas
// encomendas (a client scope). They select only from the three client views
// of 0021, which pick the allowed columns and filter the rows themselves,
// and from store_order_by_token; never from an order table, and never a
// column for a supplier, a cost, a margin, an expected date, a check, an
// address, the placed contact, the customer or the tracking hash. Keep them
// in this one file, so a review reads one place;
// TestClientReads_SelectNoInternalColumn reads every statement they send.

// The columns of each view the reads select, and nothing else.
const (
	clientOrderColumns = `id, tenant_id, number, origin, workflow_id, workflow_version, status_key, cancelled,
		delivery_date, handover, currency, subtotal_cents, freight_cents, discount_cents, deposit_percent,
		deposit_confirmed_cents, linked, created_at, store_name, store_slug, store_logo_key, store_pickup_address,
		store_pix_kind, store_pix_value, store_pix_receiver, store_whatsapp_phone, store_pays_online,
		shipping_carrier_name, shipping_service_name, shipping_days, ships_by_carrier,
		checkout_state, checkout_expires_at, checkout_late_payment`
	clientItemColumns    = `order_id, line_id, line_position, kit_name, position, name, quantity, options, client_state`
	clientPaymentColumns = `order_id, kind, currency, amount_cents`
)

var errClientScope = errors.New("postgres: this read needs a client account scope")

// clientOrderRow is one row of client_orders.
type clientOrderRow struct {
	ID                    string    `gorm:"column:id"`
	TenantID              string    `gorm:"column:tenant_id"`
	Number                int       `gorm:"column:number"`
	Origin                string    `gorm:"column:origin"`
	WorkflowID            string    `gorm:"column:workflow_id"`
	WorkflowVersion       int       `gorm:"column:workflow_version"`
	StatusKey             string    `gorm:"column:status_key"`
	Cancelled             bool      `gorm:"column:cancelled"`
	DeliveryDate          time.Time `gorm:"column:delivery_date"`
	Handover              string    `gorm:"column:handover"`
	Currency              string    `gorm:"column:currency"`
	SubtotalCents         int64     `gorm:"column:subtotal_cents"`
	FreightCents          int64     `gorm:"column:freight_cents"`
	DiscountCents         int64     `gorm:"column:discount_cents"`
	DepositPercent        int       `gorm:"column:deposit_percent"`
	DepositConfirmedCents *int64    `gorm:"column:deposit_confirmed_cents"`
	Linked                bool      `gorm:"column:linked"`
	CreatedAt             time.Time `gorm:"column:created_at"`
	StoreName             string    `gorm:"column:store_name"`
	StoreSlug             string    `gorm:"column:store_slug"`
	StoreLogoKey          *string   `gorm:"column:store_logo_key"`
	StorePickupAddress    *string   `gorm:"column:store_pickup_address"`
	StorePixKind          *string   `gorm:"column:store_pix_kind"`
	StorePixValue         *string   `gorm:"column:store_pix_value"`
	StorePixReceiver      *string   `gorm:"column:store_pix_receiver"`
	StoreWhatsApp         *string   `gorm:"column:store_whatsapp_phone"`
	StorePaysOnline       bool      `gorm:"column:store_pays_online"`
	// The frete's option in the client's words (0030): the carrier's name
	// and the service, and the days it takes; null for an order with none.
	ShippingCarrierName *string `gorm:"column:shipping_carrier_name"`
	ShippingServiceName *string `gorm:"column:shipping_service_name"`
	ShippingDays        *int    `gorm:"column:shipping_days"`
	// ShipsByCarrier: the frete is a Melhor Envio option, so the order
	// passes through "Enviado" (0033, ADR 0041).
	ShipsByCarrier bool `gorm:"column:ships_by_carrier"`
	// The checkout term of an order placed under "Pagar ao fazer o pedido"
	// (0040, ADR 0046): null for none.
	CheckoutState       *string    `gorm:"column:checkout_state"`
	CheckoutExpiresAt   *time.Time `gorm:"column:checkout_expires_at"`
	CheckoutLatePayment *string    `gorm:"column:checkout_late_payment"`
}

// clientItemRow is one row of client_order_items.
type clientItemRow struct {
	OrderID      string  `gorm:"column:order_id"`
	LineID       string  `gorm:"column:line_id"`
	LinePosition int     `gorm:"column:line_position"`
	KitName      *string `gorm:"column:kit_name"`
	Position     int     `gorm:"column:position"`
	Name         string  `gorm:"column:name"`
	Quantity     int     `gorm:"column:quantity"`
	Options      []byte  `gorm:"column:options"`
	ClientState  *string `gorm:"column:client_state"`
}

// clientPaymentRow is one row of client_order_payments: what was paid of
// one kind, voided payments left out.
type clientPaymentRow struct {
	OrderID     string `gorm:"column:order_id"`
	Kind        string `gorm:"column:kind"`
	Currency    string `gorm:"column:currency"`
	AmountCents int64  `gorm:"column:amount_cents"`
}

// ClientByToken implements apporder.Repository: store_order_by_token, then
// the client views by id, in a store page scope.
func (*Orders) ClientByToken(ctx context.Context, token shared.Secret) (apporder.ClientOrderRecord, error) {
	if !hasStore(ctx) {
		return apporder.ClientOrderRecord{}, errStoreScope
	}
	id, ok, err := orderByToken(ctx, token)
	if err != nil {
		return apporder.ClientOrderRecord{}, err
	}
	if !ok {
		return apporder.ClientOrderRecord{}, apporder.ErrTrackingNotFound
	}
	rec, err := clientOrder(ctx, id)
	if errors.Is(err, apporder.ErrNotFound) {
		return apporder.ClientOrderRecord{}, apporder.ErrTrackingNotFound
	}
	if err != nil {
		return apporder.ClientOrderRecord{}, err
	}
	// Whether the order keeps a document, never which (ADR 0042).
	db, err := conn(ctx)
	if err != nil {
		return apporder.ClientOrderRecord{}, err
	}
	if err := db.Raw(`SELECT EXISTS (SELECT 1 FROM store_order_document(?))`, token.Reveal()).Scan(&rec.HasDocument).Error; err != nil {
		return apporder.ClientOrderRecord{}, wrap("read whether the order has a document", err)
	}
	return rec, nil
}

// ClientOrder implements apporder.Repository: the order as the client views
// show it to a client scope (the account's own) or a store page scope (the
// store's), and apporder.ErrNotFound for any other.
func (*Orders) ClientOrder(ctx context.Context, id shared.OrderID) (apporder.ClientOrderRecord, error) {
	if !hasStore(ctx) && !hasClient(ctx) {
		return apporder.ClientOrderRecord{}, errClientScope
	}
	return clientOrder(ctx, id)
}

// ClientOrders implements apporder.Repository: one page of the account's
// orders of every store, newest first, by (created_at, id) descending, with
// the position cursor of the other pages.
func (*Orders) ClientOrders(ctx context.Context, p shared.PageRequest) (shared.Page[apporder.ClientOrderRecord], error) {
	db, err := conn(ctx)
	if err != nil {
		return shared.Page[apporder.ClientOrderRecord]{}, err
	}
	if !hasClient(ctx) {
		return shared.Page[apporder.ClientOrderRecord]{}, errClientScope
	}
	after, ok, err := parseCursor(p.Cursor())
	if err != nil {
		return shared.Page[apporder.ClientOrderRecord]{}, err
	}
	q := db.Table("client_orders").Select(clientOrderColumns)
	if ok {
		q = q.Where("(created_at, id) < (?, CAST(? AS uuid))", after.time(), after.id)
	}
	limit := p.Limit()
	var heads []clientOrderRow
	if err := q.Order("created_at DESC, id DESC").Limit(limit + 1).Scan(&heads).Error; err != nil {
		return shared.Page[apporder.ClientOrderRecord]{}, wrap("list the client's orders", err)
	}
	var next string
	if len(heads) > limit {
		heads = heads[:limit]
		last := heads[limit-1]
		next = positionOf(last.CreatedAt, last.ID).cursor()
	}
	recs, err := clientRecords(db, heads)
	if err != nil {
		return shared.Page[apporder.ClientOrderRecord]{}, err
	}
	return shared.Page[apporder.ClientOrderRecord]{Items: recs, NextCursor: next}, nil
}

// hasClient reports whether the transaction is a client account's.
func hasClient(ctx context.Context) bool {
	s := txScope(ctx)
	return !s.ClientAccountID.IsZero() && s.TenantID.IsZero()
}

func clientOrder(ctx context.Context, id shared.OrderID) (apporder.ClientOrderRecord, error) {
	db, err := conn(ctx)
	if err != nil {
		return apporder.ClientOrderRecord{}, err
	}
	var heads []clientOrderRow
	err = db.Table("client_orders").Select(clientOrderColumns).Where("id = CAST(? AS uuid)", id.String()).
		Limit(1).Scan(&heads).Error
	if err != nil {
		return apporder.ClientOrderRecord{}, wrap("read the client's order", err)
	}
	if len(heads) == 0 {
		return apporder.ClientOrderRecord{}, apporder.ErrNotFound
	}
	recs, err := clientRecords(db, heads)
	if err != nil {
		return apporder.ClientOrderRecord{}, err
	}
	return recs[0], nil
}

// clientRecords reads the items and payments of heads from their views,
// one query each, and builds the records in the order of heads.
func clientRecords(db *gorm.DB, heads []clientOrderRow) ([]apporder.ClientOrderRecord, error) {
	if len(heads) == 0 {
		return []apporder.ClientOrderRecord{}, nil
	}
	ids := make([]string, len(heads))
	for i, h := range heads {
		ids[i] = h.ID
	}
	var items []clientItemRow
	err := db.Table("client_order_items").Select(clientItemColumns).Where("order_id IN ?", ids).
		Order("order_id, line_position, position").Scan(&items).Error
	if err != nil {
		return nil, wrap("read the client's order items", err)
	}
	var payments []clientPaymentRow
	err = db.Table("client_order_payments").Select(clientPaymentColumns).Where("order_id IN ?", ids).Scan(&payments).Error
	if err != nil {
		return nil, wrap("read the client's payments", err)
	}
	out := make([]apporder.ClientOrderRecord, 0, len(heads))
	for _, h := range heads {
		rec, err := h.record(items, payments)
		if err != nil {
			// %s, not %w: a broken view row is a bug (500), never bad input.
			return nil, fmt.Errorf("client view of order %s is invalid: %s", h.ID, err.Error())
		}
		out = append(out, rec)
	}
	return out, nil
}

func (h clientOrderRow) record(items []clientItemRow, payments []clientPaymentRow) (apporder.ClientOrderRecord, error) {
	r := apporder.ClientOrderRecord{
		Number: order.Number(h.Number), Origin: order.Origin(h.Origin), WorkflowVersion: h.WorkflowVersion,
		StatusKey: workflow.StatusKey(h.StatusKey), Cancelled: h.Cancelled, Promise: shared.DateOf(h.DeliveryDate, time.UTC),
		Handover: order.Handover(h.Handover), DepositPercent: h.DepositPercent,
		DepositConfirmedCents: h.DepositConfirmedCents, Linked: h.Linked, CreatedAt: h.CreatedAt.UTC(),
		ShippingCarrierName: deref(h.ShippingCarrierName), ShippingServiceName: deref(h.ShippingServiceName), ShippingDays: h.ShippingDays,
		ShipsByCarrier: h.ShipsByCarrier,
		Store: apporder.ClientStore{
			Name: h.StoreName, Slug: h.StoreSlug, LogoKey: deref(h.StoreLogoKey), PickupAddress: deref(h.StorePickupAddress),
			WhatsApp: deref(h.StoreWhatsApp), PaysOnline: h.StorePaysOnline,
		},
	}
	if !r.Origin.Valid() {
		return r, fmt.Errorf("origin %q", h.Origin)
	}
	var err error
	if r.ID, err = shared.ParseOrderID(h.ID); err != nil {
		return r, err
	}
	if r.Tenant, err = shared.ParseTenantID(h.TenantID); err != nil {
		return r, err
	}
	if r.WorkflowID, err = shared.ParseWorkflowID(h.WorkflowID); err != nil {
		return r, err
	}
	if h.StorePixKind != nil {
		if r.Store.Pix, err = portal.ParsePixKey(*h.StorePixKind, deref(h.StorePixValue), deref(h.StorePixReceiver)); err != nil {
			return r, fmt.Errorf("store pix key: %w", err)
		}
	}
	if err := h.amounts(&r, payments); err != nil {
		return r, err
	}
	r.Checkout = models.CheckoutOf(h.CheckoutState, h.CheckoutExpiresAt, h.CheckoutLatePayment)
	r.Lines, err = clientLines(h.ID, items)
	return r, err
}

// amounts fills the totals' parts and what was paid by kind.
func (h clientOrderRow) amounts(r *apporder.ClientOrderRecord, payments []clientPaymentRow) error {
	var deposit, balance int64
	for _, p := range payments {
		if p.OrderID != h.ID {
			continue
		}
		if p.Currency != h.Currency {
			return fmt.Errorf("a payment in %s on an order in %s", p.Currency, h.Currency)
		}
		switch order.PaymentKind(p.Kind) {
		case order.PaymentDeposit:
			deposit += p.AmountCents
		case order.PaymentBalance:
			balance += p.AmountCents
		default:
			return fmt.Errorf("payment kind %q", p.Kind)
		}
	}
	var err error
	for _, m := range []struct {
		to    *shared.Money
		cents int64
	}{
		{&r.Subtotal, h.SubtotalCents}, {&r.Freight, h.FreightCents}, {&r.Discount, h.DiscountCents},
		{&r.DepositPaid, deposit}, {&r.BalancePaid, balance},
	} {
		if *m.to, err = shared.NewMoney(m.cents, h.Currency); err != nil {
			return err
		}
	}
	return nil
}

// clientLines groups the items of the order id by line, in line order.
func clientLines(id string, items []clientItemRow) ([]apporder.ClientLineRecord, error) {
	var out []apporder.ClientLineRecord
	line := ""
	for _, it := range items {
		if it.OrderID != id {
			continue
		}
		if it.LineID != line || len(out) == 0 {
			line = it.LineID
			out = append(out, apporder.ClientLineRecord{KitName: deref(it.KitName)})
		}
		ci := apporder.ClientItemRecord{Name: it.Name, Quantity: it.Quantity, State: order.ClientState(deref(it.ClientState))}
		if err := json.Unmarshal(it.Options, &ci.Options); err != nil {
			return nil, fmt.Errorf("item options: %w", err)
		}
		if len(ci.Options) == 0 {
			ci.Options = nil
		}
		out[len(out)-1].Items = append(out[len(out)-1].Items, ci)
	}
	if len(out) == 0 {
		return nil, errors.New("an order with no items")
	}
	return out, nil
}

func deref(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}
