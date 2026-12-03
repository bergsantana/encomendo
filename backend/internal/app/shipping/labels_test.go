package shipping_test

import (
	"context"
	"fmt"
	"testing"
	"time"

	appshipping "github.com/bergsantana/encomendo/backend/internal/app/shipping"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
	"github.com/bergsantana/encomendo/backend/internal/domain/shipping"
)

// jadlog is a one-box Jadlog option; Jadlog needs the recipient's CPF.
func (w *world) jadlog(volumes int) shipping.Option {
	return w.meOption("3", ".Package", shipping.CarrierJadlog, "Jadlog", 4200, 5, volumes)
}

// shipments returns the order's shipments, read through the repository.
func (w *world) shipments(order shared.OrderID) []*shipping.Shipment {
	w.t.Helper()
	var out []*shipping.Shipment
	err := w.inTx(w.owner, func(ctx context.Context) error {
		var err error
		out, err = w.store.Shipments().ByOrder(ctx, order)
		return err
	})
	if err != nil {
		w.t.Fatal(err)
	}
	return out
}

func states(list []*shipping.Shipment) []shipping.ShipmentState {
	var out []shipping.ShipmentState
	for _, s := range list {
		out = append(out, s.State())
	}
	return out
}

var errLost = fmt.Errorf("lost answer: %w", appshipping.ErrProviderUnavailable)

func TestBuyLabel_OnlyOwnerAndAdmin(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.setup()
	req := w.labelRequest(w.pac())
	for name, p := range map[string]shared.Principal{"staff": w.staff, "viewer": w.viewer} {
		if _, err := w.svc.BuyLabel(w.as(p), req); !isForbidden(err) {
			t.Errorf("%s BuyLabel = %v, want forbidden", name, err)
		}
	}
	if _, err := w.svc.BuyLabel(context.Background(), req); err == nil {
		t.Error("an anonymous caller bought a label")
	}
	if w.provider.Calls("AddToCart") != 0 || len(w.shipments(req.Order)) != 0 {
		t.Error("a refused purchase left a trace")
	}
	for name, p := range map[string]shared.Principal{"admin": w.admin, "owner": w.owner} {
		r := w.labelRequest(w.sedex())
		if got, err := w.svc.BuyLabel(w.as(p), r); err != nil || len(got) != 1 {
			t.Errorf("%s BuyLabel = %v, %v", name, got, err)
		}
	}
}

func TestBuyLabel_Refusals(t *testing.T) {
	t.Parallel()
	t.Run("provider off", func(t *testing.T) {
		t.Parallel()
		w := newWorldWith(t, func(d *appshipping.Deps) { d.Provider = nil })
		_, err := w.svc.BuyLabel(w.as(w.admin), w.labelRequest(w.pac()))
		isErr(t, err, appshipping.ErrMelhorEnvioOff)
	})
	t.Run("a table option", func(t *testing.T) {
		t.Parallel()
		w := newWorld(t)
		w.setup()
		req := w.labelRequest(w.pac())
		req.Choice.Option.Source, req.Choice.Option.ID = shipping.SourceTable, shipping.RuleOptionID(shared.ShippingRuleID(w.ids.NewID()))
		_, err := w.svc.BuyLabel(w.as(w.admin), req)
		isErr(t, err, appshipping.ErrLabelState)
	})
	t.Run("not connected", func(t *testing.T) {
		t.Parallel()
		w := newWorld(t)
		w.setup()
		if err := w.svc.Disconnect(w.as(w.owner)); err != nil {
			t.Fatal(err)
		}
		_, err := w.svc.BuyLabel(w.as(w.admin), w.labelRequest(w.pac()))
		isErr(t, err, appshipping.ErrNotConnected)
	})
	t.Run("the token expired", func(t *testing.T) {
		t.Parallel()
		w := newWorld(t)
		w.setup()
		w.clock.Advance(31 * 24 * time.Hour)
		_, err := w.svc.BuyLabel(w.as(w.admin), w.labelRequest(w.pac()))
		isErr(t, err, appshipping.ErrReconnect)
	})
	t.Run("no sender address", func(t *testing.T) {
		t.Parallel()
		w := newWorld(t)
		w.setup()
		if _, err := w.svc.SaveSettings(w.as(w.owner), appshipping.SaveSettingsInput{DeclareValue: true, Version: 3}); err != nil {
			t.Fatal(err)
		}
		_, err := w.svc.BuyLabel(w.as(w.admin), w.labelRequest(w.pac()))
		isErr(t, err, appshipping.ErrNoOrigin)
	})
	t.Run("the option is no longer offered", func(t *testing.T) {
		t.Parallel()
		w := newWorld(t)
		w.setup()
		w.provider.SetOptions(w.sedex())
		req := w.labelRequest(w.pac())
		_, err := w.svc.BuyLabel(w.as(w.admin), req)
		isErr(t, err, appshipping.ErrOptionGone)
		if len(w.shipments(req.Order)) != 0 || w.provider.Calls("AddToCart") != 0 {
			t.Error("a purchase of a gone option left a trace")
		}
	})
	t.Run("a bad recipient CEP", func(t *testing.T) {
		t.Parallel()
		w := newWorld(t)
		w.setup()
		req := w.labelRequest(w.pac())
		req.Recipient.Address.PostalCode = "12"
		_, err := w.svc.BuyLabel(w.as(w.admin), req)
		assertField(t, err, "address.postalCode", appshipping.MsgCEP)
	})
	t.Run("a bad invoice key", func(t *testing.T) {
		t.Parallel()
		w := newWorld(t)
		w.setup()
		req := w.labelRequest(w.pac())
		req.InvoiceKey = "123"
		_, err := w.svc.BuyLabel(w.as(w.admin), req)
		assertField(t, err, "invoiceKey", "A chave da nota fiscal tem 44 números.")
	})
	t.Run("a token the provider refuses", func(t *testing.T) {
		t.Parallel()
		w := newWorld(t)
		w.setup()
		w.provider.Revoke(true)
		_, err := w.svc.BuyLabel(w.as(w.admin), w.labelRequest(w.pac()))
		isErr(t, err, appshipping.ErrReconnect)
		if v, _ := w.svc.Connection(w.as(w.owner)); v.Summary.State != appshipping.StateNeedsReconnect {
			t.Errorf("connection = %q, want needs_reconnect", v.Summary.State)
		}
	})
}

func TestBuyLabel_CorreiosMakesOneShipmentPerVolume(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.setup()
	req := w.labelRequest(w.pac())
	got, err := w.svc.BuyLabel(w.as(w.admin), req)
	if err != nil || len(got) != 2 {
		t.Fatalf("BuyLabel = %d shipments, %v", len(got), err)
	}
	for i, rec := range got {
		if rec.State != shipping.StateGenerated || rec.Volume != i+1 || rec.Volumes != 1 || rec.Kind != shipping.ShipmentLabel {
			t.Errorf("shipment %d = %+v", i, rec)
		}
		if !rec.LeaseUntil.IsZero() {
			t.Errorf("shipment %d is still leased", i)
		}
		if cost, ok := rec.LabelCost, rec.LabelCost != nil; !ok || cost.Cents() != 1500 {
			t.Errorf("shipment %d cost = %v", i, rec.LabelCost)
		}
		if rec.Ref.Carrier() != shipping.CarrierCorreios || rec.ServiceName != "PAC" || rec.ProviderOrderID == "" {
			t.Errorf("shipment %d ref = %+v", i, rec)
		}
	}
	items := w.provider.Items()
	if len(items) != 2 || w.provider.Checkouts(items[0].ID) != 1 || w.provider.Checkouts(items[1].ID) != 1 {
		t.Fatalf("cart items = %+v", items)
	}
	if w.provider.Calls("Checkout") != 1 || w.provider.Calls("Generate") != 1 {
		t.Errorf("checkout %d and generate %d calls, want one each for the whole purchase", w.provider.Calls("Checkout"), w.provider.Calls("Generate"))
	}
	if items[0].Tag != got[0].ID.String() || items[0].Input.OrderNumber != "P-0231" || !items[0].Input.Declare {
		t.Errorf("cart input = %+v", items[0].Input)
	}
	if bal, _ := w.svc.Connection(w.as(w.owner)); bal.Balance == nil || bal.Balance.Cents() != 100000-3000 {
		t.Errorf("balance after = %v, want R$ 970,00", bal.Balance)
	}
	var packed int
	for _, it := range items {
		for _, v := range it.Input.Plan.Volumes {
			packed += len(v.Products)
		}
	}
	if packed != 2 {
		t.Errorf("the plans pack %d products over two labels, want 1 each", packed)
	}
}

func TestBuyLabel_OneVolumeAndOneBoxPerCarrier(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.setup()
	one, err := w.svc.BuyLabel(w.as(w.admin), w.labelRequest(w.sedex()))
	if err != nil || len(one) != 1 || one[0].Volumes != 1 {
		t.Errorf("SEDEX = %+v, %v", one, err)
	}
	w.provider.SetOptions(w.jadlog(2))
	req := w.labelRequest(w.jadlog(2))
	cpf, err := shipping.ParseRecipientDocument("249.715.637-92")
	if err != nil {
		t.Fatal(err)
	}
	req.Recipient.Document = cpf
	many, err := w.svc.BuyLabel(w.as(w.admin), req)
	if err != nil || len(many) != 1 || many[0].Volumes != 2 {
		t.Errorf("Jadlog with two volumes = %+v, %v, want one shipment holding both", many, err)
	}
}

func TestBuyLabel_TheCPFOnlyPassesThrough(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.setup()
	w.provider.SetOptions(w.jadlog(1))
	req := w.labelRequest(w.jadlog(1))
	_, err := w.svc.BuyLabel(w.as(w.admin), req)
	assertField(t, err, "recipientDocument", appshipping.MsgRecipientDocument)
	if w.provider.Calls("AddToCart") != 0 {
		t.Error("a label that needs a CPF was bought without one")
	}
	req.Recipient.Document, _ = shipping.ParseRecipientDocument("249.715.637-92")
	recs, err := w.svc.BuyLabel(w.as(w.admin), req)
	if err != nil {
		t.Fatal(err)
	}
	if got := w.provider.Items()[0].Input.To.Document.Reveal(); got != "24971563792" {
		t.Errorf("Melhor Envio got CPF %q", got)
	}
	for _, text := range []string{fmt.Sprintf("%+v", recs), fmt.Sprintf("%+v", w.provider.Items()[0].Input), fmt.Sprintf("%#v", req)} {
		if containsText([]byte(text), "24971563792") || containsText([]byte(text), "249.715.637-92") {
			t.Errorf("the CPF is printable: %.80s", text)
		}
	}
}

// A lost answer to the cart: the item exists at Melhor Envio. The retry finds
// it by its tag and never makes a second one.
func TestBuyLabel_RetryAfterALostCartAnswerAddsNoSecondItem(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.setup()
	req := w.labelRequest(w.pac())
	w.provider.LoseAnswer("AddToCart", errLost)
	if _, err := w.svc.BuyLabel(w.as(w.admin), req); !isMatch(err, appshipping.ErrProviderUnavailable) {
		t.Fatalf("first try = %v, want unavailable", err)
	}
	if got := states(w.shipments(req.Order)); len(got) != 2 || got[0] != shipping.StateDraft {
		t.Fatalf("states after the lost answer = %v, want draft shipments waiting", got)
	}
	for _, s := range w.shipments(req.Order) {
		if !s.LeaseUntil().IsZero() {
			t.Error("a failed purchase kept its lease")
		}
	}
	if got, err := w.svc.BuyLabel(w.as(w.admin), req); err != nil || len(got) != 2 {
		t.Fatalf("retry = %v, %v", got, err)
	}
	items := w.provider.Items()
	if len(items) != 2 {
		t.Errorf("cart items = %d, want 2: the lost one was found again, not added twice", len(items))
	}
	for _, it := range items {
		if w.provider.Checkouts(it.ID) != 1 {
			t.Errorf("item %s paid %d times", it.ID, w.provider.Checkouts(it.ID))
		}
	}
}

// A lost answer to the checkout: the money left the balance. The retry reads
// the label back, sees it paid, and pays nothing again.
func TestBuyLabel_RetryAfterALostCheckoutNeverPaysTwice(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.setup()
	req := w.labelRequest(w.pac())
	w.provider.LoseAnswer("Checkout", errLost)
	if _, err := w.svc.BuyLabel(w.as(w.admin), req); !isMatch(err, appshipping.ErrProviderUnavailable) {
		t.Fatalf("first try = %v, want unavailable", err)
	}
	if got := states(w.shipments(req.Order)); got[0] != shipping.StateCart {
		t.Fatalf("states after the lost answer = %v, want cart", got)
	}
	got, err := w.svc.BuyLabel(w.as(w.admin), req)
	if err != nil || len(got) != 2 || got[0].State != shipping.StateGenerated {
		t.Fatalf("retry = %v, %v", got, err)
	}
	if w.provider.Calls("Checkout") != 1 {
		t.Errorf("Checkout calls = %d, want 1: the retry must not pay again", w.provider.Calls("Checkout"))
	}
	for _, it := range w.provider.Items() {
		if w.provider.Checkouts(it.ID) != 1 {
			t.Errorf("item %s paid %d times", it.ID, w.provider.Checkouts(it.ID))
		}
	}
	if bal, _ := w.svc.Connection(w.as(w.owner)); bal.Balance.Cents() != 100000-3000 {
		t.Errorf("balance = %v, want only one purchase taken", bal.Balance)
	}
}

func TestBuyLabel_RetryAfterALostGenerateDoesNotGenerateAgain(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.setup()
	req := w.labelRequest(w.pac())
	w.provider.LoseAnswer("Generate", errLost)
	if _, err := w.svc.BuyLabel(w.as(w.admin), req); err == nil {
		t.Fatal("first try succeeded")
	}
	if got := states(w.shipments(req.Order)); got[0] != shipping.StatePaid {
		t.Fatalf("states = %v, want paid", got)
	}
	if _, err := w.svc.BuyLabel(w.as(w.admin), req); err != nil {
		t.Fatal(err)
	}
	if w.provider.Calls("Generate") != 1 || w.provider.Calls("Checkout") != 1 {
		t.Errorf("generate %d and checkout %d calls, want 1 each", w.provider.Calls("Generate"), w.provider.Calls("Checkout"))
	}
}

func TestBuyLabel_BuyingAgainAfterSuccessChangesNothing(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.setup()
	req := w.labelRequest(w.pac())
	first, err := w.svc.BuyLabel(w.as(w.admin), req)
	if err != nil {
		t.Fatal(err)
	}
	again, err := w.svc.BuyLabel(w.as(w.admin), req)
	if err != nil || len(again) != len(first) || again[0].ID != first[0].ID {
		t.Fatalf("buying again = %v, %v", again, err)
	}
	if w.provider.Calls("AddToCart") != 2 || w.provider.Calls("Checkout") != 1 || w.provider.Calls("Calculate") != 1 {
		t.Errorf("add %d, checkout %d, calculate %d: a second purchase must do no work", w.provider.Calls("AddToCart"), w.provider.Calls("Checkout"), w.provider.Calls("Calculate"))
	}
}

func TestBuyLabel_InsufficientBalanceLeavesTheCartAndResumes(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.setup()
	req := w.labelRequest(w.pac())
	w.provider.SetBalance(brl(100))
	_, err := w.svc.BuyLabel(w.as(w.admin), req)
	isErr(t, err, appshipping.ErrInsufficientBalance)
	list := w.shipments(req.Order)
	if got := states(list); len(got) != 2 || got[0] != shipping.StateCart || got[1] != shipping.StateCart {
		t.Fatalf("states = %v, want both in the cart", got)
	}
	for _, s := range list {
		if !s.LeaseUntil().IsZero() {
			t.Error("the lease was kept")
		}
	}
	if w.provider.Calls("Generate") != 0 {
		t.Error("labels were generated without being paid")
	}
	w.provider.SetBalance(brl(100000))
	got, err := w.svc.BuyLabel(w.as(w.admin), req)
	if err != nil || len(got) != 2 || got[1].State != shipping.StateGenerated {
		t.Fatalf("after adding balance = %v, %v", got, err)
	}
	if w.provider.Calls("AddToCart") != 2 {
		t.Errorf("AddToCart calls = %d, want 2: the cart items were reused", w.provider.Calls("AddToCart"))
	}
}

func TestBuyLabel_ALabelCancelledAtMelhorEnvioStopsThePurchase(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.setup()
	req := w.labelRequest(w.sedex())
	w.provider.SetBalance(brl(100))
	_, _ = w.svc.BuyLabel(w.as(w.admin), req)
	item := w.provider.Items()[0]
	if err := w.provider.Cancel(context.Background(), cancelToken(), item.ID, ""); err != nil {
		t.Fatal(err)
	}
	w.provider.SetBalance(brl(100000))
	_, err := w.svc.BuyLabel(w.as(w.admin), req)
	isErr(t, err, appshipping.ErrLabelState)
}

func cancelToken() appshipping.Secret { return appshipping.NewSecret("access-1") }

func TestBuyLabel_ABusyShipmentRefusesAtOnce(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.setup()
	req := w.labelRequest(w.pac())
	w.provider.Fail("Generate", appshipping.ErrProviderUnavailable)
	_, _ = w.svc.BuyLabel(w.as(w.admin), req)
	w.provider.Fail("Generate", nil)
	// Another request holds the first shipment.
	err := w.inTx(w.admin, func(ctx context.Context) error {
		sh, err := w.store.Shipments().ByID(ctx, w.shipments(req.Order)[0].ID())
		if err != nil {
			return err
		}
		if err := sh.Lease(w.clock.Now(), appshipping.LeaseTTL); err != nil {
			return err
		}
		return w.store.Shipments().Update(ctx, sh)
	})
	if err != nil {
		t.Fatal(err)
	}
	checkouts := w.provider.Calls("Checkout")
	_, err = w.svc.BuyLabel(w.as(w.admin), req)
	isErr(t, err, shipping.ErrShipmentBusy)
	if w.provider.Calls("Checkout") != checkouts || w.provider.Calls("Generate") != 1 {
		t.Error("a busy purchase went on calling Melhor Envio")
	}
	if states(w.shipments(req.Order))[1] != shipping.StatePaid {
		t.Error("the second shipment was changed although the purchase was refused")
	}
	w.clock.Advance(appshipping.LeaseTTL + time.Second)
	if got, err := w.svc.BuyLabel(w.as(w.admin), req); err != nil || got[0].State != shipping.StateGenerated {
		t.Errorf("after the lease expired = %v, %v", got, err)
	}
}

func TestBuyLabel_TwoLiveLabelsForOneVolumeAreRefused(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.setup()
	req := w.labelRequest(w.sedex())
	if _, err := w.svc.BuyLabel(w.as(w.admin), req); err != nil {
		t.Fatal(err)
	}
	dup, err := shipping.NewLabel(w.tenant, shared.ShipmentID(w.ids.NewID()), req.Order, req.Choice.Option, shipping.LabelPlan{Volume: 1, Volumes: w.sedex().Packed}, w.admin.UserID(), start)
	if err != nil {
		t.Fatal(err)
	}
	err = w.inTx(w.admin, func(ctx context.Context) error { return w.store.Shipments().Insert(ctx, dup) })
	isErr(t, err, shipping.ErrShipmentBusy)
}
