package main

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/bergsantana/encomendo/backend/internal/app/relay"
	"github.com/bergsantana/encomendo/backend/internal/domain/order"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// storeOrderNotifier emails staff about a store page order (apporder's
// StaffNotices).
type storeOrderNotifier interface {
	StoreOrderPlaced(ctx context.Context, id shared.OrderID) error
}

// handlers are the outbox's consumers, by event name (ADR 0034). An event
// with no entry here is marked published unread.
func handlers(notices storeOrderNotifier) map[string]relay.Handler {
	return map[string]relay.Handler{
		"order.created": orderCreated(notices),
	}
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
