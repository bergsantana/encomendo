package order_test

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	apporder "github.com/bergsantana/encomendo/backend/internal/app/order"
	"github.com/bergsantana/encomendo/backend/internal/app/shared/authz"
	"github.com/bergsantana/encomendo/backend/internal/domain/order"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
	"github.com/bergsantana/encomendo/backend/internal/domain/shipping"
)

// The store page's frete (ADR 0038): the client picks an option, the server
// prices it, and the page never learns the provider's state.

var manaus = order.DeliveryAddress{CEP: "69057000", Street: "Rua B", Number: "12", City: "Manaus", State: "AM"}

// storeShipHarness is the store harness with the banco's package set and
// options on offer.
func storeShipHarness(t *testing.T, opts ...shipping.Option) *harness {
	t.Helper()
	h := storeHarness(t)
	h.offer(t, shipping.ProviderOK, opts...)
	return h
}

func (h *harness) pick(id shipping.OptionID) *apporder.StoreShippingPick {
	return &apporder.StoreShippingPick{PostalCode: "69057-000", Option: id}
}

// deliveryIn is the checkout of one banco as a delivery taking option id, as
// the quote showed it.
func (h *harness) deliveryIn(t *testing.T, id shipping.OptionID) apporder.StorePlaceInput {
	t.Helper()
	q, err := h.svc.Storefront().Quote(h.page(), apporder.StoreQuoteInput{Lines: h.cart(1), Handover: order.HandoverDelivery, Shipping: h.pick(id)})
	if err != nil {
		t.Fatalf("Quote: %v", err)
	}
	addr := manaus
	return apporder.StorePlaceInput{
		Lines: h.cart(1), Handover: order.HandoverDelivery, Address: &addr, ShippingOption: id,
		Contact:  apporder.ContactInput{Document: typedCPF, Name: "Maria Souza", Phone: "5592999990000", Email: "maria@example.com"},
		Expected: apporder.ExpectedQuote{TotalCents: q.Total.Cents(), ReadyBy: q.ReadyBy}, Idempotency: h.key(),
	}
}

func TestStoreShippingQuote_ViewHidesProviderDetails(t *testing.T) {
	t.Parallel()
	sedex := (&harness{}).meOption(t, "3", shipping.CarrierCorreios, "SEDEX", 2_500, 2)
	h := storeShipHarness(t, sedex)
	local := h.ruleOption(t, "Entrega local", 0, 0)
	local.Free = true
	h.shipping.SetQuote(shipping.QuoteResult{Options: []shipping.Option{local, sedex}, Provider: shipping.ProviderUnavailable, Missing: []string{"Banco de couro"}, HasTable: true})

	v, err := h.svc.Storefront().ShippingQuote(h.page(), apporder.StoreShippingInput{Lines: h.cart(2), PostalCode: "69057-000"})
	if err != nil {
		t.Fatal(err)
	}
	if len(v.Options) != 2 || v.ToAgree || !v.CarrierFailed {
		t.Fatalf("view = %+v, want two options and the carriers failed", v)
	}
	if o := v.Options[0]; o.ID != local.ID || o.Name != "Entrega local" || !o.Free || o.Price.Cents() != 0 {
		t.Errorf("rule option = %+v", o)
	}
	if o := v.Options[1]; o.Name != "Correios SEDEX" || o.Price.Cents() != 2_500 || o.Days != 2 {
		t.Errorf("carrier option = %+v", o)
	}
	b, _ := json.Marshal(v)
	for _, leak := range []string{"Banco de couro", "Package", "Missing", "unavailable", "Service"} {
		if strings.Contains(string(b), leak) {
			t.Errorf("the client's answer holds %q: %s", leak, b)
		}
	}
	got := h.shipping.Quotes()[0]
	if !got.Store || got.PostalCode != "69057000" || got.Cart.Value.Cents() != 200_000 || got.Cart.Parcels[0].Package == nil {
		t.Errorf("shipping got %+v", got)
	}

	// No option at all: a combinar. Busy counts as the carriers failing.
	h.shipping.SetQuote(shipping.QuoteResult{Provider: shipping.ProviderBusy})
	if v, _ := h.svc.Storefront().ShippingQuote(h.page(), apporder.StoreShippingInput{Lines: h.cart(1), PostalCode: "69057000"}); !v.ToAgree || !v.CarrierFailed {
		t.Errorf("busy with no table: %+v", v)
	}
	h.shipping.SetQuote(shipping.QuoteResult{Provider: shipping.ProviderNotConnected})
	if v, _ := h.svc.Storefront().ShippingQuote(h.page(), apporder.StoreShippingInput{Lines: h.cart(1), PostalCode: "69057000"}); !v.ToAgree || v.CarrierFailed {
		t.Errorf("not connected: %+v, want to agree and no failure shown", v)
	}
}

func TestStoreShippingQuote_Refusals(t *testing.T) {
	t.Parallel()
	h := storeShipHarness(t)
	in := apporder.StoreShippingInput{Lines: h.cart(1), PostalCode: "69057000"}
	sf := h.svc.Storefront()
	for name, ctx := range map[string]context.Context{"staff": h.owner(t), "client": clientArea(t, h.account()), "none": context.Background()} {
		if _, err := sf.ShippingQuote(ctx, in); err == nil {
			t.Errorf("%s: a non store page caller was answered", name)
		}
	}
	if _, err := sf.ShippingQuote(h.owner(t), in); !errors.Is(err, authz.ErrNotStore) {
		t.Errorf("staff: err = %v, want ErrNotStore", err)
	}
	if _, err := sf.ShippingQuote(h.page(), apporder.StoreShippingInput{Lines: h.cart(1), PostalCode: "123"}); !hasField(err, "postalCode") {
		t.Errorf("bad CEP: err = %v", err)
	}
	unpublished := h.addTampa(t)
	if _, err := sf.ShippingQuote(h.page(), apporder.StoreShippingInput{Lines: []apporder.LineRequest{{Item: unpublished, Quantity: 1}}, PostalCode: "69057000"}); err == nil {
		t.Error("an item not on the page was quoted")
	}
	if n := len(h.shipping.Quotes()); n != 0 {
		t.Errorf("%d refused calls spent the provider's budget", n)
	}
}

func TestStoreQuote_WithAnOptionAddsTheFreightButNotToTheSinal(t *testing.T) {
	t.Parallel()
	sedex := (&harness{}).meOption(t, "3", shipping.CarrierCorreios, "SEDEX", 2_500, 2)
	h := storeShipHarness(t, sedex)
	sf := h.svc.Storefront()
	q, err := sf.Quote(h.page(), apporder.StoreQuoteInput{Lines: h.cart(1), Handover: order.HandoverDelivery, Shipping: h.pick(sedex.ID)})
	if err != nil {
		t.Fatal(err)
	}
	if q.Total.Cents() != 102_500 || q.Freight.Cents() != 2_500 || q.Deposit.Cents() != 50_000 || q.FreightToAgree || q.ShippingGone {
		t.Errorf("quote = total %v freight %v deposit %v toAgree %v gone %v", q.Total, q.Freight, q.Deposit, q.FreightToAgree, q.ShippingGone)
	}
	if q.Shipping == nil || q.Shipping.Name != "Correios SEDEX" || q.Shipping.Days != 2 {
		t.Errorf("choice = %+v", q.Shipping)
	}
	// Delivery with no option chosen yet: to agree, out of the total.
	none, err := sf.Quote(h.page(), apporder.StoreQuoteInput{Lines: h.cart(1), Handover: order.HandoverDelivery})
	if err != nil || !none.FreightToAgree || none.Total.Cents() != 100_000 || none.Shipping != nil {
		t.Errorf("no pick: %+v %v", none, err)
	}
	// The option is gone: the page is told, and asks again.
	gone, err := sf.Quote(h.page(), apporder.StoreQuoteInput{Lines: h.cart(1), Handover: order.HandoverDelivery, Shipping: h.pick(shipping.MelhorEnvioOptionID("9"))})
	if err != nil || !gone.ShippingGone || gone.Total.Cents() != 100_000 || gone.Shipping != nil || !gone.FreightToAgree {
		t.Errorf("gone: %+v %v", gone, err)
	}
	// A pickup ignores a pick left over from a delivery.
	pickup, err := sf.Quote(h.page(), apporder.StoreQuoteInput{Lines: h.cart(1), Handover: order.HandoverPickup, Shipping: h.pick(sedex.ID)})
	if err != nil || pickup.Total.Cents() != 100_000 || pickup.Shipping != nil || pickup.FreightToAgree {
		t.Errorf("pickup: %+v %v", pickup, err)
	}
	if _, err := sf.Quote(h.page(), apporder.StoreQuoteInput{Lines: h.cart(1), Handover: order.HandoverDelivery,
		Shipping: &apporder.StoreShippingPick{PostalCode: "12", Option: sedex.ID}}); !hasField(err, "shipping.postalCode") {
		t.Errorf("bad CEP: err = %v", err)
	}
}

func TestPlace_WithOption(t *testing.T) {
	t.Parallel()
	sedex := (&harness{}).meOption(t, "3", shipping.CarrierCorreios, "SEDEX", 2_500, 2)
	h := storeShipHarness(t, sedex)
	placed, err := h.svc.Storefront().Place(h.page(), h.deliveryIn(t, sedex.ID))
	if err != nil {
		t.Fatal(err)
	}
	if placed.Total.Cents() != 102_500 || placed.Freight.Cents() != 2_500 || placed.Deposit.Cents() != 50_000 || placed.Handover != order.HandoverDelivery ||
		placed.Shipping == nil || placed.Shipping.Name != "Correios SEDEX" || placed.Shipping.Days != 2 {
		t.Fatalf("placed = %+v", placed)
	}
	// The team sees the frete and the choice; the sinal leaves the frete out.
	v, err := h.svc.Get(h.owner(t), h.orderNumbered(t, placed.Number))
	if err != nil {
		t.Fatal(err)
	}
	if v.Freight.Cents() != 2_500 || v.Shipping == nil || v.Shipping.Price.Cents() != 2_500 || v.Shipping.Stale || v.Origin != order.OriginStore ||
		v.DepositDue.Cents() != 50_000 {
		t.Errorf("order = freight %v choice %+v origin %s deposit %v", v.Freight, v.Shipping, v.Origin, v.DepositDue)
	}
	// A replay answers the same freight, from the order.
	in := h.deliveryIn(t, sedex.ID)
	first, err := h.svc.Storefront().Place(h.page(), in)
	if err != nil {
		t.Fatal(err)
	}
	again, err := h.svc.Storefront().Place(h.page(), in)
	if err != nil || !again.Replayed || again.Number != first.Number || again.Freight != first.Freight || again.Shipping == nil || again.Shipping.Name != "Correios SEDEX" {
		t.Errorf("replay = %+v %v", again, err)
	}
}

func TestPlace_OptionGone(t *testing.T) {
	t.Parallel()
	sedex := (&harness{}).meOption(t, "3", shipping.CarrierCorreios, "SEDEX", 2_500, 2)
	h := storeShipHarness(t, sedex)
	in := h.deliveryIn(t, sedex.ID)
	in.ShippingOption = shipping.MelhorEnvioOptionID("9")
	if _, err := h.svc.Storefront().Place(h.page(), in); !errors.Is(err, apporder.ErrShippingOptionGone) || !errors.Is(err, shared.ErrConflict) {
		t.Errorf("err = %v, want ErrShippingOptionGone", err)
	}
	if list, _ := h.svc.List(h.owner(t), apporder.ListFilter{Scope: apporder.ScopeAll}, shared.PageRequest{}); len(list.Items) != 0 {
		t.Errorf("%d orders saved", len(list.Items))
	}
}

func TestPlace_DeliveryWithoutOptionWhenOptionsExist(t *testing.T) {
	t.Parallel()
	sedex := (&harness{}).meOption(t, "3", shipping.CarrierCorreios, "SEDEX", 2_500, 2)
	h := storeShipHarness(t, sedex)
	in := h.deliveryIn(t, sedex.ID)
	in.ShippingOption = ""
	_, err := h.svc.Storefront().Place(h.page(), in)
	var ve *shared.ValidationError
	if !errors.As(err, &ve) || !hasField(err, "shippingOptionId") || ve.Fields[0].Message != "Escolha uma opção de frete." {
		t.Errorf("err = %v, want 'Escolha uma opção de frete.'", err)
	}
	// A pickup takes no option.
	pick := h.placeIn(h.page(), t, h.cart(1), func(in *apporder.StorePlaceInput) { in.ShippingOption = sedex.ID })
	if _, err := h.svc.Storefront().Place(h.page(), pick); !hasField(err, "shippingOptionId") {
		t.Errorf("pickup with an option: err = %v", err)
	}
}

func TestPlace_ToAgreeWithoutSources(t *testing.T) {
	t.Parallel()
	h := storeShipHarness(t) // no option at all
	in := h.deliveryIn(t, "")
	placed, err := h.svc.Storefront().Place(h.page(), in)
	if err != nil {
		t.Fatal(err)
	}
	if placed.Freight.Cents() != 0 || placed.Shipping != nil || placed.Handover != order.HandoverDelivery || placed.Total.Cents() != 100_000 {
		t.Errorf("placed = %+v, want the frete to agree", placed)
	}
	v, err := h.svc.Get(h.owner(t), h.orderNumbered(t, placed.Number))
	if err != nil || v.Shipping != nil || !v.Freight.IsZero() {
		t.Errorf("order = %+v %v", v.Shipping, err)
	}
}

func TestPlace_PriceMovedIsQuoteChanged(t *testing.T) {
	t.Parallel()
	sedex := (&harness{}).meOption(t, "3", shipping.CarrierCorreios, "SEDEX", 2_500, 2)
	h := storeShipHarness(t, sedex)
	in := h.deliveryIn(t, sedex.ID)
	dearer := sedex
	dearer.Price = brl(t, 3_100)
	h.shipping.SetQuote(shipping.QuoteResult{Options: []shipping.Option{dearer}, Provider: shipping.ProviderOK, HasTable: true})
	_, err := h.svc.Storefront().Place(h.page(), in)
	var changed *apporder.QuoteChangedError
	if !errors.As(err, &changed) || !errors.Is(err, apporder.ErrQuoteChanged) {
		t.Fatalf("err = %v, want *QuoteChangedError", err)
	}
	if changed.Quote.Freight.Cents() != 3_100 || changed.Quote.Total.Cents() != 103_100 || changed.Quote.Shipping == nil || changed.Quote.Deposit.Cents() != 50_000 {
		t.Errorf("new quote = %+v", changed.Quote)
	}
	if list, _ := h.svc.List(h.owner(t), apporder.ListFilter{Scope: apporder.ScopeAll}, shared.PageRequest{}); len(list.Items) != 0 {
		t.Errorf("%d orders saved", len(list.Items))
	}
}

// H1: the UF is the CEP's. A store page order whose state is not its CEP's is
// refused, whatever the quote said.
func TestPlace_StateMustMatchTheCEP(t *testing.T) {
	t.Parallel()
	sedex := (&harness{}).meOption(t, "3", shipping.CarrierCorreios, "SEDEX", 2_500, 2)
	h := storeShipHarness(t, sedex)
	in := h.deliveryIn(t, sedex.ID)
	wrong := manaus
	wrong.State = "SP"
	in.Address = &wrong
	if _, err := h.svc.Storefront().Place(h.page(), in); !hasField(err, "address.state") {
		t.Errorf("err = %v, want address.state", err)
	}
	// The same CEP in the table's own UF still places.
	if _, err := h.svc.Storefront().Place(h.page(), h.deliveryIn(t, sedex.ID)); err != nil {
		t.Errorf("a matching state: %v", err)
	}
}

// The staff screens may adjust a quoted frete; the store page never does.
func TestPlace_FreightIsAlwaysTheOptionsPrice(t *testing.T) {
	t.Parallel()
	h := storeShipHarness(t)
	local := h.ruleOption(t, "Entrega local", 1_000, 1)
	h.offer(t, shipping.ProviderOK, local)
	placed, err := h.svc.Storefront().Place(h.page(), h.deliveryIn(t, local.ID))
	if err != nil || placed.Freight.Cents() != 1_000 || placed.Shipping == nil || placed.Shipping.Name != "Entrega local" {
		t.Fatalf("placed = %+v %v", placed, err)
	}
}

func TestTrack_ShowsShipmentsNeverCost(t *testing.T) {
	t.Parallel()
	sedex := (&harness{}).meOption(t, "3", shipping.CarrierCorreios, "SEDEX", 2_500, 2)
	h := storeShipHarness(t, sedex)
	placed, err := h.svc.Storefront().Place(h.page(), h.deliveryIn(t, sedex.ID))
	if err != nil {
		t.Fatal(err)
	}
	id := h.orderNumbered(t, placed.Number)
	at := time.Date(2026, 12, 2, 10, 0, 0, 0, time.UTC)
	h.shipping.SetClientShipments(id,
		apporder.ClientShipmentRecord{Carrier: shipping.CarrierCorreios, CarrierName: "Correios", ServiceName: "SEDEX", State: shipping.StateGenerated},
		apporder.ClientShipmentRecord{
			Carrier: shipping.CarrierCorreios, CarrierName: "Correios", ServiceName: "SEDEX", Code: "AA123456789BR", State: shipping.StatePosted, PostedAt: at,
			Events: []apporder.ClientEventRecord{{Kind: shipping.EventPosted, At: at}, {Kind: shipping.EventCancelled, At: at}},
		},
		apporder.ClientShipmentRecord{Carrier: shipping.CarrierCorreios, CarrierName: "Correios", State: shipping.StateCancelled},
	)
	token := tokenOf(t, placed.TrackingURL)
	v, err := h.svc.Storefront().Track(h.page(), token)
	if err != nil {
		t.Fatal(err)
	}
	if v.Freight.Cents() != 2_500 || v.Shipping == nil || v.Shipping.Name != "Correios SEDEX" || v.Total.Cents() != 102_500 || v.DepositDue.Cents() != 50_000 {
		t.Errorf("order = freight %v choice %+v total %v deposit %v", v.Freight, v.Shipping, v.Total, v.DepositDue)
	}
	if len(v.Shipments) != 2 {
		t.Fatalf("shipments = %+v, want the prepared and the posted one, not the cancelled", v.Shipments)
	}
	prepared, posted := v.Shipments[0], v.Shipments[1]
	if prepared.State != apporder.ShipmentPrepared || prepared.Code != "" || prepared.Site != "" {
		t.Errorf("prepared = %+v", prepared)
	}
	site, withCode := shipping.CarrierCorreios.Site("AA123456789BR")
	if posted.State != apporder.ShipmentPosted || posted.Code != "AA123456789BR" || posted.Site != site || posted.SiteWithCode != withCode ||
		posted.PostedAt == nil || len(posted.Events) != 1 || posted.Events[0].Kind != shipping.EventPosted {
		t.Errorf("posted = %+v, want the code, the site and only the client's events", posted)
	}
	b, _ := json.Marshal(v)
	for _, leak := range []string{`"cancelled"`, "LabelCost", "Provider", "Protocol"} {
		if strings.Contains(string(b), leak) {
			t.Errorf("the tracking answer holds %q: %s", leak, b)
		}
	}
	// The tracking page leaves the order's id out, as before.
	if !v.ID.IsZero() {
		t.Error("the tracking page carries the order id")
	}
	// Minhas encomendas reads the same shipments, in a client scope.
	account := h.account()
	if _, err := h.svc.Storefront().Claim(h.pageAs(t, account), token); err != nil {
		t.Fatal(err)
	}
	mine, err := h.svc.MyOrder(clientArea(t, account), id)
	if err != nil || len(mine.Shipments) != 2 || mine.Freight.Cents() != 2_500 {
		t.Errorf("MyOrder = %+v %v", mine, err)
	}
}

func TestClientShipments_StatesAndFailures(t *testing.T) {
	t.Parallel()
	sedex := (&harness{}).meOption(t, "3", shipping.CarrierCorreios, "SEDEX", 2_500, 2)
	h := storeShipHarness(t, sedex)
	placed, err := h.svc.Storefront().Place(h.page(), h.deliveryIn(t, sedex.ID))
	if err != nil {
		t.Fatal(err)
	}
	id := h.orderNumbered(t, placed.Number)
	at := time.Date(2026, 12, 2, 10, 0, 0, 0, time.UTC)
	rec := func(state shipping.ShipmentState) apporder.ClientShipmentRecord {
		return apporder.ClientShipmentRecord{Carrier: shipping.CarrierJadlog, CarrierName: "Jadlog", Code: "JD-1234", State: state, DeliveredAt: at}
	}
	h.shipping.SetClientShipments(id, rec(shipping.StateDraft), rec(shipping.StateCart), rec(shipping.StatePaid), rec(shipping.StateDelivered),
		rec(shipping.StateUndelivered))
	v, err := h.svc.Storefront().Track(h.page(), tokenOf(t, placed.TrackingURL))
	if err != nil || len(v.Shipments) != 2 || v.Shipments[0].State != apporder.ShipmentDelivered || v.Shipments[1].State != apporder.ShipmentUndelivered ||
		v.Shipments[0].DeliveredAt == nil {
		t.Fatalf("shipments = %+v %v, want only the delivered and the undelivered one", v.Shipments, err)
	}
	// The shipping context failing fails the answer: a client is never shown a half order.
	h.shipping.ClientErr = errors.New("boom")
	if _, err := h.svc.Storefront().Track(h.page(), tokenOf(t, placed.TrackingURL)); !errors.Is(err, h.shipping.ClientErr) {
		t.Errorf("err = %v, want the shipping context's", err)
	}
}

func TestPlace_ShippingFailuresAreNotHidden(t *testing.T) {
	t.Parallel()
	sedex := (&harness{}).meOption(t, "3", shipping.CarrierCorreios, "SEDEX", 2_500, 2)
	h := storeShipHarness(t, sedex)
	in := h.deliveryIn(t, "")
	h.shipping.QuoteErr = errors.New("boom")
	if _, err := h.svc.Storefront().Place(h.page(), in); !errors.Is(err, h.shipping.QuoteErr) {
		t.Errorf("Place with no option: err = %v, want the quote's", err)
	}
	if _, err := h.svc.Storefront().ShippingQuote(h.page(), apporder.StoreShippingInput{Lines: h.cart(1), PostalCode: "69057000"}); !errors.Is(err, h.shipping.QuoteErr) {
		t.Errorf("ShippingQuote: err = %v, want the quote's", err)
	}
	if _, err := h.svc.ShippingQuote(h.admin(t), apporder.ShippingQuoteInput{Lines: h.cart(1), PostalCode: "69057000"}); !errors.Is(err, h.shipping.QuoteErr) {
		t.Errorf("staff ShippingQuote: err = %v, want the quote's", err)
	}
}

func TestAdvance_TypedCodeFailureRollsTheMoveBack(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	sedex := h.meOption(t, "3", shipping.CarrierCorreios, "SEDEX", 2_500, 2)
	h.offer(t, shipping.ProviderOK, sedex)
	ready := h.readyForDelivery(t, sedex)
	v := h.payBy(h.staff(t), t, ready, order.PaymentBalance, ready.BalanceDue.Cents(), order.MethodPix)
	h.shipping.TypedErr = errors.New("boom")
	delivery := order.HandoverDelivery
	_, err := h.svc.Advance(h.admin(t), apporder.AdvanceInput{Order: v.ID, To: "delivered", Handover: &delivery, Version: v.Version,
		Shipment: &apporder.TrackingInput{Carrier: "correios", Code: "AA123456789BR"}})
	if !errors.Is(err, h.shipping.TypedErr) {
		t.Fatalf("err = %v", err)
	}
	if got, _ := h.svc.Get(h.staff(t), v.ID); got.Status.Key != v.Status.Key {
		t.Errorf("the order moved to %s although its code was not recorded", got.Status.Key)
	}
	var changed *apporder.ShippingQuoteChangedError
	if !errors.As(error(&apporder.ShippingQuoteChangedError{}), &changed) || changed.Error() == "" || (&apporder.QuoteChangedError{}).Error() == "" {
		t.Error("the quote-changed errors have no message")
	}
}
