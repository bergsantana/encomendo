package shipping_test

import (
	"context"
	"reflect"
	"testing"
	"time"

	appshipping "github.com/bergsantana/encomendo/backend/internal/app/shipping"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
	"github.com/bergsantana/encomendo/backend/internal/domain/shipping"
)

// bought buys the SEDEX label of a fresh order and returns it.
func (w *world) bought(opt shipping.Option) (shipping.LabelRequest, shipping.ShipmentRecord) {
	w.t.Helper()
	req := w.labelRequest(opt)
	recs, err := w.svc.BuyLabel(w.as(w.admin), req)
	if err != nil {
		w.t.Fatalf("BuyLabel: %v", err)
	}
	return req, recs[0]
}

func (w *world) typed(order shared.OrderID, code string) shipping.ShipmentRecord {
	w.t.Helper()
	ref, err := shipping.NewTrackingRef("correios", "", code)
	if err != nil {
		w.t.Fatal(err)
	}
	rec, err := w.svc.RecordTyped(w.as(w.staff), appshipping.TypedInput{Order: order, Ref: ref})
	if err != nil {
		w.t.Fatalf("RecordTyped: %v", err)
	}
	return rec
}

func TestCancelLabel_PermissionAndRefusals(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.setup()
	req, rec := w.bought(w.sedex())
	for name, p := range map[string]shared.Principal{"staff": w.staff, "viewer": w.viewer} {
		if _, err := w.svc.CancelLabel(w.as(p), req.Order, rec.ID); !isForbidden(err) {
			t.Errorf("%s CancelLabel = %v, want forbidden", name, err)
		}
	}
	other := shared.OrderID(w.ids.NewID())
	if _, err := w.svc.CancelLabel(w.as(w.admin), other, rec.ID); !isMatch(err, shared.ErrNotFound) {
		t.Errorf("a shipment of another order = %v, want ErrNotFound", err)
	}
	if w.provider.Calls("Cancel") != 0 {
		t.Error("a refused cancel reached Melhor Envio")
	}
	typed := w.typed(req.Order, "AA123456789BR")
	if _, err := w.svc.CancelLabel(w.as(w.admin), req.Order, typed.ID); !isMatch(err, shipping.ErrNotLabel) {
		t.Errorf("cancelling a typed code = %v, want ErrNotLabel", err)
	}
}

func TestCancelLabel_GeneratedGivesTheMoneyBack(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.setup()
	req, rec := w.bought(w.sedex())
	v, err := w.svc.CancelLabel(w.as(w.admin), req.Order, rec.ID)
	if err != nil {
		t.Fatal(err)
	}
	if v.Record.State != shipping.StateCancelled || !v.Record.LeaseUntil.IsZero() || v.LabelCost != nil {
		t.Errorf("view = %+v: cancelled, no lease, and no cost for an admin", v)
	}
	if bal, _ := w.svc.Connection(w.as(w.owner)); bal.Balance.Cents() != 100000 {
		t.Errorf("balance = %v, want the whole R$ 1.000,00 back", bal.Balance)
	}
	if w.provider.Items()[0].Status != "canceled" {
		t.Errorf("the label at Melhor Envio is %q", w.provider.Items()[0].Status)
	}
	if recs, err := w.svc.BuyLabel(w.as(w.admin), req); err != nil || len(recs) != 1 || recs[0].ID == rec.ID {
		t.Errorf("buying again after cancelling = %v, %v, want a new label", recs, err)
	}
}

func TestCancelLabel_FromTheCartRemovesTheItem(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.setup()
	req := w.labelRequest(w.sedex())
	w.provider.SetBalance(brl(1))
	_, _ = w.svc.BuyLabel(w.as(w.admin), req)
	id := w.shipments(req.Order)[0].ID()
	if _, err := w.svc.CancelLabel(w.as(w.admin), req.Order, id); err != nil {
		t.Fatal(err)
	}
	if len(w.provider.Items()) != 0 {
		t.Errorf("cart items = %+v, want none", w.provider.Items())
	}
	if w.provider.Calls("Cancel") != 0 {
		t.Error("an unpaid item was cancelled instead of removed")
	}
}

func TestCancelLabel_ADraftWhoseCartAnswerWasLost(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.setup()
	req := w.labelRequest(w.sedex())
	w.provider.LoseAnswer("AddToCart", errLost)
	_, _ = w.svc.BuyLabel(w.as(w.admin), req)
	id := w.shipments(req.Order)[0].ID()
	if _, err := w.svc.CancelLabel(w.as(w.admin), req.Order, id); err != nil {
		t.Fatal(err)
	}
	if len(w.provider.Items()) != 0 {
		t.Error("the cart item whose answer was lost is still in the cart")
	}
}

func TestCancelLabel_APaidCartItemIsCancelledNotRemoved(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.setup()
	req := w.labelRequest(w.sedex())
	w.provider.LoseAnswer("Checkout", errLost)
	_, _ = w.svc.BuyLabel(w.as(w.admin), req)
	id := w.shipments(req.Order)[0].ID() // still "cart" here, though Melhor Envio took the money
	if _, err := w.svc.CancelLabel(w.as(w.admin), req.Order, id); err != nil {
		t.Fatal(err)
	}
	if bal, _ := w.svc.Connection(w.as(w.owner)); bal.Balance.Cents() != 100000 {
		t.Errorf("balance = %v, want the money back", bal.Balance)
	}
}

func TestCancelLabel_PostedIsRefusedAndNothingIsCalled(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.setup()
	req, rec := w.bought(w.sedex())
	w.postAndApply(rec, "AA123456789BR")
	_, err := w.svc.CancelLabel(w.as(w.admin), req.Order, rec.ID)
	isErr(t, err, shipping.ErrShipmentState)
	if w.provider.Calls("Cancel") != 0 {
		t.Error("a posted label was cancelled at Melhor Envio")
	}
}

func TestCancelLabel_NeedsAConnection(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.setup()
	req, rec := w.bought(w.sedex())
	if err := w.svc.Disconnect(w.as(w.owner)); err != nil {
		t.Fatal(err)
	}
	_, err := w.svc.CancelLabel(w.as(w.admin), req.Order, rec.ID)
	isErr(t, err, appshipping.ErrNotConnected)
	if got := states(w.shipments(req.Order))[0]; got != shipping.StateGenerated {
		t.Errorf("state = %s: a refused cancel must change nothing", got)
	}
}

func TestPrintLabel(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.setup()
	req, rec := w.bought(w.sedex())
	if _, err := w.svc.PrintLabel(w.as(w.viewer), req.Order, rec.ID); !isForbidden(err) {
		t.Errorf("viewer PrintLabel = %v, want forbidden", err)
	}
	url, err := w.svc.PrintLabel(w.as(w.staff), req.Order, rec.ID)
	if err != nil || url == "" {
		t.Fatalf("PrintLabel = %q, %v: staff holds order:write", url, err)
	}
	if _, err := w.svc.PrintLabel(w.as(w.staff), shared.OrderID(w.ids.NewID()), rec.ID); !isMatch(err, shared.ErrNotFound) {
		t.Errorf("another order's shipment = %v, want ErrNotFound", err)
	}
	typed := w.typed(req.Order, "AA123456789BR")
	if _, err := w.svc.PrintLabel(w.as(w.staff), req.Order, typed.ID); !isMatch(err, shipping.ErrNotLabel) {
		t.Errorf("printing a typed code = %v, want ErrNotLabel", err)
	}
	w.provider.SetBalance(brl(1))
	req2 := w.labelRequest(w.sedex())
	_, _ = w.svc.BuyLabel(w.as(w.admin), req2)
	id := w.shipments(req2.Order)[0].ID()
	if _, err := w.svc.PrintLabel(w.as(w.staff), req2.Order, id); !isMatch(err, appshipping.ErrLabelState) {
		t.Errorf("printing a label still in the cart = %v, want ErrLabelState", err)
	}
	if err := w.svc.Disconnect(w.as(w.owner)); err != nil {
		t.Fatal(err)
	}
	if _, err := w.svc.PrintLabel(w.as(w.staff), req.Order, rec.ID); !isMatch(err, appshipping.ErrNotConnected) {
		t.Errorf("printing with no connection = %v, want ErrNotConnected", err)
	}
}

func TestRecordTyped_AndRemove(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	order := shared.OrderID(w.ids.NewID())
	ref, err := shipping.NewTrackingRef("jadlog", "", "jad12345")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := w.svc.RecordTyped(w.as(w.viewer), appshipping.TypedInput{Order: order, Ref: ref}); !isForbidden(err) {
		t.Errorf("viewer RecordTyped = %v, want forbidden", err)
	}
	rec := w.typed(order, "AA123456789BR")
	if rec.Kind != shipping.ShipmentTyped || rec.State != shipping.StatePosted || rec.Ref.Code() != "AA123456789BR" || !rec.PostedAt.Equal(start) {
		t.Errorf("typed shipment = %+v", rec)
	}
	if err := w.svc.RemoveTyped(w.as(w.viewer), order, rec.ID); !isForbidden(err) {
		t.Errorf("viewer RemoveTyped = %v, want forbidden", err)
	}
	if err := w.svc.RemoveTyped(w.as(w.staff), shared.OrderID(w.ids.NewID()), rec.ID); !isMatch(err, shared.ErrNotFound) {
		t.Errorf("another order's shipment = %v, want ErrNotFound", err)
	}
	if err := w.svc.RemoveTyped(w.as(w.staff), order, rec.ID); err != nil {
		t.Fatal(err)
	}
	if len(w.shipments(order)) != 0 {
		t.Error("the typed code is still there")
	}
	w.setup()
	req, label := w.bought(w.sedex())
	if err := w.svc.RemoveTyped(w.as(w.staff), req.Order, label.ID); !isMatch(err, shipping.ErrNotTyped) {
		t.Errorf("removing a bought label = %v, want ErrNotTyped", err)
	}
}

func TestRecordTyped_JoinsTheCallersTransaction(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	order := shared.OrderID(w.ids.NewID())
	ref, _ := shipping.NewTrackingRef("correios", "", "AA123456789BR")
	ctx := w.as(w.staff)
	err := w.tx.WithinTx(ctx, func(ctx context.Context) error {
		if _, err := w.svc.RecordTyped(ctx, appshipping.TypedInput{Order: order, Ref: ref}); err != nil {
			return err
		}
		return context.Canceled // the order's hand-over failed
	})
	if err == nil {
		t.Fatal("the outer transaction did not fail")
	}
	if len(w.shipments(order)) != 0 {
		t.Error("the typed code survived the failed hand-over")
	}
}

func TestShipment_OfAnotherOrderIsNotFound(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	order := shared.OrderID(w.ids.NewID())
	rec := w.typed(order, "AA123456789BR")
	got, err := w.svc.Shipment(w.as(w.viewer), order, rec.ID)
	if err != nil || got.ID != rec.ID {
		t.Errorf("Shipment = %+v, %v", got, err)
	}
	if _, err := w.svc.Shipment(w.as(w.viewer), shared.OrderID(w.ids.NewID()), rec.ID); !isMatch(err, shared.ErrNotFound) {
		t.Errorf("another order = %v, want ErrNotFound", err)
	}
	if _, err := w.svc.Shipment(w.as(w.viewer), order, shared.ShipmentID(w.ids.NewID())); !isMatch(err, shared.ErrNotFound) {
		t.Errorf("an unknown id = %v, want ErrNotFound", err)
	}
	if _, err := w.svc.Shipment(context.Background(), order, rec.ID); err == nil {
		t.Error("an anonymous caller read a shipment")
	}
}

func TestOrderShipments_TheLabelCostIsTheOwnersOnly(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.setup()
	req, _ := w.bought(w.pac())
	w.typed(req.Order, "AA123456789BR")
	owner, err := w.svc.OrderShipments(w.as(w.owner), req.Order)
	if err != nil || len(owner.Shipments) != 3 {
		t.Fatalf("owner view = %+v, %v", owner, err)
	}
	if owner.LabelCostTotal == nil || owner.LabelCostTotal.Cents() != 3000 || owner.Shipments[0].LabelCost == nil {
		t.Errorf("owner total = %v, first cost = %v, want R$ 30,00 and a cost per label", owner.LabelCostTotal, owner.Shipments[0].LabelCost)
	}
	if owner.Connection.State != appshipping.StateConnected {
		t.Errorf("connection = %+v", owner.Connection)
	}
	for name, p := range map[string]shared.Principal{"admin": w.admin, "staff": w.staff, "viewer": w.viewer} {
		v, err := w.svc.OrderShipments(w.as(p), req.Order)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if v.LabelCostTotal != nil {
			t.Errorf("%s sees the label cost total", name)
		}
		for _, sh := range v.Shipments {
			if sh.LabelCost != nil || sh.Record.LabelCost != nil {
				t.Errorf("%s sees a label cost on %s", name, sh.Record.ID)
			}
		}
	}
	var typedView *appshipping.ShipmentView
	for i := range owner.Shipments {
		if owner.Shipments[i].Record.Kind == shipping.ShipmentTyped {
			typedView = &owner.Shipments[i]
		}
	}
	if typedView == nil || typedView.Site == "" || typedView.LabelCost != nil {
		t.Errorf("typed shipment view = %+v, want the carrier's page and no label cost", typedView)
	}
	if _, err := w.svc.OrderShipments(context.Background(), req.Order); err == nil {
		t.Error("an anonymous caller read shipments")
	}
}

func TestClientShipments_CarrierCodeAndClientEventsOnly(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.setup()
	req, rec := w.bought(w.sedex())
	w.postAndApply(rec, "AA123456789BR")
	w.deliverAndApply(rec)
	account := shared.ClientAccountID(w.ids.NewID())
	w.store.LinkClientOrder(req.Order, account)
	client, _ := shared.NewClientPrincipal(account)

	ctxClient := w.as(client)
	got, err := w.svc.ClientShipments(ctxClient, req.Order)
	if err != nil || len(got) != 1 {
		t.Fatalf("client area = %+v, %v", got, err)
	}
	s := got[0]
	if s.Code != "AA123456789BR" || s.CarrierName != "Correios" || s.State != shipping.StateDelivered || len(s.Events) != 2 {
		t.Errorf("client shipment = %+v", s)
	}
	fromPage, err := w.svc.ClientShipments(w.page(), req.Order)
	if err != nil || len(fromPage) != 1 {
		t.Errorf("store page = %+v, %v", fromPage, err)
	}
	if _, err := w.svc.ClientShipments(w.as(w.owner), req.Order); err == nil {
		t.Error("staff read the client view")
	}
	otherAccount, _ := shared.NewClientPrincipal(shared.ClientAccountID(w.ids.NewID()))
	if got, err := w.svc.ClientShipments(w.as(otherAccount), req.Order); err != nil || len(got) != 0 {
		t.Errorf("another client = %+v, %v, want none", got, err)
	}
	// Rule 7: the client type has no field that could carry staff-only data.
	banned := []string{"Cost", "Provider", "Protocol", "Lease", "Created", "Service", "Volume"}
	typ := reflect.TypeOf(appshipping.ClientShipment{})
	for i := range typ.NumField() {
		for _, b := range banned {
			if name := typ.Field(i).Name; name == b || name == "Label"+b {
				if name != "ServiceName" {
					t.Errorf("ClientShipment has the field %s", name)
				}
			}
		}
	}
	ev := reflect.TypeOf(appshipping.ClientEvent{})
	if ev.NumField() != 2 {
		t.Errorf("ClientEvent has %d fields, want kind and time only", ev.NumField())
	}
}

func TestClientShipments_HidesCancelledEventsWhateverTheRepositoryReturned(t *testing.T) {
	t.Parallel()
	w := newWorldWith(t, func(d *appshipping.Deps) { d.ClientReads = staffNoise{} })
	got, err := w.svc.ClientShipments(w.page(), shared.OrderID(w.ids.NewID()))
	if err != nil || len(got) != 1 || len(got[0].Events) != 1 || got[0].Events[0].Kind != shipping.EventPosted {
		t.Errorf("client shipments = %+v, %v, want the cancelled event dropped", got, err)
	}
}

// staffNoise returns a client view with an event a client may not see.
type staffNoise struct{}

func (staffNoise) ByOrder(context.Context, shared.OrderID) ([]appshipping.ClientShipment, error) {
	at := start.Add(time.Hour)
	return []appshipping.ClientShipment{{Events: []appshipping.ClientEvent{
		{Kind: shipping.EventPosted, At: at}, {Kind: shipping.EventCancelled, At: at},
	}}}, nil
}
