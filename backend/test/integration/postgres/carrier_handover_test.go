//go:build integration

package postgres_test

import (
	"testing"

	apporder "github.com/bergsantana/encomendo/backend/internal/app/order"
	"github.com/bergsantana/encomendo/backend/internal/domain/catalog"
	"github.com/bergsantana/encomendo/backend/internal/domain/order"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
	"github.com/bergsantana/encomendo/backend/internal/domain/shipping"
	"github.com/bergsantana/encomendo/backend/internal/testkit"
)

// placeStockDelivery places a store page delivery order of one stock item
// with five units on the shelf, seeded as the superuser, in a store that
// asks for no sinal and has Estoque on, as one placed before ADR 0048 (no
// checkout term), which the worker releases. It returns the order and the
// stock item's id.
func placeStockDelivery(t *testing.T, w *storeWorld) (*order.Order, string) {
	t.Helper()
	var item, stock string
	err := w.seed.DB().QueryRowContext(t.Context(), `WITH
		s AS (INSERT INTO suppliers (tenant_id, id, name, whatsapp_phone) VALUES ($1, gen_random_uuid(), 'Couros Paulista',
			'5511987654321') RETURNING id),
		k AS (INSERT INTO items (tenant_id, id, name, sourcing_mode, price_cents, currency, ready_days, asks_deposit)
			VALUES ($1, gen_random_uuid(), 'Dobradiça', 'stock', 5000, 'BRL', 0, false) RETURNING id),
		kl AS (INSERT INTO supplier_items (tenant_id, item_id, supplier_id, role, lead_days, cost_cents, currency)
			SELECT $1, k.id, s.id, 'main', 10, 2000, 'BRL' FROM k, s),
		si AS (INSERT INTO stock_items (tenant_id, id, catalog_item_id, choice_key) SELECT $1, gen_random_uuid(), k.id, '' FROM k
			RETURNING id),
		sm AS (INSERT INTO stock_movements (tenant_id, id, stock_item_id, kind, quantity, at)
			SELECT $1, gen_random_uuid(), si.id, 'entry', 5, now() FROM si),
		e AS (UPDATE tenant_settings SET stock_enabled = true, asks_deposit = false WHERE tenant_id = $1)
		SELECT k.id::text, si.id::text FROM k, si`, w.tenant.String()).Scan(&item, &stock)
	if err != nil {
		t.Fatalf("seed the stock item: %v", err)
	}
	id, err := shared.ParseItemID(item)
	if err != nil {
		t.Fatal(err)
	}
	o, _ := w.placeBeforeTheTerm(t, func(s *order.NewSpec) {
		spec := testkit.NewOrder().FromStore().WithItem(testkit.ItemOpts{Mode: catalog.ModeStock, LeadDays: 5}).Spec(t)
		spec.Lines[0].Items[0].Snapshot.CatalogItem = id
		s.Lines = spec.Lines
		// A delivery with no frete: the store page's RLS takes a table
		// choice only against a stored rule, which this test needs not.
		s.Terms.Handover = order.HandoverDelivery
		s.Terms.Address = testkit.Address(testkit.SaoPauloCEP, testkit.SaoPauloUF)
		s.Terms.DepositPercent = 0
	})
	return o, stock
}

// TestSystem_CarrierHandoverConsumesTheReservedStock: a post of a delivery
// that does not ship by a carrier (no Melhor Envio frete here) is only
// noted (ADR 0041); when Melhor Envio confirms the delivery, the worker
// hands over, in the store's system scope, a paid delivery order whose stock
// item is reserved; the reservation becomes a consumption movement written
// by no one, on Postgres as encomendo_app (0030, 0033). It failed on RLS
// before: stock movements were staff-only, so the outbox event retried
// forever.
func TestSystem_CarrierHandoverConsumesTheReservedStock(t *testing.T) {
	t.Parallel()
	w := newStoreWorld(t)
	placed, stock := placeStockDelivery(t, w)
	y, ctx := systemOrders(t, w), systemContext(t, w.tenant)
	if err := y.ReleaseWithoutDeposit(ctx, w.tenant, placed.ID()); err != nil {
		t.Fatalf("release: %v", err)
	}
	activeOf := func() int {
		t.Helper()
		var n int
		if err := w.seed.DB().QueryRowContext(t.Context(), `SELECT count(*) FROM stock_reservations
			WHERE tenant_id = $1 AND order_id = $2 AND state = 'active'`, w.tenant.String(), placed.ID().String()).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	if activeOf() != 1 {
		t.Fatalf("active reservations after the release = %d, want the stock item held", activeOf())
	}
	due, err := y.DueFor(ctx, w.tenant, placed.ID())
	if err != nil || due.BalanceDue.IsZero() {
		t.Fatalf("DueFor = %+v, %v; want a balance due", due, err)
	}
	charge, attempt := seedChargeAttempt(t, w.seed.DB(), w.tenant, placed.ID(), "pix", 1)
	if _, err := y.RecordOnlinePayment(ctx, apporder.OnlinePaymentInput{
		Tenant: w.tenant, Order: placed.ID(), Kind: order.PaymentBalance, Amount: due.BalanceDue, Method: order.MethodPix,
		Charge: charge, Attempt: attempt,
	}); err != nil {
		t.Fatalf("pay the balance: %v", err)
	}
	ref, err := shipping.NewTrackingRef("correios", "", "AA123456789BR")
	if err != nil {
		t.Fatal(err)
	}
	if err := y.ShipByCarrier(ctx, w.tenant, placed.ID(), ref, true); err != nil {
		t.Fatalf("the carrier's post: %v", err)
	}
	if activeOf() != 1 {
		t.Fatalf("active reservations after a post that only noted = %d, want the stock item still held", activeOf())
	}
	if err := y.DeliverByCarrier(ctx, w.tenant, placed.ID(), ref); err != nil {
		t.Fatalf("hand over by the carrier: %v", err)
	}
	var handedOver bool
	if err := w.seed.DB().QueryRowContext(t.Context(), `SELECT handed_over_at IS NOT NULL FROM orders WHERE id = $1`,
		placed.ID().String()).Scan(&handedOver); err != nil {
		t.Fatal(err)
	}
	var consumed, quantity, version int
	var byNobody bool
	if err := w.seed.DB().QueryRowContext(t.Context(), `SELECT count(*), coalesce(sum(quantity), 0), bool_and(by_user IS NULL),
		(SELECT version FROM stock_items WHERE id = $2)
		FROM stock_movements WHERE tenant_id = $1 AND stock_item_id = $2 AND kind = 'consumption' AND order_id = $3`,
		w.tenant.String(), stock, placed.ID().String()).Scan(&consumed, &quantity, &byNobody, &version); err != nil {
		t.Fatal(err)
	}
	if !handedOver || consumed != 1 || quantity != -1 || !byNobody || version != 2 || activeOf() != 0 {
		t.Errorf("handed over %v, consumption movements %d of %d by nobody %v, stock item version %d, active reservations %d; "+
			"want handed over, 1 of -1 by nobody, version 2, none active", handedOver, consumed, quantity, byNobody, version, activeOf())
	}
}
