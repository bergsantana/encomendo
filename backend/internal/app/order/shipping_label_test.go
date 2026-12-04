package order_test

import (
	"errors"
	"slices"
	"strings"
	"testing"

	apporder "github.com/bergsantana/encomendo/backend/internal/app/order"
	appshared "github.com/bergsantana/encomendo/backend/internal/app/shared"
	"github.com/bergsantana/encomendo/backend/internal/domain/order"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
	"github.com/bergsantana/encomendo/backend/internal/domain/shipping"
)

// validCPF is a CPF that passes the check digits.
const validCPF = "529.982.247-25"

// labelHarness is a harness with a ready delivery order taking a Melhor
// Envio option of carrier.
func labelHarness(t *testing.T, carrier shipping.Carrier) (*harness, apporder.View) {
	t.Helper()
	h := newHarness(t)
	opt := h.meOption(t, "3", carrier, "Serviço", 2_500, 2)
	h.offer(t, shipping.ProviderOK, opt)
	return h, h.readyForDelivery(t, opt)
}

func TestBuyLabel_Permissions(t *testing.T) {
	t.Parallel()
	h, v := labelHarness(t, shipping.CarrierCorreios)
	if _, err := h.svc.BuyLabel(h.staff(t), apporder.LabelInput{Order: v.ID, Idempotency: h.key()}); !errors.Is(err, shared.ErrForbidden) {
		t.Errorf("staff: err = %v, want forbidden", err)
	}
	if _, err := h.svc.BuyLabel(h.viewer(t), apporder.LabelInput{Order: v.ID, Idempotency: h.key()}); !errors.Is(err, shared.ErrForbidden) {
		t.Errorf("viewer: err = %v, want forbidden", err)
	}
	if n := len(h.shipping.LabelRequests()); n != 0 {
		t.Fatalf("a refused role reached the shipping context %d times", n)
	}
	got, err := h.svc.BuyLabel(h.admin(t), apporder.LabelInput{Order: v.ID, Idempotency: h.key()})
	if err != nil || len(got.Shipments) != 1 {
		t.Fatalf("admin: %+v %v", got, err)
	}
	if _, err := h.svc.BuyLabel(h.owner(t), apporder.LabelInput{Order: v.ID, Idempotency: h.key()}); err != nil {
		t.Errorf("owner: %v", err)
	}
}

func TestBuyLabel_BuildsTheRequestFromTheOrder(t *testing.T) {
	t.Parallel()
	h, v := labelHarness(t, shipping.CarrierCorreios)
	key := "35210112345678000123550010000012341000012345"
	if _, err := h.svc.BuyLabel(h.admin(t), apporder.LabelInput{Order: v.ID, InvoiceKey: key, Idempotency: h.key()}); err != nil {
		t.Fatal(err)
	}
	reqs := h.shipping.LabelRequests()
	if len(reqs) != 1 {
		t.Fatalf("requests = %d", len(reqs))
	}
	r := reqs[0]
	if r.Order != v.ID || r.OrderNumber != v.Number || r.InvoiceKey != key || r.Value.Cents() != 100_000 || r.By.IsZero() {
		t.Errorf("request = %+v", r)
	}
	if r.Choice.Option.Service != "3" || r.Choice.PostalCode != "69057000" {
		t.Errorf("choice = %+v", r.Choice)
	}
	to := r.Recipient
	if to.Name != "João Pereira" || to.Phone != "5592981234567" || to.Address.PostalCode != "69057000" || to.Address.City != "Manaus" || to.Address.State != "AM" {
		t.Errorf("recipient = %+v", to)
	}
	// The order's own document goes with every label, whatever the carrier
	// (ADR 0042).
	if to.Document.Kind() != shipping.DocumentCPF || to.Document.Reveal() != "52998224725" {
		t.Errorf("recipient document = %s", to.Document.Kind())
	}
	if len(r.Parcels) != 1 || r.Parcels[0].Ref != "item:"+h.banco.String() || r.Parcels[0].Package == nil || r.Parcels[0].Value.Cents() != 100_000 {
		t.Errorf("parcels = %+v", r.Parcels)
	}
}

func TestBuyLabel_NotReadyOrNoMelhorEnvioChoice(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	sedex := h.meOption(t, "3", shipping.CarrierCorreios, "SEDEX", 2_500, 2)
	local := h.ruleOption(t, "Entrega local", 1_000, 1)
	h.offer(t, shipping.ProviderOK, sedex, local)
	ctx := h.admin(t)
	buy := func(v apporder.View) error {
		_, err := h.svc.BuyLabel(ctx, apporder.LabelInput{Order: v.ID, Idempotency: h.key()})
		return err
	}
	// Not ready yet.
	early := h.create(ctx, t, func(in *apporder.CreateInput) { in.Terms = h.toTerms(sedex.ID, 2_500) }).Order
	if err := buy(early); !errors.Is(err, apporder.ErrLabelNotAllowed) || !errors.Is(err, shared.ErrConflict) {
		t.Errorf("draft: err = %v", err)
	}
	// Ready, but the frete is the store's own table, a typed one, or a pickup.
	for name, terms := range map[string]apporder.TermsInput{
		"table option": h.toTerms(local.ID, 1_000),
		"typed frete":  {Handover: order.HandoverDelivery, Address: h.joao.Addresses[0].ID, FreightCents: ptr[int64](1_500)},
		"pickup":       {Handover: order.HandoverPickup},
	} {
		v := h.released(ctx, t, func(in *apporder.CreateInput) { in.Terms = terms })
		v = h.walk(ctx, t, v, "awaiting_deposit", "purchasing", "items_arriving")
		v = h.arrive(ctx, t, v)
		v = h.walk(ctx, t, v, "assembling", "ready")
		if err := buy(v); !errors.Is(err, apporder.ErrLabelNotAllowed) {
			t.Errorf("%s: err = %v, want ErrLabelNotAllowed", name, err)
		}
	}
	// Handed over: no longer ready.
	ready := h.readyForDelivery(t, sedex)
	done := h.payBy(ctx, t, ready, order.PaymentBalance, ready.BalanceDue.Cents(), order.MethodPix)
	delivery := order.HandoverDelivery
	done = h.advance(ctx, t, done, "delivered", &delivery)
	if err := buy(done); !errors.Is(err, apporder.ErrLabelNotAllowed) {
		t.Errorf("handed over: err = %v", err)
	}
	if n := len(h.shipping.LabelRequests()); n != 0 {
		t.Errorf("%d refused orders reached the shipping context", n)
	}
}

// An order made before ADR 0042 has no document of its own: the dialog's
// CPF is then asked when the carrier needs it.
func TestBuyLabel_DocumentAndInvoiceKey(t *testing.T) {
	t.Parallel()
	h, v := labelHarness(t, shipping.CarrierJadlog) // Jadlog asks for the recipient's CPF
	h.repo.DropDocument(h.store, v.ID)
	ctx := h.admin(t)
	buy := func(doc, key string) error {
		_, err := h.svc.BuyLabel(ctx, apporder.LabelInput{Order: v.ID, RecipientDocument: doc, InvoiceKey: key, Idempotency: h.key()})
		return err
	}
	err := buy("", "")
	var ve *shared.ValidationError
	if !errors.As(err, &ve) || ve.Fields[0].Field != "recipientDocument" || ve.Fields[0].Message != "Informe o CPF de quem recebe. Esta transportadora pede." {
		t.Errorf("no CPF: err = %v", err)
	}
	if err := buy("111.111.111-11", "123"); !hasField(err, "recipientDocument") || !hasField(err, "invoiceKey") {
		t.Errorf("bad CPF and key: err = %v, want both fields at once", err)
	}
	if n := len(h.shipping.LabelRequests()); n != 0 {
		t.Fatalf("%d refused requests reached the shipping context", n)
	}
	if err := buy(validCPF, ""); err != nil {
		t.Fatal(err)
	}
	r := h.shipping.LabelRequests()[0]
	if r.Recipient.Document.Reveal() != "52998224725" || r.InvoiceKey != "" {
		t.Errorf("recipient document %q key %q", r.Recipient.Document.Reveal(), r.InvoiceKey)
	}
	if strings.Contains(r.Recipient.Document.String(), "52998") {
		t.Error("the document prints in the clear")
	}

	// A carrier that does not ask for it never gets one.
	h2, v2 := labelHarness(t, shipping.CarrierCorreios)
	h2.repo.DropDocument(h2.store, v2.ID)
	if _, err := h2.svc.BuyLabel(h2.admin(t), apporder.LabelInput{Order: v2.ID, RecipientDocument: validCPF, Idempotency: h2.key()}); err != nil {
		t.Fatal(err)
	}
	if got := h2.shipping.LabelRequests()[0].Recipient.Document; !got.IsZero() {
		t.Error("a CPF typed for a carrier that does not need it was sent anyway")
	}
}

func TestBuyLabel_IdempotentReplay(t *testing.T) {
	t.Parallel()
	h, v := labelHarness(t, shipping.CarrierCorreios)
	ctx := h.admin(t)
	if _, err := h.svc.BuyLabel(ctx, apporder.LabelInput{Order: v.ID}); !errors.Is(err, apporder.ErrIdempotencyKeyRequired) {
		t.Errorf("no key: err = %v", err)
	}
	in := apporder.LabelInput{Order: v.ID, Idempotency: h.key()}
	if _, err := h.svc.BuyLabel(ctx, in); err != nil {
		t.Fatal(err)
	}
	// The same key again resumes: the shipping context is asked again (it
	// finds what it made), and nothing else is stored.
	if _, err := h.svc.BuyLabel(ctx, in); err != nil {
		t.Fatalf("replay: %v", err)
	}
	if n := len(h.shipping.LabelRequests()); n != 2 {
		t.Errorf("shipping asked %d times, want 2 (the replay resumes)", n)
	}
	other := h.readyForDelivery(t, h.meOption(t, "3", shipping.CarrierCorreios, "Serviço", 2_500, 2))
	if _, err := h.svc.BuyLabel(ctx, apporder.LabelInput{Order: other.ID, Idempotency: in.Idempotency}); !errors.Is(err, appshared.ErrIdempotencyKeyReused) {
		t.Errorf("another order with the key: err = %v, want reused", err)
	}
}

func TestBuyLabel_CostIsTheOwnersOnly(t *testing.T) {
	t.Parallel()
	h, v := labelHarness(t, shipping.CarrierCorreios)
	h.shipping.SetLabelCost(brl(t, 1_890))
	owner, err := h.svc.BuyLabel(h.owner(t), apporder.LabelInput{Order: v.ID, Idempotency: h.key()})
	if err != nil || owner.LabelCostTotal == nil || owner.LabelCostTotal.Cents() != 1_890 || owner.Shipments[0].Record.LabelCost == nil {
		t.Fatalf("owner: %+v %v", owner, err)
	}
	admin, err := h.svc.BuyLabel(h.admin(t), apporder.LabelInput{Order: v.ID, Idempotency: h.key()})
	if err != nil || admin.LabelCostTotal != nil || admin.Shipments[0].Record.LabelCost != nil {
		t.Errorf("admin sees the label cost: %+v %v", admin, err)
	}
}

func TestBuyLabel_ShippingErrorsPassThrough(t *testing.T) {
	t.Parallel()
	h, v := labelHarness(t, shipping.CarrierCorreios)
	boom := errors.New("no balance")
	h.shipping.LabelErr = boom
	if _, err := h.svc.BuyLabel(h.admin(t), apporder.LabelInput{Order: v.ID, Idempotency: h.key()}); !errors.Is(err, boom) {
		t.Errorf("err = %v, want the shipping context's", err)
	}
}

func TestHandOverByCarrier_System(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	sedex := h.meOption(t, "3", shipping.CarrierCorreios, "SEDEX", 2_500, 2)
	h.offer(t, shipping.ProviderOK, sedex)
	ref, err := shipping.NewTrackingRef("correios", "", "AA123456789BR")
	if err != nil {
		t.Fatal(err)
	}
	sys, ctx := h.orderSystem(t), asSystem(t, h.store)

	// The balance is paid: the system hands the order over, as "O sistema".
	paid := h.readyForDelivery(t, sedex)
	paid = h.payBy(h.staff(t), t, paid, order.PaymentBalance, paid.BalanceDue.Cents(), order.MethodPix)
	before := len(h.events.Names())
	if err := sys.HandOverByCarrier(ctx, h.store, paid.ID, ref, true); err != nil {
		t.Fatal(err)
	}
	got, err := h.svc.Get(h.staff(t), paid.ID)
	if err != nil || got.Status.Phase != "handed_over" || got.CarrierPostedAt != nil {
		t.Fatalf("handed over: status %+v posted %v err %v", got.Status, got.CarrierPostedAt, err)
	}
	if ev := h.newEvents(before); !slices.Contains(ev, "order.advanced") {
		t.Errorf("events = %v, want order.advanced", ev)
	}
	page, err := h.svc.History(h.staff(t), paid.ID, shared.PageRequest{})
	if err != nil || page.Items[0].Kind != order.HistoryStatus || page.Items[0].By != nil || page.Items[0].TrackingCode != "AA123456789BR" {
		t.Errorf("history = %+v %v, want the system's move with the code", page.Items, err)
	}
	// A redelivery changes nothing.
	again := len(h.events.Names())
	if err := sys.HandOverByCarrier(ctx, h.store, paid.ID, ref, true); err != nil || len(h.newEvents(again)) != 0 {
		t.Errorf("redelivery: %v, events %v", err, h.newEvents(again))
	}

	// The balance is still due: it is only noted, and Hoje shows it once.
	due := h.readyForDelivery(t, sedex)
	if err := sys.HandOverByCarrier(ctx, h.store, due.ID, ref, true); err != nil {
		t.Fatal(err)
	}
	noted, err := h.svc.Get(h.staff(t), due.ID)
	if err != nil || noted.Status.Key != due.Status.Key || noted.CarrierPostedAt == nil {
		t.Fatalf("noted: status %+v posted %v err %v", noted.Status, noted.CarrierPostedAt, err)
	}
	entries, _ := h.svc.History(h.staff(t), due.ID, shared.PageRequest{})
	count := func() int {
		n := 0
		for _, e := range entries.Items {
			if e.Kind == order.HistoryCarrierPosted {
				n++
			}
		}
		return n
	}
	if count() != 1 {
		t.Fatalf("carrier_posted entries = %d", count())
	}
	if err := sys.HandOverByCarrier(ctx, h.store, due.ID, ref, true); err != nil {
		t.Fatal(err)
	}
	if entries, _ = h.svc.History(h.staff(t), due.ID, shared.PageRequest{}); count() != 1 {
		t.Errorf("a second post wrote a second entry (%d)", count())
	}
	var need *apporder.NeedView
	today := h.needs(t)
	for i := range today.NeedsYou {
		if today.NeedsYou[i].Kind == apporder.NeedCarrierPosted {
			need = &today.NeedsYou[i]
		}
	}
	if need == nil || need.Order.ID != due.ID || need.Days != 0 {
		t.Fatalf("needs = %+v, want carrier_posted for the order", today.NeedsYou)
	}
	// Staff move it, and the entry leaves Hoje.
	pay := h.payBy(h.staff(t), t, noted, order.PaymentBalance, noted.BalanceDue.Cents(), order.MethodPix)
	delivery := order.HandoverDelivery
	h.advance(h.staff(t), t, pay, "delivered", &delivery)
	for _, n := range h.needs(t).NeedsYou {
		if n.Kind == apporder.NeedCarrierPosted {
			t.Errorf("a handed-over order is still in Hoje: %+v", n)
		}
	}
}

func TestHandOverByCarrier_UnconfirmedPickupAndForeignCallers(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	sedex := h.meOption(t, "3", shipping.CarrierCorreios, "SEDEX", 2_500, 2)
	h.offer(t, shipping.ProviderOK, sedex)
	ref, _ := shipping.NewTrackingRef("correios", "", "AA123456789BR")
	sys, ctx := h.orderSystem(t), asSystem(t, h.store)

	ready := h.readyForDelivery(t, sedex)
	ready = h.payBy(h.staff(t), t, ready, order.PaymentBalance, ready.BalanceDue.Cents(), order.MethodPix)
	// Melhor Envio did not confirm: the order never moves on that word.
	if err := sys.HandOverByCarrier(ctx, h.store, ready.ID, ref, false); err != nil {
		t.Fatal(err)
	}
	if got, _ := h.svc.Get(h.staff(t), ready.ID); got.Status.Key != ready.Status.Key {
		t.Errorf("an unconfirmed post moved the order to %s", got.Status.Key)
	}
	// A pickup has no label: nothing happens, and the event is not poisoned.
	pickup := h.released(h.staff(t), t, nil)
	if err := sys.HandOverByCarrier(ctx, h.store, pickup.ID, ref, true); err != nil {
		t.Errorf("pickup: %v", err)
	}
	// Only the store's own system principal.
	if err := sys.HandOverByCarrier(h.staff(t), h.store, ready.ID, ref, true); err == nil {
		t.Error("a staff caller handed an order over as the system")
	}
	if err := sys.HandOverByCarrier(asSystem(t, shared.TenantID(h.ids.NewID())), h.store, ready.ID, ref, true); err == nil {
		t.Error("another store's system handed an order over")
	}
}

func TestHandOverByCarrier_UnconfirmedOnlyNotesThePost(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	sedex := h.meOption(t, "3", shipping.CarrierCorreios, "SEDEX", 2_500, 2)
	h.offer(t, shipping.ProviderOK, sedex)
	ref, _ := shipping.NewTrackingRef("correios", "", "AA123456789BR")
	sys, ctx := h.orderSystem(t), asSystem(t, h.store)

	// Everything is settled, so a confirmed post would move the order; an
	// unconfirmed one only notes it, once, and publishes no move.
	ready := h.readyForDelivery(t, sedex)
	ready = h.payBy(h.staff(t), t, ready, order.PaymentBalance, ready.BalanceDue.Cents(), order.MethodPix)
	before := len(h.events.Names())
	if err := sys.HandOverByCarrier(ctx, h.store, ready.ID, ref, false); err != nil {
		t.Fatal(err)
	}
	got, err := h.svc.Get(h.staff(t), ready.ID)
	if err != nil || got.Status.Key != ready.Status.Key || got.CarrierPostedAt == nil {
		t.Fatalf("noted: status %+v posted %v err %v", got.Status, got.CarrierPostedAt, err)
	}
	if ev := h.newEvents(before); slices.Contains(ev, "order.advanced") {
		t.Errorf("an unconfirmed post published a move: %v", ev)
	}
	carrierPosted := func() int {
		page, _ := h.svc.History(h.staff(t), ready.ID, shared.PageRequest{})
		n := 0
		for _, e := range page.Items {
			if e.Kind == order.HistoryCarrierPosted {
				n++
			}
		}
		return n
	}
	if n := carrierPosted(); n != 1 {
		t.Fatalf("carrier_posted entries = %d, want 1", n)
	}
	// A redelivery writes nothing.
	again := len(h.events.Names())
	if err := sys.HandOverByCarrier(ctx, h.store, ready.ID, ref, false); err != nil || len(h.newEvents(again)) != 0 || carrierPosted() != 1 {
		t.Errorf("redelivery: %v, events %v, entries %d", err, h.newEvents(again), carrierPosted())
	}
	// The confirmed post that follows still moves the order.
	if err := sys.HandOverByCarrier(ctx, h.store, ready.ID, ref, true); err != nil {
		t.Fatal(err)
	}
	if moved, _ := h.svc.Get(h.staff(t), ready.ID); moved.Status.Phase != "handed_over" {
		t.Errorf("a confirmed post after the note left the order in %+v", moved.Status)
	}
	// A pickup has no label: nothing is noted and the event is not poisoned.
	pickup := h.released(h.staff(t), t, nil)
	if err := sys.HandOverByCarrier(ctx, h.store, pickup.ID, ref, false); err != nil {
		t.Errorf("pickup: %v", err)
	}
	// The system's scope is still required.
	if err := sys.HandOverByCarrier(h.staff(t), h.store, ready.ID, ref, false); err == nil {
		t.Error("a staff caller noted a post as the system")
	}
}

// The order's own CNPJ goes as the recipient's, and a typed CPF is ignored
// when the order has a document (ADR 0042).
func TestBuyLabel_SendsTheOrdersOwnDocument(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	opt := h.meOption(t, "3", shipping.CarrierJadlog, "Serviço", 2_500, 2)
	h.offer(t, shipping.ProviderOK, opt)
	h.joao.Document = mustDocument("cnpj", "12ABC34501DE35")
	h.customers.Add(h.joao)
	v := h.readyForDelivery(t, opt)
	if _, err := h.svc.BuyLabel(h.admin(t), apporder.LabelInput{Order: v.ID, RecipientDocument: validCPF, Idempotency: h.key()}); err != nil {
		t.Fatal(err)
	}
	got := h.shipping.LabelRequests()[0].Recipient.Document
	if got.Kind() != shipping.DocumentCNPJ || got.Reveal() != "12ABC34501DE35" {
		t.Errorf("recipient document = %s, want the order's CNPJ", got.Kind())
	}
}
