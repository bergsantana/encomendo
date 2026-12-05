package testkit

import (
	"slices"
	"sync/atomic"
	"testing"
	"time"

	"github.com/bergsantana/encomendo/backend/internal/domain/catalog"
	"github.com/bergsantana/encomendo/backend/internal/domain/customer"
	"github.com/bergsantana/encomendo/backend/internal/domain/order"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
	"github.com/bergsantana/encomendo/backend/internal/domain/shipping"
	"github.com/bergsantana/encomendo/backend/internal/domain/workflow"
)

var idSeq atomic.Int64

// NextID returns a fresh, valid id: tests that build several aggregates get
// distinct ids without a random source.
func NextID() shared.ID {
	return shared.NewV7(1_700_000_000_000+idSeq.Add(1), [10]byte{9})
}

// BRL returns cents in reais, failing t on error.
func BRL(t testing.TB, cents int64) shared.Money {
	t.Helper()
	m, err := shared.NewMoney(cents, "BRL")
	if err != nil {
		t.Fatal(err)
	}
	return m
}

// Date parses "YYYY-MM-DD", failing t on error.
func Date(t testing.TB, s string) shared.CivilDate {
	t.Helper()
	d, err := shared.ParseCivilDate(s)
	if err != nil {
		t.Fatal(err)
	}
	return d
}

// Staff returns a backoffice principal with role in tenant, failing t on
// error.
func Staff(t testing.TB, tenant shared.TenantID, role shared.Role) shared.Principal {
	t.Helper()
	p, err := shared.NewBackofficePrincipal(shared.UserID(NextID()), tenant, role)
	if err != nil {
		t.Fatal(err)
	}
	return p
}

// ItemOpts describes one loose item for OrderBuilder.WithItem.
type ItemOpts struct {
	Name     string
	Mode     catalog.SourcingMode // default to_order
	Price    int64                // unit price in cents; default 100_000 (R$ 1.000,00)
	Quantity int                  // default 1
	LeadDays int
	Cost     *int64 // per unit, in cents; nil for unknown
	Backup   *order.BackupSource
	Options  []order.ChosenOption
}

// OrderBuilder builds an order.NewSpec with sensible defaults: the
// encomenda_montagem preset, today 2026-12-01, pickup, a 50% deposit, 3
// assembly days and 2 days of margin. Each With method changes one thing.
type OrderBuilder struct {
	spec    order.NewSpec
	wf      func(testing.TB) workflow.Workflow
	items   []ItemOpts
	lines   []order.LineSpec
	termsFn func(*order.Terms)
	store   bool
	// beforeTerm restores the store page order without its checkout term,
	// as one placed before ADR 0048 is stored (PlacedBeforeTheTerm).
	beforeTerm bool
	// freight is a typed frete (WithFreight); quoted a quoted one
	// (WithShipping), from Melhor Envio when carrier (WithCarrier).
	freight *int64
	quoted  *int64
	carrier bool
}

// SaoPauloCEP is a CEP of the state SaoPauloUF, the default delivery address.
const (
	SaoPauloCEP = "01310100"
	SaoPauloUF  = "SP"
)

// Address returns a delivery address in cep and state with a fresh id. The
// state must be the CEP's UF, as Terms checks it (shipping.StateOfCEP).
func Address(cep, state string) *order.DeliveryAddress {
	return &order.DeliveryAddress{
		ID: shared.AddressID(NextID()), Label: "Casa", CEP: cep, Street: "Rua A", Number: "10",
		District: "Centro", City: "Cidade", State: state,
	}
}

// WithFreight makes the order a delivery to the default address with a frete
// typed by staff, in cents (ADR 0030).
func (b *OrderBuilder) WithFreight(cents int64) *OrderBuilder {
	b.freight = &cents
	return b
}

// WithShipping makes the order a delivery to the default address whose frete
// is a quoted table option of priceCents, snapshotted for the order's final
// lines (ADR 0038). A store page order takes it too: its frete is the price.
func (b *OrderBuilder) WithShipping(priceCents int64) *OrderBuilder {
	b.quoted = &priceCents
	return b
}

// WithCarrier makes the order a carrier order (ADR 0041): a delivery to the
// default address whose frete is a quoted Melhor Envio option (Correios
// SEDEX, 3 days) of priceCents, snapshotted for the order's final lines.
func (b *OrderBuilder) WithCarrier(priceCents int64) *OrderBuilder {
	b.quoted, b.carrier = &priceCents, true
	return b
}

// CarrierChoice returns the choice of a Melhor Envio option (Correios SEDEX,
// 3 days) priced priceCents, quoted for cep at 2026-12-01 for the lines
// whose key is linesKey.
func CarrierChoice(t testing.TB, priceCents int64, cep, linesKey string) shipping.Choice {
	t.Helper()
	opt := shipping.Option{
		ID: shipping.MelhorEnvioOptionID("2"), Source: shipping.SourceMelhorEnvio, Service: "2",
		Carrier: shipping.CarrierCorreios, CarrierName: "Correios", ServiceName: "SEDEX", Price: BRL(t, priceCents), Days: 3,
	}
	c, err := shipping.NewChoice(opt, cep, time.Date(2026, 12, 1, 15, 0, 0, 0, time.UTC), linesKey)
	if err != nil {
		t.Fatal(err)
	}
	return c
}

// ShippingChoice returns the choice of a table option priced priceCents,
// quoted for cep at 2026-12-01 for the lines whose key is linesKey.
func ShippingChoice(t testing.TB, priceCents int64, cep, linesKey string) shipping.Choice {
	t.Helper()
	id := shared.ShippingRuleID(NextID())
	opt := shipping.Option{
		ID: shipping.RuleOptionID(id), Source: shipping.SourceTable, Service: id.String(),
		ServiceName: "Entrega local", Price: BRL(t, priceCents), Days: 2,
	}
	c, err := shipping.NewChoice(opt, cep, time.Date(2026, 12, 1, 15, 0, 0, 0, time.UTC), linesKey)
	if err != nil {
		t.Fatal(err)
	}
	return c
}

// FromStore makes the order a store page order (ADR 0033): no staff
// author, the client's contact "Ana Cliente", no sourcing snapshot, and the
// checkout term every new store page order is placed under (ADR 0048
// section 2): it waits for its payment for 24 hours.
func (b *OrderBuilder) FromStore() *OrderBuilder {
	b.store = true
	return b
}

// PaidAtCheckout says, where a test means it, that the store page order
// waits for its payment at checkout (ADR 0046). FromStore already places it
// so; use it with FromStore.
func (b *OrderBuilder) PaidAtCheckout() *OrderBuilder {
	b.store = true
	return b
}

// PlacedBeforeTheTerm makes a store page order as one placed before ADR
// 0048 is stored: no checkout term, which order.New no longer makes, so
// Build restores it without one (choice B). Its pending history and events
// are dropped with the restore. Use it with FromStore.
func (b *OrderBuilder) PlacedBeforeTheTerm() *OrderBuilder {
	b.store, b.beforeTerm = true, true
	return b
}

// WithDocument gives the order its own CPF or CNPJ (ADR 0042), typed as a
// person would; differs marks a store page order whose customer already had
// another one.
func (b *OrderBuilder) WithDocument(t testing.TB, kind, value string, differs bool) *OrderBuilder {
	t.Helper()
	d, err := customer.ParseDocument("document", kind, value)
	if err != nil {
		t.Fatal(err)
	}
	b.spec.Document, b.spec.DocumentDiffers = d, differs
	return b
}

// NewOrder starts an order builder.
func NewOrder() *OrderBuilder {
	tenant := shared.TenantID(NextID())
	return &OrderBuilder{
		spec: order.NewSpec{
			Tenant: tenant, ID: shared.OrderID(NextID()), Number: 1, Customer: shared.CustomerID(NextID()),
			Tracking: shared.SecretHash{1},
			Now:      time.Date(2026, 12, 1, 15, 0, 0, 0, time.UTC),
		},
		wf: func(t testing.TB) workflow.Workflow { return Preset(t, PresetEncomendaMontagem) },
	}
}

// WithPreset uses the launch preset with key, at its latest version.
func (b *OrderBuilder) WithPreset(key string) *OrderBuilder {
	b.wf = func(t testing.TB) workflow.Workflow { return Preset(t, key) }
	return b
}

// WithWorkflow uses wf, such as a preset at version 1 (LegacyPreset).
func (b *OrderBuilder) WithWorkflow(wf workflow.Workflow) *OrderBuilder {
	b.wf = func(testing.TB) workflow.Workflow { return wf }
	return b
}

// WithItems adds n loose to_order items, each R$ 1.000,00 with 5 lead days.
func (b *OrderBuilder) WithItems(n int) *OrderBuilder {
	for range n {
		b.items = append(b.items, ItemOpts{LeadDays: 5})
	}
	return b
}

// WithItem adds one loose item.
func (b *OrderBuilder) WithItem(o ItemOpts) *OrderBuilder {
	b.items = append(b.items, o)
	return b
}

// WithLine adds a line spec as it is.
func (b *OrderBuilder) WithLine(l order.LineSpec) *OrderBuilder {
	b.lines = append(b.lines, l)
	return b
}

// WithTerms changes the terms after the defaults are set.
func (b *OrderBuilder) WithTerms(f func(*order.Terms)) *OrderBuilder {
	prev := b.termsFn
	b.termsFn = func(t *order.Terms) {
		if prev != nil {
			prev(t)
		}
		f(t)
	}
	return b
}

// By sets who makes the order.
func (b *OrderBuilder) By(p shared.Principal) *OrderBuilder {
	b.spec.By = p
	return b
}

// Spec returns the order.NewSpec the builder holds.
func (b *OrderBuilder) Spec(t testing.TB) order.NewSpec {
	t.Helper()
	s := b.spec
	s.Workflow = b.wf(t)
	s.Today = DateOf(s.Now)
	if s.By.IsZero() && !b.store {
		s.By = Staff(t, s.Tenant, shared.RoleOwner)
	}
	s.Terms = order.Terms{
		Handover: order.HandoverPickup, Freight: BRL(t, 0), Discount: BRL(t, 0),
		DepositPercent: 50, AssemblyDays: 3, SafetyMarginDays: 2,
	}
	if b.termsFn != nil {
		b.termsFn(&s.Terms)
	}
	s.Lines = append(s.Lines, b.lines...)
	items := b.items
	if len(items) == 0 && len(b.lines) == 0 {
		items = []ItemOpts{{LeadDays: 5}}
	}
	for _, o := range items {
		s.Lines = append(s.Lines, LooseLine(t, o))
	}
	b.applyFreight(t, &s)
	if b.store {
		storeSpec(t, &s)
	}
	return s
}

// applyFreight sets the delivery terms WithFreight and WithShipping ask for,
// after the lines are known, because a quote is keyed by them. It runs
// after WithTerms, so a test may still override.
func (b *OrderBuilder) applyFreight(t testing.TB, s *order.NewSpec) {
	t.Helper()
	if b.freight == nil && b.quoted == nil {
		return
	}
	s.Terms.Handover = order.HandoverDelivery
	if s.Terms.Address == nil {
		s.Terms.Address = Address(SaoPauloCEP, SaoPauloUF)
	}
	if b.freight != nil {
		s.Terms.Freight = BRL(t, *b.freight)
	}
	if b.quoted != nil {
		choice := ShippingChoice
		if b.carrier {
			choice = CarrierChoice
		}
		c := choice(t, *b.quoted, s.Terms.Address.CEP, order.LinesKey(s.Lines))
		s.Terms.Shipping, s.Terms.Freight = &c, c.Option.Price
	}
}

// storeSpec turns s into a store page order's spec: what the store page
// can ask, with every item's sourcing left for the team's first save.
func storeSpec(t testing.TB, s *order.NewSpec) {
	t.Helper()
	contact, err := order.NewPlacedContact("Ana Cliente", "ana@example.com", "")
	if err != nil {
		t.Fatal(err)
	}
	s.Origin, s.Contact, s.By, s.Checkout = order.OriginStore, &contact, shared.Principal{}, true
	lines := make([]order.LineSpec, len(s.Lines))
	for i, l := range s.Lines {
		l.Items = slices.Clone(l.Items)
		for j := range l.Items {
			l.Items[j].Sourcing = order.Sourcing{}
		}
		lines[i] = l
	}
	s.Lines = lines
}

// Build makes the order, failing t on error.
func (b *OrderBuilder) Build(t testing.TB) *order.Order {
	t.Helper()
	o, err := order.New(b.Spec(t))
	if err != nil {
		t.Fatalf("build order: %v", err)
	}
	if !b.beforeTerm {
		return o
	}
	r := o.Record()
	r.Checkout = nil
	old, err := order.Restore(r, o.Workflow())
	if err != nil {
		t.Fatalf("restore the order without its checkout term: %v", err)
	}
	return old
}

// LooseLine returns a line of one loose item, priced at unit price plus
// options times quantity.
func LooseLine(t testing.TB, o ItemOpts) order.LineSpec {
	t.Helper()
	o = withItemDefaults(o)
	unit := o.Price
	for _, c := range o.Options {
		unit += c.ExtraPrice.Cents()
	}
	return order.LineSpec{
		ID: shared.OrderLineID(NextID()), Price: BRL(t, unit*int64(o.Quantity)),
		Items: []order.ItemSpec{ItemSpec(t, o)},
	}
}

// ItemSpec returns an order.ItemSpec for o, with a fresh id.
func ItemSpec(t testing.TB, o ItemOpts) order.ItemSpec {
	t.Helper()
	o = withItemDefaults(o)
	src := order.Sourcing{Backup: o.Backup}
	if o.Mode != catalog.ModeInHouse {
		src.Supplier, src.SupplierName = shared.SupplierID(NextID()), "Fornecedor "+o.Name
	}
	if o.Cost != nil {
		c := BRL(t, *o.Cost)
		src.Cost = &c
	}
	return order.ItemSpec{
		ID: shared.OrderItemID(NextID()),
		Snapshot: order.ItemSnapshot{
			CatalogItem: shared.ItemID(NextID()), Name: o.Name, SourcingMode: o.Mode,
			UnitPrice: BRL(t, o.Price), Quantity: o.Quantity, Options: o.Options, LeadDays: o.LeadDays,
		},
		Sourcing: src,
	}
}

func withItemDefaults(o ItemOpts) ItemOpts {
	if o.Name == "" {
		o.Name = "Item"
	}
	if o.Mode == "" {
		o.Mode = catalog.ModeToOrder
	}
	if o.Price == 0 {
		o.Price = 100_000
	}
	if o.Quantity == 0 {
		o.Quantity = 1
	}
	return o
}

// DateOf returns the day t falls on in UTC; builders use UTC noon-ish
// times so the day is the same in every Brazilian zone.
func DateOf(t time.Time) shared.CivilDate { return shared.DateOf(t, time.UTC) }
