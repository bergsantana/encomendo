package order_test

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"

	apporder "github.com/bergsantana/encomendo/backend/internal/app/order"
	"github.com/bergsantana/encomendo/backend/internal/app/order/fake"
	sharedfake "github.com/bergsantana/encomendo/backend/internal/app/shared/fake"
	"github.com/bergsantana/encomendo/backend/internal/domain/catalog"
	"github.com/bergsantana/encomendo/backend/internal/domain/order"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
	"github.com/bergsantana/encomendo/backend/internal/domain/shipping"
	"github.com/bergsantana/encomendo/backend/internal/testkit"
)

// The shipping side of an order (milestone 11, ADR 0038): quotes, the
// chosen option, the sinal without the frete, codes, labels and the carrier's
// hand-over.

func hasField(err error, field string) bool {
	var ve *shared.ValidationError
	if !errors.As(err, &ve) {
		return false
	}
	return slices.ContainsFunc(ve.Fields, func(f shared.FieldError) bool { return f.Field == field })
}

func (h *harness) pkg(t *testing.T) shipping.Package {
	t.Helper()
	p, err := shipping.RestorePackage(800, 20, 30, 40)
	if err != nil {
		t.Fatal(err)
	}
	return p
}

// meOption is a Melhor Envio option of carrier at cents and days.
func (h *harness) meOption(t *testing.T, service string, carrier shipping.Carrier, serviceName string, cents int64, days int) shipping.Option {
	t.Helper()
	return shipping.Option{
		ID: shipping.MelhorEnvioOptionID(service), Source: shipping.SourceMelhorEnvio, Service: service, Carrier: carrier,
		CarrierName: carrier.Name(), ServiceName: serviceName, Price: brl(t, cents), Days: days,
	}
}

// ruleOption is an option of the store's own table.
func (h *harness) ruleOption(t *testing.T, label string, cents int64, days int) shipping.Option {
	t.Helper()
	id := shared.ShippingRuleID(h.ids.NewID())
	return shipping.Option{
		ID: shipping.RuleOptionID(id), Source: shipping.SourceTable, Service: id.String(), ServiceName: label,
		Price: brl(t, cents), Days: days,
	}
}

// offer sets the options every quote answers, with the banco's package set.
func (h *harness) offer(t *testing.T, provider shipping.ProviderState, opts ...shipping.Option) {
	t.Helper()
	p := h.pkg(t)
	h.catalog.SetPackage(h.banco, &p)
	h.shipping.SetQuote(shipping.QuoteResult{Options: opts, Provider: provider, HasTable: true})
}

// toTerms is a delivery to joao's address taking option id at cents.
func (h *harness) toTerms(id shipping.OptionID, cents int64) apporder.TermsInput {
	return apporder.TermsInput{
		Handover: order.HandoverDelivery, Address: h.joao.Addresses[0].ID, ShippingOption: id, ShippingPriceCents: &cents,
	}
}

func TestShippingQuote_ResolvesLinesAndCart(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	sedex := h.meOption(t, "3", shipping.CarrierCorreios, "SEDEX", 2_500, 2)
	jadlog := h.meOption(t, "4", shipping.CarrierJadlog, ".Package", 1_800, 4)
	h.offer(t, shipping.ProviderOK, jadlog, sedex)

	v, err := h.svc.ShippingQuote(h.staff(t), apporder.ShippingQuoteInput{Lines: []apporder.LineRequest{{Item: h.banco, Quantity: 2}}, PostalCode: "69057-000"})
	if err != nil {
		t.Fatal(err)
	}
	if len(v.Options) != 2 || v.Provider != shipping.ProviderOK || !v.HasTable {
		t.Fatalf("view = %+v", v)
	}
	if v.Options[0].ID != jadlog.ID || !v.Options[0].NeedsRecipientDocument || v.Options[1].NeedsRecipientDocument {
		t.Errorf("options = %+v, want jadlog (needs the CPF) then correios (does not)", v.Options)
	}
	got := h.shipping.Quotes()
	if len(got) != 1 || got[0].PostalCode != "69057000" || got[0].Store {
		t.Fatalf("shipping got %+v", got)
	}
	cart := got[0].Cart
	if cart.Value.Cents() != 200_000 || len(cart.Parcels) != 1 {
		t.Fatalf("cart = %+v", cart)
	}
	p := cart.Parcels[0]
	if p.Ref != "item:"+h.banco.String() || p.Quantity != 2 || p.Package == nil || p.Value.Cents() != 200_000 || p.Name != "Banco de couro" {
		t.Errorf("parcel = %+v", p)
	}
}

func TestShippingQuote_KitParcels(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	h.offer(t, shipping.ProviderOK)
	kit := h.kit(t)
	// Without its own package a kit is quoted as its items: the banco has
	// one, the guidão does not.
	if _, err := h.svc.ShippingQuote(h.staff(t), apporder.ShippingQuoteInput{Lines: []apporder.LineRequest{{Kit: kit}}, PostalCode: "69057000"}); err != nil {
		t.Fatal(err)
	}
	items := h.shipping.Quotes()[0].Cart
	if len(items.Parcels) != 2 || items.Parcels[0].Package == nil || items.Parcels[1].Package != nil {
		t.Fatalf("kit as items = %+v", items.Parcels)
	}
	var sum int64
	for _, p := range items.Parcels {
		sum += p.Value.Cents()
	}
	if sum != items.Value.Cents() {
		t.Errorf("parcel values add up to %d, want the line's %d", sum, items.Value.Cents())
	}
	// With its own package it ships as that one box.
	box := h.pkg(t)
	k := fake.CatalogKit{ID: kit, Name: "Kit Scrambler", Price: brl(t, 160_000), Package: &box,
		Items: map[shared.ItemID]int{h.banco: 1}, Order: []shared.ItemID{h.banco}}
	h.catalog.AddKit(k)
	if _, err := h.svc.ShippingQuote(h.staff(t), apporder.ShippingQuoteInput{Lines: []apporder.LineRequest{{Kit: kit}}, PostalCode: "69057000"}); err != nil {
		t.Fatal(err)
	}
	one := h.shipping.Quotes()[1].Cart.Parcels
	if len(one) != 1 || one[0].Ref != "kit:"+kit.String() || one[0].Quantity != 1 || one[0].Package == nil {
		t.Errorf("kit with a package = %+v", one)
	}
}

func TestShippingQuote_ForAChangeKeepsTheOldPrice(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	h.offer(t, shipping.ProviderOK)
	v := h.create(h.staff(t), t, nil).Order
	h.catalog.AddItem(fake.CatalogItem{ID: h.banco, Name: "Banco de couro", Mode: catalog.ModeToOrder, Price: brl(t, 150_000), LeadDays: 15})
	for _, id := range []shared.OrderID{v.ID, {}} { // a change, then a new order
		if _, err := h.svc.ShippingQuote(h.staff(t), apporder.ShippingQuoteInput{Lines: []apporder.LineRequest{h.bancoLine()}, PostalCode: "69057000", Order: id}); err != nil {
			t.Fatal(err)
		}
	}
	quotes := h.shipping.Quotes()
	if quotes[0].Cart.Value.Cents() != 100_000 || quotes[1].Cart.Value.Cents() != 150_000 {
		t.Errorf("cart values = %v and %v, want the order's old price for a change and today's for a new one",
			quotes[0].Cart.Value, quotes[1].Cart.Value)
	}
}

func TestShippingQuote_RefusalsAndNoSource(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	in := apporder.ShippingQuoteInput{Lines: []apporder.LineRequest{h.bancoLine()}, PostalCode: "69057000"}
	if _, err := h.svc.ShippingQuote(h.viewer(t), in); !errors.Is(err, shared.ErrForbidden) {
		t.Errorf("viewer: err = %v", err)
	}
	if _, err := h.svc.ShippingQuote(h.staff(t), apporder.ShippingQuoteInput{Lines: in.Lines, PostalCode: "123"}); !hasField(err, "postalCode") {
		t.Errorf("bad CEP: err = %v", err)
	}
	if _, err := h.svc.ShippingQuote(h.staff(t), apporder.ShippingQuoteInput{PostalCode: "69057000"}); !errors.Is(err, shared.ErrInvalid) {
		t.Errorf("no lines: err = %v", err)
	}
	h.offer(t, shipping.ProviderMissingPackages)
	h.shipping.SetQuote(shipping.QuoteResult{Provider: shipping.ProviderMissingPackages, Missing: []string{"Banco de couro"}, HasTable: false})
	v, err := h.svc.ShippingQuote(h.staff(t), in)
	if err != nil || v.Provider != shipping.ProviderMissingPackages || !slices.Equal(v.Missing, []string{"Banco de couro"}) || len(v.Options) != 0 {
		t.Errorf("missing packages: %+v %v", v, err)
	}
	// The shipping context not wired: no option, never an error.
	svc, err := apporder.NewService(apporder.Deps{
		Repo: h.repo, Measurements: fake.NewMeasurements(), Catalog: h.catalog, Customers: h.customers, Workflows: h.workflows, Store: h.facts,
		Tracking: fake.Tracking{}, WhatsApp: fake.WhatsApp{}, Idempotency: sharedfake.NewIdempotency(h.clock), Secrets: sharedfake.NewSecrets(),
		Tx: h.tx, Events: h.events, Clock: h.clock, IDs: h.ids,
	})
	if err != nil {
		t.Fatal(err)
	}
	if v, err := svc.ShippingQuote(h.staff(t), in); err != nil || len(v.Options) != 0 || v.Provider != shipping.ProviderOff {
		t.Errorf("no shipping wired: %+v %v", v, err)
	}
}

func TestCreate_TakesQuotedOption(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	sedex := h.meOption(t, "3", shipping.CarrierCorreios, "SEDEX", 2_500, 2)
	h.offer(t, shipping.ProviderOK, sedex)
	v := h.create(h.staff(t), t, func(in *apporder.CreateInput) { in.Terms = h.toTerms(sedex.ID, 2_500) }).Order
	if v.Freight.Cents() != 2_500 || v.Total.Cents() != 102_500 || v.Shipping == nil {
		t.Fatalf("order = freight %v total %v shipping %+v", v.Freight, v.Total, v.Shipping)
	}
	s := v.Shipping
	if s.Source != shipping.SourceMelhorEnvio || s.CarrierName != "Correios" || s.ServiceName != "SEDEX" || s.Price.Cents() != 2_500 ||
		s.Days != 2 || s.PostalCode != "69057000" || s.Stale || s.NeedsRecipientDocument || s.QuotedAt.IsZero() {
		t.Errorf("choice = %+v", s)
	}
	// Staff adjust the frete: the quote stays what it was.
	adj := h.create(h.admin(t), t, func(in *apporder.CreateInput) {
		in.Terms = h.toTerms(sedex.ID, 2_500)
		in.Terms.FreightCents = ptr[int64](1_000)
	}).Order
	if adj.Freight.Cents() != 1_000 || adj.Shipping == nil || adj.Shipping.Price.Cents() != 2_500 || adj.Shipping.Stale {
		t.Errorf("adjusted = freight %v choice %+v", adj.Freight, adj.Shipping)
	}
}

func TestCreate_OptionPriceChanged(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	sedex := h.meOption(t, "3", shipping.CarrierCorreios, "SEDEX", 2_500, 2)
	h.offer(t, shipping.ProviderOK, sedex)
	// The price moved to R$ 31,00 after the screen quoted R$ 25,00.
	dearer := sedex
	dearer.Price = brl(t, 3_100)
	h.shipping.SetQuote(shipping.QuoteResult{Options: []shipping.Option{dearer}, Provider: shipping.ProviderOK, HasTable: true})

	_, err := h.svc.Create(h.staff(t), apporder.CreateInput{
		Customer: h.joao.ID, Lines: []apporder.LineRequest{h.bancoLine()}, Terms: h.toTerms(sedex.ID, 2_500), Idempotency: h.key(),
	})
	var changed *apporder.ShippingQuoteChangedError
	if !errors.As(err, &changed) || !errors.Is(err, shared.ErrConflict) || !errors.Is(err, apporder.ErrShippingQuoteChanged) {
		t.Fatalf("err = %v, want *ShippingQuoteChangedError", err)
	}
	if len(changed.Quote.Options) != 1 || changed.Quote.Options[0].Price.Cents() != 3_100 {
		t.Errorf("new quote = %+v", changed.Quote)
	}
	if list, _ := h.svc.List(h.owner(t), apporder.ListFilter{Scope: apporder.ScopeAll}, shared.PageRequest{}); len(list.Items) != 0 {
		t.Errorf("%d orders saved, want none", len(list.Items))
	}
	if n := len(h.events.Names()); n != 0 {
		t.Errorf("published %d events", n)
	}
	// A change, and the quote of a change (the order's address is known), refuse it too.
	h.shipping.SetQuote(shipping.QuoteResult{Options: []shipping.Option{sedex}, Provider: shipping.ProviderOK, HasTable: true})
	v := h.create(h.staff(t), t, func(in *apporder.CreateInput) { in.Terms = h.toTerms(sedex.ID, 2_500) }).Order
	h.shipping.SetQuote(shipping.QuoteResult{Options: []shipping.Option{dearer}, Provider: shipping.ProviderOK, HasTable: true})
	lines := []apporder.LineRequest{h.bancoLine()}
	if _, err := h.svc.Change(h.staff(t), apporder.ChangeInput{Order: v.ID, Version: v.Version, Lines: lines, Terms: h.toTerms(sedex.ID, 2_500)}); !errors.As(err, &changed) {
		t.Errorf("Change: err = %v", err)
	}
	if _, err := h.svc.Quote(h.staff(t), apporder.QuoteInput{Order: v.ID, Lines: lines, Terms: h.toTerms(sedex.ID, 2_500)}); !errors.As(err, &changed) {
		t.Errorf("Quote of a change: err = %v", err)
	}
	// The quote of a new order has no customer, so no CEP: it takes the
	// price the screen saw, and Create asks the carrier for real.
	q, err := h.svc.Quote(h.staff(t), apporder.QuoteInput{Lines: lines, Terms: h.toTerms(sedex.ID, 2_500)})
	if err != nil || q.Freight.Cents() != 2_500 || q.DepositDue.Cents() != 50_000 {
		t.Errorf("Quote of a new order: freight %v deposit %v err %v", q.Freight, q.DepositDue, err)
	}
}

func TestCreate_OptionGoneAndBadShippingInput(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	sedex := h.meOption(t, "3", shipping.CarrierCorreios, "SEDEX", 2_500, 2)
	h.offer(t, shipping.ProviderOK, sedex)
	create := func(terms apporder.TermsInput) error {
		_, err := h.svc.Create(h.staff(t), apporder.CreateInput{Customer: h.joao.ID, Lines: []apporder.LineRequest{h.bancoLine()}, Terms: terms, Idempotency: h.key()})
		return err
	}
	if err := create(h.toTerms(shipping.MelhorEnvioOptionID("9"), 2_500)); !errors.Is(err, apporder.ErrShippingOptionGone) || !errors.Is(err, shared.ErrConflict) {
		t.Errorf("gone: err = %v", err)
	}
	noPrice := h.toTerms(sedex.ID, 2_500)
	noPrice.ShippingPriceCents = nil
	if err := create(noPrice); !hasField(err, "shippingPriceCents") {
		t.Errorf("no price: err = %v", err)
	}
	both := h.toTerms(sedex.ID, 2_500)
	both.RemoveShipping = true
	if err := create(both); !hasField(err, "shippingOptionId") {
		t.Errorf("both: err = %v", err)
	}
	pickup := h.toTerms(sedex.ID, 2_500)
	pickup.Handover, pickup.Address = order.HandoverPickup, shared.AddressID{}
	if err := create(pickup); !hasField(err, "shippingOptionId") {
		t.Errorf("pickup with an option: err = %v", err)
	}
	if err := create(apporder.TermsInput{Handover: order.HandoverDelivery, Address: h.joao.Addresses[0].ID, ShippingOption: "nonsense", ShippingPriceCents: ptr[int64](1)}); !errors.Is(err, shared.ErrInvalid) && !errors.Is(err, apporder.ErrShippingOptionGone) {
		t.Errorf("malformed id: err = %v", err)
	}
}

// H1 (code design section 11): the UF is the CEP's, never the typed one.
func TestCreateAndChange_StateMustMatchTheCEP(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	good := h.joao.Addresses[0]
	bad := order.DeliveryAddress{ID: shared.AddressID(h.ids.NewID()), Label: "Outra", CEP: "69057000", Street: "Rua B", City: "São Paulo", State: "SP"}
	c := apporder.CustomerFacts{ID: shared.CustomerID(h.ids.NewID()), Name: "Ana Lima", Phone: "5592981230000", Document: joaoDocument, Addresses: []order.DeliveryAddress{good, bad}}
	h.customers.Add(c)
	to := func(addr shared.AddressID) apporder.TermsInput {
		return apporder.TermsInput{Handover: order.HandoverDelivery, Address: addr}
	}
	_, err := h.svc.Create(h.staff(t), apporder.CreateInput{Customer: c.ID, Lines: []apporder.LineRequest{h.bancoLine()}, Terms: to(bad.ID), Idempotency: h.key()})
	if !hasField(err, "address.state") {
		t.Fatalf("Create: err = %v, want address.state", err)
	}
	v := h.create(h.staff(t), t, func(in *apporder.CreateInput) { in.Customer, in.Terms = c.ID, to(good.ID) }).Order
	_, err = h.svc.Change(h.staff(t), apporder.ChangeInput{Order: v.ID, Version: v.Version, Lines: []apporder.LineRequest{h.bancoLine()}, Terms: to(bad.ID)})
	if !hasField(err, "address.state") {
		t.Errorf("Change: err = %v, want address.state", err)
	}
}

// Amendment A20: an order saved before H1 keeps its address, and a change that
// leaves the address and the frete option alone is not refused for its UF.
func TestChange_ALegacyAddressIsOnlyCheckedWhenItOrTheChoiceChanges(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	sedex := h.meOption(t, "3", shipping.CarrierCorreios, "SEDEX", 2_500, 2)
	h.offer(t, shipping.ProviderOK, sedex)
	v := h.create(h.staff(t), t, func(in *apporder.CreateInput) {
		in.Terms = apporder.TermsInput{Handover: order.HandoverDelivery, Address: h.joao.Addresses[0].ID, FreightCents: ptr[int64](900)}
	}).Order
	version := h.makeLegacy(t, v.ID)
	same := apporder.TermsInput{Handover: order.HandoverDelivery, Address: h.joao.Addresses[0].ID}
	change := func(version int, terms apporder.TermsInput) (apporder.ChangedView, error) {
		return h.svc.Change(h.staff(t), apporder.ChangeInput{
			Order: v.ID, Version: version, Lines: []apporder.LineRequest{{Item: h.banco, Quantity: 2}}, Terms: terms,
		})
	}
	// A frete option taken now is a new choice: the UF is checked.
	taken := same
	taken.ShippingOption, taken.ShippingPriceCents = sedex.ID, ptr[int64](2_500)
	if _, err := change(version, taken); !hasField(err, "address.state") {
		t.Fatalf("taking an option on a legacy address: err = %v, want address.state", err)
	}
	// More benches with the same address and the frete left alone: accepted.
	got, err := change(version, same)
	if err != nil {
		t.Fatalf("an unrelated change of a legacy order: %v", err)
	}
	if got.Order.Freight.Cents() != 900 {
		t.Errorf("frete = %d, want it kept at 900", got.Order.Freight.Cents())
	}
}

// makeLegacy gives the stored order an address whose UF is not its CEP's, as
// an order saved before H1 may have, and returns the order's new version.
func (h *harness) makeLegacy(t *testing.T, id shared.OrderID) int {
	t.Helper()
	rec, ok := h.repo.Stored(h.store, id)
	if !ok {
		t.Fatal("no stored order")
	}
	bad := *rec.Terms.Address
	bad.State = "RJ"
	rec.Terms.Address = &bad
	o, err := order.Restore(rec, testkit.Preset(t, testkit.PresetEncomendaMontagem))
	if err != nil {
		t.Fatal(err)
	}
	if err := h.tx.WithinTx(h.staff(t), func(ctx context.Context) error { return h.repo.Update(ctx, o) }); err != nil {
		t.Fatalf("seed the legacy order: %v", err)
	}
	return rec.Version + 1
}

func TestChange_KeepsTheChoiceAndGoesStale(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	sedex := h.meOption(t, "3", shipping.CarrierCorreios, "SEDEX", 2_500, 2)
	h.offer(t, shipping.ProviderOK, sedex)
	v := h.create(h.staff(t), t, func(in *apporder.CreateInput) { in.Terms = h.toTerms(sedex.ID, 2_500) }).Order
	// Same lines, nothing sent for the frete: nothing changes, nothing is stale.
	same, err := h.svc.Change(h.staff(t), apporder.ChangeInput{Order: v.ID, Version: v.Version, Lines: []apporder.LineRequest{h.bancoLine()},
		Terms: apporder.TermsInput{Handover: order.HandoverDelivery, Address: h.joao.Addresses[0].ID}})
	if err != nil || same.Order.Shipping == nil || same.Order.Shipping.Stale || same.Order.Freight.Cents() != 2_500 {
		t.Fatalf("same lines: %+v %v", same.Order.Shipping, err)
	}
	// Two benches: the frete stays, "Os itens mudaram. Recalcular frete?"
	got, err := h.svc.Change(h.staff(t), apporder.ChangeInput{Order: v.ID, Version: same.Order.Version, Lines: []apporder.LineRequest{{Item: h.banco, Quantity: 2}},
		Terms: apporder.TermsInput{Handover: order.HandoverDelivery, Address: h.joao.Addresses[0].ID}})
	if err != nil {
		t.Fatal(err)
	}
	if o := got.Order; o.Shipping == nil || !o.Shipping.Stale || o.Freight.Cents() != 2_500 || o.Shipping.Price.Cents() != 2_500 {
		t.Errorf("after the change: freight %v choice %+v", o.Freight, o.Shipping)
	}
	// Recalcular: take the option again, now quoted for two.
	dearer := sedex
	dearer.Price = brl(t, 3_300)
	h.shipping.SetQuote(shipping.QuoteResult{Options: []shipping.Option{dearer}, Provider: shipping.ProviderOK, HasTable: true})
	terms := h.toTerms(sedex.ID, 3_300)
	again, err := h.svc.Change(h.staff(t), apporder.ChangeInput{Order: v.ID, Version: got.Order.Version, Lines: []apporder.LineRequest{{Item: h.banco, Quantity: 2}}, Terms: terms})
	if err != nil {
		t.Fatal(err)
	}
	if o := again.Order; o.Shipping == nil || o.Shipping.Stale || o.Freight.Cents() != 3_300 || o.Shipping.Price.Cents() != 3_300 {
		t.Errorf("recalculated: freight %v choice %+v", o.Freight, o.Shipping)
	}
}

func TestChange_RemoveShippingAndPickupDropTheChoice(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	sedex := h.meOption(t, "3", shipping.CarrierCorreios, "SEDEX", 2_500, 2)
	h.offer(t, shipping.ProviderOK, sedex)
	v := h.create(h.staff(t), t, func(in *apporder.CreateInput) { in.Terms = h.toTerms(sedex.ID, 2_500) }).Order
	removed, err := h.svc.Change(h.staff(t), apporder.ChangeInput{Order: v.ID, Version: v.Version, Lines: []apporder.LineRequest{h.bancoLine()},
		Terms: apporder.TermsInput{Handover: order.HandoverDelivery, Address: h.joao.Addresses[0].ID, RemoveShipping: true}})
	if err != nil || removed.Order.Shipping != nil || removed.Order.Freight.Cents() != 2_500 {
		t.Fatalf("remove: choice %+v freight %v err %v, want no choice and the frete kept", removed.Order.Shipping, removed.Order.Freight, err)
	}
	taken, err := h.svc.Change(h.staff(t), apporder.ChangeInput{Order: v.ID, Version: removed.Order.Version, Lines: []apporder.LineRequest{h.bancoLine()},
		Terms: h.toTerms(sedex.ID, 2_500)})
	if err != nil || taken.Order.Shipping == nil {
		t.Fatalf("take again: %+v %v", taken.Order.Shipping, err)
	}
	pickup, err := h.svc.Change(h.staff(t), apporder.ChangeInput{Order: v.ID, Version: taken.Order.Version, Lines: []apporder.LineRequest{h.bancoLine()},
		Terms: apporder.TermsInput{Handover: order.HandoverPickup}})
	if err != nil || pickup.Order.Shipping != nil || !pickup.Order.Freight.IsZero() {
		t.Errorf("pickup: choice %+v freight %v err %v", pickup.Order.Shipping, pickup.Order.Freight, err)
	}
}

func TestChange_FreightAfterPaymentNeedsManage(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	sedex := h.meOption(t, "3", shipping.CarrierCorreios, "SEDEX", 2_500, 2)
	h.offer(t, shipping.ProviderOK, sedex)
	v := h.create(h.staff(t), t, func(in *apporder.CreateInput) { in.Terms = h.toTerms(sedex.ID, 2_500) }).Order
	v = h.pay(h.staff(t), t, v, order.PaymentDeposit, v.DepositDue.Cents())
	in := apporder.ChangeInput{Order: v.ID, Version: v.Version, CustomerApproved: true, Lines: []apporder.LineRequest{h.bancoLine()}, Terms: h.toTerms(sedex.ID, 2_500)}
	in.Terms.FreightCents = ptr[int64](4_000)
	if _, err := h.svc.Change(h.staff(t), in); !errors.Is(err, shared.ErrForbidden) {
		t.Fatalf("staff: err = %v, want forbidden (a paid order's change is order:manage)", err)
	}
	got, err := h.svc.Change(h.admin(t), in)
	if err != nil {
		t.Fatal(err)
	}
	// The sinal stays what was confirmed; the new frete adds to the balance.
	if o := got.Order; o.Freight.Cents() != 4_000 || o.DepositDue.Cents() != v.DepositDue.Cents() || o.BalanceDue.Cents() != v.BalanceDue.Cents()+1_500 {
		t.Errorf("after the paid change: freight %v deposit %v balance %v (was %v)", o.Freight, o.DepositDue, o.BalanceDue, v.BalanceDue)
	}
}

func TestDeposit_LeavesFreightOut(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	sedex := h.meOption(t, "3", shipping.CarrierCorreios, "SEDEX", 2_500, 2)
	h.offer(t, shipping.ProviderOK, sedex)
	terms := h.toTerms(sedex.ID, 2_500)
	q, err := h.svc.Quote(h.staff(t), apporder.QuoteInput{Lines: []apporder.LineRequest{h.bancoLine()}, Terms: terms})
	if err != nil {
		t.Fatal(err)
	}
	v := h.create(h.staff(t), t, func(in *apporder.CreateInput) { in.Terms = terms }).Order
	// 50% of the items (R$ 1.000,00), not of R$ 1.025,00.
	if q.DepositDue.Cents() != 50_000 || v.DepositDue.Cents() != 50_000 || v.Total.Cents() != 102_500 || v.BalanceDue.Cents() != 102_500 {
		t.Errorf("quote deposit %v, order deposit %v total %v balance %v", q.DepositDue, v.DepositDue, v.Total, v.BalanceDue)
	}
	if c := h.clientView(t, v.ID); c.DepositDue.Cents() != 50_000 || c.Total.Cents() != 102_500 || c.Freight.Cents() != 2_500 {
		t.Errorf("client view = deposit %v total %v freight %v", c.DepositDue, c.Total, c.Freight)
	}
	if paid := h.pay(h.staff(t), t, v, order.PaymentDeposit, 50_000); !paid.DepositPaid || !paid.DepositOwed.IsZero() {
		t.Errorf("a sinal of R$ 500,00 must be the whole sinal: paid %v, still owed %v", paid.DepositPaid, paid.DepositOwed)
	}
}

// TestDeposit_OpenOrderAfterDeploy pins what code design section 9 says: an
// open order whose sinal is still to pay asks the smaller one at once, and a
// sinal already confirmed stays what it was, capped at the new base.
func TestDeposit_OpenOrderAfterDeploy(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	// An open order with a frete: its sinal is computed, never stored.
	open := h.create(h.staff(t), t, func(in *apporder.CreateInput) {
		in.Terms = apporder.TermsInput{Handover: order.HandoverDelivery, Address: h.joao.Addresses[0].ID, FreightCents: ptr[int64](3_000)}
	}).Order
	if open.DepositDue.Cents() != 50_000 || open.DepositOwed.Cents() != 50_000 {
		t.Fatalf("open order asks %v (owed %v), want R$ 500,00 and not 515", open.DepositDue, open.DepositOwed)
	}
	// The sinal of the old formula, 50% of 1.030, stays as confirmed: below the base.
	wf, err := h.workflows.Current(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	rec := apporder.ClientOrderRecord{
		ID: open.ID, WorkflowID: wf.ID(), WorkflowVersion: wf.Version(), StatusKey: wf.Statuses()[1].Key, Handover: order.HandoverDelivery,
		Subtotal: brl(t, 100_000), Freight: brl(t, 3_000), Discount: brl(t, 0), DepositPercent: 50,
		DepositPaid: brl(t, 51_500), BalancePaid: brl(t, 0),
	}
	frozen := int64(51_500)
	rec.DepositConfirmedCents = &frozen
	v, err := apporder.NewClientOrderView(rec, wf)
	if err != nil {
		t.Fatal(err)
	}
	if v.Total.Cents() != 103_000 || v.BalanceDue.Cents() != 51_500 || !v.DepositDue.IsZero() {
		t.Errorf("frozen sinal: total %v balance %v deposit still due %v", v.Total, v.BalanceDue, v.DepositDue)
	}
	// A frozen sinal never exceeds the base: 100% with a frete froze R$ 1.030,00.
	frozen, rec.DepositPercent, rec.DepositPaid = 103_000, 100, brl(t, 0)
	rec.DepositConfirmedCents = &frozen
	v, err = apporder.NewClientOrderView(rec, wf)
	if err != nil {
		t.Fatal(err)
	}
	if v.DepositDue.Cents() != 100_000 {
		t.Errorf("a frozen sinal above the base: still due %v, want R$ 1.000,00", v.DepositDue)
	}
}

// "Marcar como entregue" with a typed code: the code is checked before the
// move, and counts as the order's code. On a carrier order only the owner or
// an admin hand over with no delivered tracking (ADR 0041), so the admin
// does here.
func TestAdvance_HandOverWithTypedCode(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	sedex := h.meOption(t, "3", shipping.CarrierCorreios, "SEDEX", 2_500, 2)
	h.offer(t, shipping.ProviderOK, sedex)
	ready := h.readyForDelivery(t, sedex)
	v := h.payBy(h.staff(t), t, ready, order.PaymentBalance, ready.BalanceDue.Cents(), order.MethodPix)
	delivery := order.HandoverDelivery

	if _, err := h.svc.Advance(h.admin(t), apporder.AdvanceInput{Order: v.ID, To: "delivered", Handover: &delivery, Version: v.Version,
		Shipment: &apporder.TrackingInput{Carrier: "correios", Code: "AA12"}}); !hasField(err, "shipment.trackingCode") {
		t.Errorf("bad code: err = %v, want shipment.trackingCode", err)
	}
	pickup := order.HandoverPickup
	for name, hv := range map[string]*order.Handover{"pickup": &pickup, "none": nil} {
		_, err := h.svc.Advance(h.admin(t), apporder.AdvanceInput{Order: v.ID, To: "delivered", Handover: hv, Version: v.Version,
			Shipment: &apporder.TrackingInput{Carrier: "correios", Code: "AA123456789BR"}})
		if !hasField(err, "shipment") {
			t.Errorf("%s: err = %v, want shipment", name, err)
		}
	}
	if len(h.shipping.TypedCodes()) != 0 {
		t.Fatal("a refused move recorded a code")
	}
	done, err := h.svc.Advance(h.admin(t), apporder.AdvanceInput{Order: v.ID, To: "delivered", Handover: &delivery, Version: v.Version,
		Shipment: &apporder.TrackingInput{Carrier: "correios", Code: "aa123456789br"}})
	if err != nil {
		t.Fatal(err)
	}
	codes := h.shipping.TypedCodes()
	if len(codes) != 1 || codes[0].Order != v.ID || codes[0].Ref.Code() != "AA123456789BR" || codes[0].Ref.Carrier() != shipping.CarrierCorreios {
		t.Fatalf("typed codes = %+v", codes)
	}
	page, err := h.svc.History(h.staff(t), done.ID, shared.PageRequest{})
	if err != nil {
		t.Fatal(err)
	}
	i := slices.IndexFunc(page.Items, func(e apporder.HistoryView) bool { return e.Kind == order.HistoryTrackingCode })
	if i < 0 || page.Items[i].TrackingCode != "AA123456789BR" || page.Items[i].CarrierName != "Correios" || page.Items[i].By == nil {
		t.Errorf("history = %+v, want a tracking_code entry by the user", page.Items)
	}
}

func TestAddTrackingCode(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	delivery := h.create(h.staff(t), t, func(in *apporder.CreateInput) {
		in.Terms = apporder.TermsInput{Handover: order.HandoverDelivery, Address: h.joao.Addresses[0].ID}
	}).Order
	in := apporder.TrackingCodeInput{Order: delivery.ID, Version: delivery.Version, Tracking: apporder.TrackingInput{Carrier: "jadlog", Code: "jd-12345"}}
	got, err := h.svc.AddTrackingCode(h.staff(t), in)
	if err != nil {
		t.Fatal(err)
	}
	ref := got.Shipment.Record.Ref
	site, _ := ref.Site()
	if ref.Code() != "JD-12345" || got.Shipment.Record.Kind != shipping.ShipmentTyped || got.Shipment.Site != site || !got.Shipment.SiteWithCode {
		t.Errorf("shipment = %+v", got.Shipment)
	}
	if !strings.HasPrefix(got.WhatsAppURL, "https://wa.me/5592981234567?text=") || got.Order.Version != delivery.Version+1 {
		t.Errorf("link %q order version %d", got.WhatsAppURL, got.Order.Version)
	}
	msgs := h.repo.Messages()
	if len(msgs) != 1 || msgs[0].Kind != apporder.MessageShipped || strings.Contains(msgs[0].Text, "/p/") ||
		!strings.Contains(msgs[0].Text, "Jadlog") || !strings.Contains(msgs[0].Text, "JD-12345") || !strings.Contains(msgs[0].Text, "Acompanhe em: "+site[:20]) {
		t.Errorf("message = %+v", msgs)
	}

	for name, tt := range map[string]struct {
		ctx  context.Context
		edit func(*apporder.TrackingCodeInput)
		want func(error) bool
	}{
		"viewer":      {h.viewer(t), nil, func(err error) bool { return errors.Is(err, shared.ErrForbidden) }},
		"bad version": {h.staff(t), func(i *apporder.TrackingCodeInput) { i.Version = 99 }, func(err error) bool { return errors.Is(err, shared.ErrVersionConflict) }},
		"no carrier":  {h.staff(t), func(i *apporder.TrackingCodeInput) { i.Tracking.Carrier = "" }, func(err error) bool { return hasField(err, "tracking.carrier") }},
		"bad code":    {h.staff(t), func(i *apporder.TrackingCodeInput) { i.Tracking.Code = "x" }, func(err error) bool { return hasField(err, "tracking.trackingCode") }},
	} {
		t.Run(name, func(t *testing.T) {
			in := apporder.TrackingCodeInput{Order: delivery.ID, Version: got.Order.Version, Tracking: apporder.TrackingInput{Carrier: "jadlog", Code: "JD-12345"}}
			if tt.edit != nil {
				tt.edit(&in)
			}
			if _, err := h.svc.AddTrackingCode(tt.ctx, in); !tt.want(err) {
				t.Errorf("err = %v", err)
			}
		})
	}
	pickup := h.create(h.staff(t), t, nil).Order
	_, err = h.svc.AddTrackingCode(h.staff(t), apporder.TrackingCodeInput{Order: pickup.ID, Version: pickup.Version, Tracking: in.Tracking})
	if !errors.Is(err, order.ErrNotDelivery) {
		t.Errorf("pickup: err = %v, want ErrNotDelivery", err)
	}
	if n := len(h.shipping.TypedCodes()); n != 1 {
		t.Errorf("%d codes recorded, want only the first", n)
	}
}

func TestSendShipmentMessage(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	delivery := h.create(h.staff(t), t, func(in *apporder.CreateInput) {
		in.Terms = apporder.TermsInput{Handover: order.HandoverDelivery, Address: h.joao.Addresses[0].ID}
	}).Order
	added, err := h.svc.AddTrackingCode(h.staff(t), apporder.TrackingCodeInput{Order: delivery.ID, Version: delivery.Version,
		Tracking: apporder.TrackingInput{Carrier: "correios", Code: "AA123456789BR"}})
	if err != nil {
		t.Fatal(err)
	}
	id := added.Shipment.Record.ID
	link, err := h.svc.SendShipmentMessage(h.staff(t), delivery.ID, id)
	if err != nil || !strings.HasPrefix(link.WhatsAppURL, "https://wa.me/5592981234567?text=") {
		t.Fatalf("link = %+v, %v", link, err)
	}
	msgs := h.repo.Messages()
	last := msgs[len(msgs)-1]
	if last.Kind != apporder.MessageShipped || strings.Contains(last.Text, "Acompanhe em") || strings.Contains(last.Text, "/p/") ||
		!strings.Contains(last.Text, "Seu pedido P-0001 foi enviado pela Correios. Código de rastreio: AA123456789BR.") {
		t.Errorf("text = %q (Correios takes no code in its address: no site line)", last.Text)
	}
	other := h.create(h.staff(t), t, nil).Order
	if _, err := h.svc.SendShipmentMessage(h.staff(t), other.ID, id); !errors.Is(err, shared.ErrNotFound) {
		t.Errorf("another order's shipment: err = %v, want not found", err)
	}
	if _, err := h.svc.SendShipmentMessage(h.viewer(t), delivery.ID, id); !errors.Is(err, shared.ErrForbidden) {
		t.Errorf("viewer: err = %v", err)
	}
	// A label not yet posted has no code to send.
	label := shared.ShipmentID(h.ids.NewID())
	h.shipping.AddShipment(shipping.ShipmentRecord{ID: label, Order: delivery.ID, Kind: shipping.ShipmentLabel, State: shipping.StateGenerated})
	if _, err := h.svc.SendShipmentMessage(h.staff(t), delivery.ID, label); !errors.Is(err, shipping.ErrShipmentState) {
		t.Errorf("label with no code: err = %v, want ErrShipmentState", err)
	}
}

// readyForDelivery makes a released delivery order taking option, whose items
// arrived and that sits in "Pronto".
func (h *harness) readyForDelivery(t *testing.T, opt shipping.Option) apporder.View {
	t.Helper()
	ctx := h.admin(t)
	v := h.released(ctx, t, func(in *apporder.CreateInput) { in.Terms = h.toTerms(opt.ID, opt.Price.Cents()) })
	v = h.walk(ctx, t, v, "awaiting_deposit", "purchasing", "items_arriving")
	v = h.arrive(ctx, t, v)
	return h.walk(ctx, t, v, "assembling", "ready")
}
