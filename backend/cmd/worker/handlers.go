package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	appcharge "github.com/bergsantana/encomendo/backend/internal/app/charge"
	"github.com/bergsantana/encomendo/backend/internal/app/relay"
	"github.com/bergsantana/encomendo/backend/internal/app/shared/authz"
	appshipping "github.com/bergsantana/encomendo/backend/internal/app/shipping"
	"github.com/bergsantana/encomendo/backend/internal/domain/order"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
	"github.com/bergsantana/encomendo/backend/internal/domain/shipping"
)

// storeOrderNotifier emails staff about a store page order (apporder's
// StaffNotices).
type storeOrderNotifier interface {
	StoreOrderPlaced(ctx context.Context, id shared.OrderID) error
	// StoreOrderPaid is the same notice for an order paid at checkout,
	// sent at its payment (ADR 0046 choice I).
	StoreOrderPaid(ctx context.Context, id shared.OrderID) error
}

// orderReleaser releases a store page order placed with no sinal due
// (apporder's System, ADR 0039 section 9).
type orderReleaser interface {
	ReleaseWithoutDeposit(ctx context.Context, tenant shared.TenantID, id shared.OrderID) error
}

// carrierMoves ship an order when Melhor Envio posted its labels and hand it
// over when it delivered them (apporder's System, ADR 0041).
type carrierMoves interface {
	ShipByCarrier(ctx context.Context, tenant shared.TenantID, id shared.OrderID, ref shipping.TrackingRef, confirmed bool) error
	DeliverByCarrier(ctx context.Context, tenant shared.TenantID, id shared.OrderID, ref shipping.TrackingRef) error
}

// orderWrites is what the relay's order handlers ask of apporder.System.
type orderWrites interface {
	orderReleaser
	carrierMoves
}

// chargeFollowUps are the charge context's answers to the outbox
// (appcharge.ForSystem).
type chargeFollowUps interface {
	ApplyPayment(ctx context.Context, tenant shared.TenantID, providerPaymentID string) (appcharge.ApplyResult, error)
	CancelOpenCharges(ctx context.Context, tenant shared.TenantID, order shared.OrderID) (int, error)
	RefreshStore(ctx context.Context, tenant shared.TenantID) error
}

// handlers are the outbox's consumers, by event name (ADR 0034). An event
// with no entry here is marked published unread. The release of an order
// with no sinal due runs whatever ASAAS_ENABLED says, since the optional
// sinal needs no Asaas (ADR 0039 section 12), and so do the carrier's moves
// whatever MELHOR_ENVIO_ENABLED says: a label bought before the switch went
// off still posts and is still delivered (ADR 0038, ADR 0041). The charge
// follow-ups run only when charges is not nil, that is with Asaas on.
func handlers(notices storeOrderNotifier, orders orderWrites, charges chargeFollowUps) map[string]relay.Handler {
	h := map[string]relay.Handler{
		"order.created":                orderCreated(notices),
		"order.placed_without_deposit": orderEvent("order.placed_without_deposit", orders.ReleaseWithoutDeposit),
		"order.checkout_paid": orderEvent("order.checkout_paid", func(ctx context.Context, _ shared.TenantID, id shared.OrderID) error {
			return notices.StoreOrderPaid(ctx, id)
		}),
		"shipping.shipment_posted":    shipmentPosted(orders),
		"shipping.shipment_delivered": shipmentDelivered(orders),
	}
	if charges == nil {
		return h
	}
	cancel := func(ctx context.Context, tenant shared.TenantID, id shared.OrderID) error {
		_, err := charges.CancelOpenCharges(ctx, tenant, id)
		return err
	}
	// The open Cobranças ask for an amount the order no longer owes, or of
	// an order that is gone (ADR 0039 section 6).
	h["order.amount_due_changed"] = orderEvent("order.amount_due_changed", cancel)
	h["order.cancelled"] = orderEvent("order.cancelled", cancel)
	h["charge.payment_seen"] = paymentSeen(charges)
	h["charge.key_rejected"] = keyRejected(charges)
	return h
}

// orderCreated hands a store page order's creation to the staff notices.
// The store is the relay's scope, never a field of the payload. An event
// stored before milestone 8 has no origin and is read as the admin's, so it
// sends nothing; the notices read the order's origin again anyway.
func orderCreated(notices storeOrderNotifier) relay.Handler {
	return func(ctx context.Context, payload json.RawMessage) error {
		var e struct {
			Order  string `json:"order"`
			Origin string `json:"origin"`
		}
		if err := json.Unmarshal(payload, &e); err != nil {
			return fmt.Errorf("decode order.created: %w", err)
		}
		if order.Origin(e.Origin) != order.OriginStore {
			return nil
		}
		id, err := shared.ParseOrderID(e.Order)
		if err != nil {
			return fmt.Errorf("order.created names no order: %w", err)
		}
		return notices.StoreOrderPlaced(ctx, id)
	}
}

// scopeStore is the store of the relay's system scope: a handler acts on
// that store alone, never on one a payload names.
func scopeStore(ctx context.Context) (shared.TenantID, error) {
	p, err := authz.RequireSystem(ctx)
	if err != nil {
		return shared.TenantID{}, err
	}
	return p.TenantID(), nil
}

// orderEvent decodes an event whose payload names an order ({"order": id})
// and runs do for it in the scope's store.
func orderEvent(name string, do func(ctx context.Context, tenant shared.TenantID, id shared.OrderID) error) relay.Handler {
	return func(ctx context.Context, payload json.RawMessage) error {
		tenant, err := scopeStore(ctx)
		if err != nil {
			return err
		}
		var e struct {
			Order string `json:"order"`
		}
		if err := json.Unmarshal(payload, &e); err != nil {
			return fmt.Errorf("decode %s: %w", name, err)
		}
		id, err := shared.ParseOrderID(e.Order)
		if err != nil {
			return fmt.Errorf("%s names no order: %w", name, err)
		}
		return do(ctx, tenant, id)
	}
}

// shipmentPosted ships the order, or notes the post, when Melhor Envio
// posted the labels of an order of the store. The store is the relay's
// scope, never a field of the payload; the carrier and code come from the
// shipment itself, which the shipping context validated when it stored them,
// so a code the carrier has not given yet (empty) is still a post.
func shipmentPosted(orders carrierMoves) relay.Handler {
	return func(ctx context.Context, payload json.RawMessage) error {
		tenant, err := scopeStore(ctx)
		if err != nil {
			return err
		}
		var e appshipping.ShipmentPosted
		if err := json.Unmarshal(payload, &e); err != nil {
			return fmt.Errorf("decode shipping.shipment_posted: %w", err)
		}
		if e.Order.IsZero() {
			return errors.New("shipping.shipment_posted names no order")
		}
		return orders.ShipByCarrier(ctx, tenant, e.Order, trackingRef(e.Carrier, e.CarrierName, e.Code), e.Confirmed)
	}
}

// shipmentDelivered hands the order over, or notes the delivery, when Melhor
// Envio confirmed every label of an order of the store delivered (ADR 0041).
// The store is the relay's scope, as for a post.
func shipmentDelivered(orders carrierMoves) relay.Handler {
	return func(ctx context.Context, payload json.RawMessage) error {
		tenant, err := scopeStore(ctx)
		if err != nil {
			return err
		}
		var e appshipping.ShipmentDelivered
		if err := json.Unmarshal(payload, &e); err != nil {
			return fmt.Errorf("decode shipping.shipment_delivered: %w", err)
		}
		if e.Order.IsZero() {
			return errors.New("shipping.shipment_delivered names no order")
		}
		return orders.DeliverByCarrier(ctx, tenant, e.Order, trackingRef(e.Carrier, e.CarrierName, e.Code))
	}
}

// trackingRef is the carrier and code an event carries, the zero ref for
// none.
func trackingRef(carrier shipping.Carrier, name, code string) shipping.TrackingRef {
	if carrier == "" {
		return shipping.TrackingRef{}
	}
	return shipping.RestoreTrackingRef(carrier, name, code)
}

// paymentSeen reads back the payment the store page's check saw paid, the
// one path that records it (ADR 0039, decided during the build). Its
// provider payment id only says what to read: ApplyPayment trusts Asaas.
func paymentSeen(charges chargeFollowUps) relay.Handler {
	return func(ctx context.Context, payload json.RawMessage) error {
		tenant, err := scopeStore(ctx)
		if err != nil {
			return err
		}
		var e struct {
			ProviderPayment string `json:"providerPayment"` // appcharge.PaymentSeen
		}
		if err := json.Unmarshal(payload, &e); err != nil {
			return fmt.Errorf("decode charge.payment_seen: %w", err)
		}
		if e.ProviderPayment == "" {
			return errors.New("charge.payment_seen names no provider payment")
		}
		_, err = charges.ApplyPayment(ctx, tenant, e.ProviderPayment)
		return err
	}
}

// keyRejected answers a store page call whose key Asaas refused. The store
// page's word is only a report: one 403 there (a permission of one endpoint,
// an edge refusing a request) is no proof the key is gone, so the store's
// account is read back from Asaas (RefreshStore), which marks it rejected
// only when Asaas refuses the key again and otherwise records the state
// Asaas gives (security review of step 10.11). A refusal is done, not
// retried: the account is marked, and the daily round asks again. A store
// with no account left has nothing to read.
func keyRejected(charges chargeFollowUps) relay.Handler {
	return func(ctx context.Context, _ json.RawMessage) error {
		tenant, err := scopeStore(ctx)
		if err != nil {
			return err
		}
		err = charges.RefreshStore(ctx, tenant)
		if errors.Is(err, appcharge.ErrAccountNotFound) || errors.Is(err, appcharge.ErrProviderUnauthorized) {
			return nil
		}
		return err
	}
}
