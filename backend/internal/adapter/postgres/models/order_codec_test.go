package models_test

import (
	"reflect"
	"testing"
	"time"

	"github.com/bergsantana/encomendo/backend/internal/adapter/postgres/models"
	"github.com/bergsantana/encomendo/backend/internal/domain/order"
	"github.com/bergsantana/encomendo/backend/internal/domain/schedule"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
	"github.com/bergsantana/encomendo/backend/internal/domain/shipping"
	"github.com/bergsantana/encomendo/backend/internal/domain/workflow"
)

func id(n byte) shared.ID { return shared.NewV7(1_700_000_000_000, [10]byte{n}) }

// Every history kind round-trips through its stored row with every field it
// carries (go-reviewer on 4.12).
func TestOrderHistory_EveryKindRoundTrips(t *testing.T) {
	t.Parallel()
	at := time.Date(2026, 12, 3, 14, 30, 0, 0, time.UTC)
	money, err := shared.NewMoney(12_345, "BRL")
	if err != nil {
		t.Fatal(err)
	}
	zero, _ := shared.NewMoney(0, "BRL")
	d1, _ := shared.ParseCivilDate("2026-12-21")
	d2, _ := shared.ParseCivilDate("2027-01-05")
	from := workflow.Status{Key: "purchasing", Label: "Compras", ClientLabel: "Pedido confirmado", Phase: workflow.PhaseSourcing}
	to := workflow.Status{Key: "ready", Label: "Pronto", ClientLabel: "Pronto", Phase: workflow.PhaseReady}
	shippedStatus := workflow.Status{Key: "shipped", Label: "Enviado", ClientLabel: "Enviado", Phase: workflow.PhaseShipped}
	handed := workflow.Status{Key: "delivered", Label: "Entregue", ClientLabel: "Entregue", Phase: workflow.PhaseHandedOver}
	by := shared.UserID(id(1))
	item := shared.OrderItemID(id(2))
	pay := shared.PaymentID(id(3))
	entries := []order.HistoryEntry{
		{Kind: order.HistoryCreated, By: by, At: at, To: from},
		{Kind: order.HistoryStatus, By: by, At: at, From: from, To: to, Handover: order.HandoverPickup},
		{Kind: order.HistoryItem, By: by, At: at, Item: item, ItemFrom: order.ItemInTransit, ItemTo: order.ItemReceived, Check: order.CheckOK},
		{Kind: order.HistoryBackupSupplier, By: by, At: at, Item: item},
		{Kind: order.HistoryPayment, By: by, At: at, Payment: pay, Amount: money, PaymentKind: order.PaymentDeposit, PaymentMethod: order.MethodPix},
		{Kind: order.HistoryPaymentVoided, By: by, At: at, Payment: pay, Amount: zero, Reason: "Pix não caiu"},
		{Kind: order.HistoryReleased, By: by, At: at},
		{Kind: order.HistoryDate, By: by, At: at, OldDate: d1, NewDate: d2, Reason: "Fornecedor atrasou"},
		{Kind: order.HistoryChanged, By: by, At: at, OldDate: d1, NewDate: d2, Amount: money, CustomerApproved: true},
		{Kind: order.HistoryTrackingLink, At: at},
		{Kind: order.HistoryCancelled, By: by, At: at, From: from, To: workflow.Cancelled, Reason: "Cliente desistiu"},
		{Kind: order.HistoryStockReserved, At: at, Item: item},
		{Kind: order.HistoryOutOfStock, At: at, Item: item},
		{Kind: order.HistoryStockDefect, By: by, At: at, Item: item, Reason: "Costura aberta"},
		{Kind: order.HistoryProductionStage, By: by, At: at, Item: item, Stage: "Corte"},
		{Kind: order.HistoryCreated, At: at, Origin: order.OriginStore},
		{Kind: order.HistoryAlert, At: at, Item: item, Alert: schedule.AlertAtRisk},
		// The system's online payment, refund and void (ADR 0039): no author,
		// the Asaas flag and a card's installments.
		{Kind: order.HistoryPayment, At: at, Payment: pay, Amount: money, PaymentKind: order.PaymentBalance,
			PaymentMethod: order.MethodCreditCard, Online: true, Installments: 12},
		{Kind: order.HistoryPaymentRefunded, At: at, Payment: pay, Amount: money, Online: true},
		{Kind: order.HistoryPaymentVoided, At: at, Payment: pay, Amount: money, Reason: order.RefundReason, Online: true},
		{Kind: order.HistoryReleasedNoDeposit, At: at},
		// The carrier and code of ADR 0038: staff typed them, or the carrier
		// posted an order staff had not handed over.
		{Kind: order.HistoryTrackingCode, By: by, At: at, To: to, Carrier: shipping.CarrierCorreios, CarrierName: "Correios", TrackingCode: "AA123456789BR"},
		{Kind: order.HistoryCarrierPosted, At: at, To: from, Carrier: shipping.CarrierOther, CarrierName: "Transportadora Sol", TrackingCode: "SOL-1234"},
		// ADR 0041: the system's moves for the carrier's post and delivery,
		// the delivery it could not hand over, and a hand-over by hand.
		{Kind: order.HistoryStatus, At: at, From: to, To: shippedStatus, Carrier: shipping.CarrierCorreios, CarrierName: "Correios",
			TrackingCode: "AA123456789BR", CarrierEvent: order.CarrierEventPosted},
		{Kind: order.HistoryStatus, At: at, From: shippedStatus, To: handed, Handover: order.HandoverDelivery, Carrier: shipping.CarrierCorreios,
			CarrierName: "Correios", TrackingCode: "AA123456789BR", CarrierEvent: order.CarrierEventDelivered},
		{Kind: order.HistoryCarrierDelivered, At: at, To: shippedStatus, Carrier: shipping.CarrierCorreios, CarrierName: "Correios", TrackingCode: "AA123456789BR"},
		{Kind: order.HistoryStatus, By: by, At: at, From: shippedStatus, To: handed, Handover: order.HandoverDelivery, WithoutTracking: true},
	}
	for _, e := range entries {
		t.Run(string(e.Kind), func(t *testing.T) {
			t.Parallel()
			row, err := models.OrderHistoryFromEntry(shared.TenantID(id(4)), id(5), shared.OrderID(id(6)), e)
			if err != nil {
				t.Fatal(err)
			}
			got, err := models.OrderHistoryRead{ID: row.ID, Kind: row.Kind, ByUser: row.ByUser, At: row.At, Detail: row.Detail}.ToEntry()
			if err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(got, e) {
				t.Errorf("round trip\n got %+v\nwant %+v", got, e)
			}
		})
	}
}

// A status entry the system wrote for a carrier before ADR 0041 stored no
// event: a post then handed the order over, so it reads posted, never
// "entregue pela transportadora". A staff move with a carrier keeps none.
func TestOrderHistory_AnOldCarrierMoveReadsPosted(t *testing.T) {
	t.Parallel()
	at := time.Date(2026, 12, 3, 14, 30, 0, 0, time.UTC)
	old := []byte(`{"from":{"key":"ready","label":"Pronto","clientLabel":"Pronto","phase":"ready"},` +
		`"to":{"key":"delivered","label":"Entregue","clientLabel":"Entregue","phase":"handed_over"},` +
		`"handover":"delivery","carrier":"correios","carrierName":"Correios","trackingCode":"AA123456789BR"}`)
	got, err := models.OrderHistoryRead{ID: "x", Kind: "status", At: at, Detail: old}.ToEntry()
	if err != nil {
		t.Fatal(err)
	}
	if got.CarrierEvent != order.CarrierEventPosted || got.To.Phase != workflow.PhaseHandedOver {
		t.Errorf("old system move = %+v, want carrierEvent posted", got)
	}
	by := id(1).String()
	staff, err := models.OrderHistoryRead{ID: "y", Kind: "status", ByUser: &by, At: at, Detail: old}.ToEntry()
	if err != nil || staff.CarrierEvent != "" {
		t.Errorf("a staff move = %+v, %v; want no carrier event", staff, err)
	}
}
