// Package fake holds in-memory versions of app/order's driven ports, for
// use case tests. Like adapter/postgres, the repository refuses calls
// outside a fake transaction and a failed transaction undoes its writes.
package fake

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"slices"
	"sync"

	apporder "github.com/bergsantana/encomendo/backend/internal/app/order"
	appshared "github.com/bergsantana/encomendo/backend/internal/app/shared"
	sharedfake "github.com/bergsantana/encomendo/backend/internal/app/shared/fake"
	"github.com/bergsantana/encomendo/backend/internal/domain/catalog"
	"github.com/bergsantana/encomendo/backend/internal/domain/customer"
	"github.com/bergsantana/encomendo/backend/internal/domain/order"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
	"github.com/bergsantana/encomendo/backend/internal/domain/shipping"
	"github.com/bergsantana/encomendo/backend/internal/domain/workflow"
)

type orderKey struct {
	tenant shared.TenantID
	id     shared.OrderID
}

// Orders is an in-memory apporder.Repository. Rows are visible only in a
// scope of their store, as tenant_isolation shows them. A store page scope
// is fenced out of every staff method, as 0021's not_store policies do: it
// gets only NextNumber and the store methods (store.go). The client
// account is written only by Claim and UnlinkClient, never by Insert or
// Update, as the column grants of 0013 and 0021 keep it.
type Orders struct {
	mu       sync.Mutex
	rows     map[orderKey]order.Record
	numbers  map[shared.TenantID]order.Number
	history  map[orderKey][]order.HistoryEntry
	marks    map[shared.TenantID][]apporder.AlertMark
	messages []apporder.Message
	stores   map[shared.TenantID]apporder.ClientStore // what the client views join
	settings apporder.Store                           // set by LinkStore
	fail     error
	raceNext bool // see ConcurrentWriteBeforeNextUpdate
	reads    int  // calls to ByID and ByIDs, see Reads

	workflows apporder.Workflows // set by Link
	customers apporder.Customers
	userNames map[shared.UserID]string
}

var _ apporder.Repository = (*Orders)(nil)

// NewOrders returns an empty repository.
func NewOrders() *Orders {
	return &Orders{
		rows: map[orderKey]order.Record{}, numbers: map[shared.TenantID]order.Number{}, history: map[orderKey][]order.HistoryEntry{},
		marks: map[shared.TenantID][]apporder.AlertMark{}, stores: map[shared.TenantID]apporder.ClientStore{},
	}
}

// errFence is what Postgres answers a store page scope on a staff table.
var errFence = errors.New("fake: a store page scope reads and writes no staff table")

// ConcurrentWriteBeforeNextUpdate makes the next Update find that someone
// else saved the order first: its stored version moves on just before the
// check, as a concurrent write would leave it.
func (r *Orders) ConcurrentWriteBeforeNextUpdate() {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.raceNext = true
}

// Fail makes every later call return err; nil heals it.
func (r *Orders) Fail(err error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.fail = err
}

func (r *Orders) enter(ctx context.Context, tenant shared.TenantID) error {
	if appshared.ScopeFrom(ctx).Store {
		return errFence
	}
	return r.enterAny(ctx, tenant)
}

// enterAny is enter without the fence, for what a store page scope may do.
func (r *Orders) enterAny(ctx context.Context, tenant shared.TenantID) error {
	if !sharedfake.InTx(ctx) {
		return appshared.ErrNoTransaction
	}
	r.mu.Lock()
	if r.fail != nil {
		r.mu.Unlock()
		return r.fail
	}
	if appshared.ScopeFrom(ctx).TenantID != tenant {
		r.mu.Unlock()
		return errors.New("fake: new row violates row-level security policy")
	}
	return nil
}

// NextNumber implements apporder.Repository.
// A store page scope may take a number too (order_counters is on 0021's
// allow-list).
func (r *Orders) NextNumber(ctx context.Context, tenant shared.TenantID) (order.Number, error) {
	if err := r.enterAny(ctx, tenant); err != nil {
		return 0, err
	}
	defer r.mu.Unlock()
	sharedfake.KeepOnRollback(ctx, &r.mu, r.numbers, tenant)
	r.numbers[tenant]++
	return r.numbers[tenant], nil
}

// Insert implements apporder.Repository.
func (r *Orders) Insert(ctx context.Context, o *order.Order) error {
	if err := r.enter(ctx, o.TenantID()); err != nil {
		return err
	}
	defer r.mu.Unlock()
	k := orderKey{o.TenantID(), o.ID()}
	if _, ok := r.rows[k]; ok {
		return fmt.Errorf("fake: order %s exists: %w", o.ID(), shared.ErrConflict)
	}
	rec := o.Record()
	if err := r.heldElsewhere(k, rec); err != nil {
		return err
	}
	rec.ClientAccount = shared.ClientAccountID{} // never written by Insert
	r.store(ctx, k, rec, o.PendingHistory())
	return nil
}

// heldElsewhere refuses a line or item id another order holds, of any
// store, as Postgres's primary keys and its ON CONFLICT guard do. The caller
// holds the lock.
func (r *Orders) heldElsewhere(k orderKey, rec order.Record) error {
	mine := map[[16]byte]bool{}
	for _, l := range rec.Lines {
		mine[l.ID] = true
		for _, it := range l.Items {
			mine[it.ID] = true
		}
	}
	for other, o := range r.rows {
		if other == k {
			continue
		}
		for _, l := range o.Lines {
			if mine[l.ID] {
				return fmt.Errorf("fake: line %s belongs to another order: %w", l.ID, shared.ErrInvalid)
			}
			for _, it := range l.Items {
				if mine[it.ID] {
					return fmt.Errorf("fake: item %s belongs to another order: %w", it.ID, shared.ErrInvalid)
				}
			}
		}
	}
	return nil
}

// Update implements apporder.Repository: the stored version must still be
// o's, and the next one is stored.
func (r *Orders) Update(ctx context.Context, o *order.Order) error {
	if err := r.enter(ctx, o.TenantID()); err != nil {
		return err
	}
	defer r.mu.Unlock()
	k := orderKey{o.TenantID(), o.ID()}
	stored, ok := r.rows[k]
	if !ok {
		return apporder.ErrNotFound
	}
	if r.raceNext {
		r.raceNext = false
		stored.Version++
		r.rows[k] = stored
	}
	if stored.Version != o.Version() {
		return shared.ErrVersionConflict
	}
	rec := o.Record()
	if err := r.heldElsewhere(k, rec); err != nil {
		return err
	}
	// Update never writes the client account: a claim made since the read
	// stays (models.Order keeps the column read-only).
	rec.ClientAccount = stored.ClientAccount
	rec.Version++
	r.store(ctx, k, rec, o.PendingHistory())
	return nil
}

func (r *Orders) store(ctx context.Context, k orderKey, rec order.Record, pending []order.HistoryEntry) {
	sharedfake.KeepOnRollback(ctx, &r.mu, r.rows, k)
	sharedfake.KeepOnRollback(ctx, &r.mu, r.history, k)
	r.rows[k] = rec
	r.history[k] = append(slices.Clone(r.history[k]), pending...)
}

// Reads returns how many times ByID and ByIDs were called: a test of a read
// that must load many orders at once counts it.
func (r *Orders) Reads() int {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.reads
}

// ByID implements apporder.Repository.
func (r *Orders) ByID(ctx context.Context, tenant shared.TenantID, id shared.OrderID) (order.Record, error) {
	if err := r.enter(ctx, tenant); err != nil {
		return order.Record{}, err
	}
	defer r.mu.Unlock()
	r.reads++
	rec, ok := r.rows[orderKey{tenant, id}]
	if !ok {
		return order.Record{}, apporder.ErrNotFound
	}
	return rec, nil
}

// ByIDs implements apporder.Repository: one read, counted once by Reads.
func (r *Orders) ByIDs(ctx context.Context, tenant shared.TenantID, ids []shared.OrderID) ([]order.Record, error) {
	if err := r.enter(ctx, tenant); err != nil {
		return nil, err
	}
	defer r.mu.Unlock()
	r.reads++
	var out []order.Record
	seen := make(map[shared.OrderID]bool, len(ids))
	for _, id := range ids {
		if seen[id] {
			continue
		}
		seen[id] = true
		if rec, ok := r.rows[orderKey{tenant, id}]; ok {
			out = append(out, rec)
		}
	}
	return out, nil
}

// AddMessage implements apporder.Repository.
func (r *Orders) AddMessage(ctx context.Context, m apporder.Message) error {
	if err := refuseStore(ctx); err != nil {
		return err
	}
	if !sharedfake.InTx(ctx) {
		return appshared.ErrNoTransaction
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.fail != nil {
		return r.fail
	}
	before := len(r.messages)
	sharedfake.OnRollback(ctx, func() {
		r.mu.Lock()
		defer r.mu.Unlock()
		r.messages = r.messages[:before]
	})
	r.messages = append(r.messages, m)
	return nil
}

// Stored returns the committed record of an order, for assertions.
func (r *Orders) Stored(tenant shared.TenantID, id shared.OrderID) (order.Record, bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	rec, ok := r.rows[orderKey{tenant, id}]
	return rec, ok
}

// DropDocument removes an order's own CPF or CNPJ, so a test holds an order
// made before ADR 0042, which keeps none.
func (r *Orders) DropDocument(tenant shared.TenantID, id shared.OrderID) {
	r.mu.Lock()
	defer r.mu.Unlock()
	k := orderKey{tenant, id}
	rec := r.rows[k]
	rec.Document, rec.DocumentDiffers = customer.Document{}, false
	r.rows[k] = rec
}

// DropCheckout removes a store page order's checkout term, so a test holds
// an order placed before ADR 0048, which keeps none (choice B).
func (r *Orders) DropCheckout(tenant shared.TenantID, id shared.OrderID) {
	r.mu.Lock()
	defer r.mu.Unlock()
	k := orderKey{tenant, id}
	rec := r.rows[k]
	rec.Checkout = nil
	r.rows[k] = rec
}

// Written returns the history written for an order, oldest first, for
// assertions; History is the repository query.
func (r *Orders) Written(tenant shared.TenantID, id shared.OrderID) []order.HistoryEntry {
	r.mu.Lock()
	defer r.mu.Unlock()
	return slices.Clone(r.history[orderKey{tenant, id}])
}

// Messages returns every recorded message, oldest first.
func (r *Orders) Messages() []apporder.Message {
	r.mu.Lock()
	defer r.mu.Unlock()
	return slices.Clone(r.messages)
}

// CatalogItem is an item the fake catalog sells.
type CatalogItem struct {
	ID       shared.ItemID
	Name     string
	Mode     catalog.SourcingMode
	Price    shared.Money
	LeadDays int
	Sourcing order.Sourcing
	Options  []order.ChosenOption // the choices clients may pick
	Archived bool
	// Published is "No portal": StoreLines sells only published items.
	Published bool
	// PriceOnRequest is "Preço sob consulta": no line sells it (ADR 0037).
	PriceOnRequest bool
	// NoDeposit is "Pede sinal" off (ADR 0039): the zero item asks, as a
	// new catalog item does.
	NoDeposit bool
	// Package is "Peso e medidas", nil for none (ADR 0038).
	Package *shipping.Package
}

// CatalogKit is a kit the fake catalog sells at a fixed price; swaps are not
// modelled (app/catalog's tests cover them).
type CatalogKit struct {
	ID       shared.KitID
	Name     string
	Price    shared.Money
	Items    map[shared.ItemID]int // item → quantity
	Order    []shared.ItemID
	Assembly *int
	// Published is "No portal": StoreLines sells only published kits.
	Published bool
	// PriceOnRequest is "Preço sob consulta": no line sells it (ADR 0037).
	PriceOnRequest bool
	// Package is the kit's own "Peso e medidas", nil to ship its items.
	Package *shipping.Package
}

// Catalog is an apporder.Catalog over fixtures.
type Catalog struct {
	mu            sync.Mutex
	items         map[shared.ItemID]CatalogItem
	kits          map[shared.KitID]CatalogKit
	sourcingCalls int
}

var _ apporder.Catalog = (*Catalog)(nil)

// NewCatalog returns an empty catalog.
func NewCatalog() *Catalog {
	return &Catalog{items: map[shared.ItemID]CatalogItem{}, kits: map[shared.KitID]CatalogKit{}}
}

// AddItem adds or replaces an item.
func (c *Catalog) AddItem(it CatalogItem) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.items[it.ID] = it
}

// PublishItem marks item "No portal"; an unknown id is ignored.
func (c *Catalog) PublishItem(id shared.ItemID) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if it, ok := c.items[id]; ok {
		it.Published = true
		c.items[id] = it
	}
}

// SetAsksDeposit turns the item's "Pede sinal" on or off (ADR 0039); an
// unknown id is ignored.
func (c *Catalog) SetAsksDeposit(id shared.ItemID, asks bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if it, ok := c.items[id]; ok {
		it.NoDeposit = !asks
		c.items[id] = it
	}
}

// SetCost changes item's cost from now on, as the owner editing the
// catalog would.
func (c *Catalog) SetCost(id shared.ItemID, cost shared.Money) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if it, ok := c.items[id]; ok {
		it.Sourcing.Cost = &cost
		c.items[id] = it
	}
}

// SetPackage gives item id its "Peso e medidas", or none with nil; an
// unknown id is ignored.
func (c *Catalog) SetPackage(id shared.ItemID, p *shipping.Package) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if it, ok := c.items[id]; ok {
		it.Package = p
		c.items[id] = it
	}
}

// AddKit adds or replaces a kit.
func (c *Catalog) AddKit(k CatalogKit) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.kits[k.ID] = k
}

// OrderLines implements apporder.Catalog: (price + chosen extras) ×
// quantity for a loose item, the kit price plus extras for a kit.
func (c *Catalog) OrderLines(ctx context.Context, reqs []apporder.LineRequest) ([]order.LineSpec, error) {
	if err := refuseStore(ctx); err != nil {
		return nil, err
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	out := make([]order.LineSpec, 0, len(reqs))
	for i, r := range reqs {
		if err := c.onRequest(i, r); err != nil {
			return nil, err
		}
		l, err := c.line(r)
		if err != nil {
			return nil, err
		}
		out = append(out, l)
	}
	return out, nil
}

// MsgPriceOnRequest is app/catalog's refusal of a line on request.
const MsgPriceOnRequest = "Este item está com preço sob consulta. Defina um preço para vendê-lo."

// onRequest refuses line i when its item or kit is on request, with the
// field error app/catalog's line facts give (ADR 0037).
func (c *Catalog) onRequest(i int, r apporder.LineRequest) error {
	if c.items[r.Item].PriceOnRequest || c.kits[r.Kit].PriceOnRequest {
		return shared.NewValidationError(shared.FieldError{Field: fmt.Sprintf("lines[%d]", i), Message: MsgPriceOnRequest})
	}
	return nil
}

func (c *Catalog) line(r apporder.LineRequest) (order.LineSpec, error) {
	if r.Kit.IsZero() {
		it, err := c.item(r.Item, r.Quantity, r.Options)
		if err != nil {
			return order.LineSpec{}, err
		}
		price, err := catalog.PriceWithOptions(it.Snapshot.UnitPrice, extras(it.Snapshot.Options), r.Quantity)
		return order.LineSpec{Price: price, Items: []order.ItemSpec{it}, AsksDeposit: !c.items[r.Item].NoDeposit}, err
	}
	k, ok := c.kits[r.Kit]
	if !ok {
		return order.LineSpec{}, catalog.ErrKitNotFound
	}
	l := order.LineSpec{Kit: &order.KitSnapshot{Kit: k.ID, Name: k.Name}, Price: k.Price, AssemblyDays: k.Assembly}
	for _, id := range k.Order {
		it, err := c.item(id, k.Items[id], r.Options)
		if err != nil {
			return order.LineSpec{}, err
		}
		if l.Price, err = catalog.AddOptionExtras(l.Price, extras(it.Snapshot.Options), k.Items[id]); err != nil {
			return order.LineSpec{}, err
		}
		l.Items = append(l.Items, it)
		// A kit asks when any of its items does (ADR 0039, choice B).
		l.AsksDeposit = l.AsksDeposit || !c.items[id].NoDeposit
	}
	return l, nil
}

func extras(options []order.ChosenOption) []shared.Money {
	out := make([]shared.Money, len(options))
	for i, o := range options {
		out[i] = o.ExtraPrice
	}
	return out
}

func (c *Catalog) item(id shared.ItemID, qty int, choices []apporder.OptionChoice) (order.ItemSpec, error) {
	it, ok := c.items[id]
	switch {
	case !ok:
		return order.ItemSpec{}, catalog.ErrItemNotFound
	case it.Archived:
		return order.ItemSpec{}, &catalog.ArchivedItemsError{Items: []shared.ItemID{id}}
	}
	snap := order.ItemSnapshot{CatalogItem: id, Name: it.Name, SourcingMode: it.Mode, UnitPrice: it.Price, Quantity: qty, LeadDays: it.LeadDays}
	for _, ch := range choices {
		for _, o := range it.Options {
			if ch.Item == id && ch.Option == o.Option && ch.Choice == o.Choice {
				snap.Options = append(snap.Options, o)
			}
		}
	}
	return order.ItemSpec{Snapshot: snap, Sourcing: it.Sourcing}, nil
}

// Customers is an apporder.Customers in memory, for one store. Like the
// staff-only customers table, it refuses a store page scope everything but
// ForStoreOrder (store_customer), which also keeps the store of each
// customer it makes, so a phone is matched within one store only.
type Customers struct {
	mu      sync.Mutex
	byID    map[shared.CustomerID]apporder.CustomerFacts
	storeOf map[shared.CustomerID]shared.TenantID
	next    func() shared.ID
}

var _ apporder.Customers = (*Customers)(nil)

// NewCustomers returns a store with no customers; next makes new ids.
func NewCustomers(next func() shared.ID) *Customers {
	return &Customers{
		byID: map[shared.CustomerID]apporder.CustomerFacts{}, storeOf: map[shared.CustomerID]shared.TenantID{}, next: next,
	}
}

// NameIn returns the stored name of customer id, and whether it exists in
// tenant: one Add stored is in every store, one AddIn or ForStoreOrder made
// only in its own store.
func (f *Customers) NameIn(tenant shared.TenantID, id shared.CustomerID) (string, bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	c, ok := f.byID[id]
	if store, made := f.storeOf[id]; made && store != tenant {
		return "", false
	}
	return c.Name, ok
}

// AddIn stores c as a customer of tenant only, as the team registers one:
// ForStoreOrder finds it in that store and in no other.
func (f *Customers) AddIn(tenant shared.TenantID, c apporder.CustomerFacts) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.byID[c.ID] = c
	f.storeOf[c.ID] = tenant
}

// Add stores c, in every store: the fake is one store's.
func (f *Customers) Add(c apporder.CustomerFacts) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.byID[c.ID] = c
}

// Get implements apporder.Customers.
func (f *Customers) Get(ctx context.Context, id shared.CustomerID) (apporder.CustomerFacts, error) {
	if err := refuseStore(ctx); err != nil {
		return apporder.CustomerFacts{}, err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	c, ok := f.byID[id]
	if !ok {
		return apporder.CustomerFacts{}, fmt.Errorf("fake: customer %s: %w", id, shared.ErrNotFound)
	}
	return c, nil
}

// FindOrCreate implements apporder.Customers. A customer it creates, or the
// document it fills, goes away when the caller's transaction fails, as in
// Postgres. doc is required (shared.ErrInvalid otherwise), as app/customer
// requires one on create.
func (f *Customers) FindOrCreate(ctx context.Context, name, phone string, doc customer.Document) (apporder.CustomerFacts, error) {
	if err := refuseStore(ctx); err != nil {
		return apporder.CustomerFacts{}, err
	}
	if doc.IsZero() {
		return apporder.CustomerFacts{}, fmt.Errorf("fake: a customer without a document: %w", shared.ErrInvalid)
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, c := range f.byID {
		if c.Phone == phone {
			return f.fill(ctx, c, doc), nil
		}
	}
	c := apporder.CustomerFacts{ID: shared.CustomerID(f.next()), Name: name, Phone: phone, Document: doc}
	sharedfake.KeepOnRollback(ctx, &f.mu, f.byID, c.ID)
	f.byID[c.ID] = c
	return c, nil
}

// FillDocument implements apporder.Customers: doc for a customer without
// one, kept until the caller's transaction fails.
func (f *Customers) FillDocument(ctx context.Context, id shared.CustomerID, doc customer.Document) (apporder.CustomerFacts, error) {
	if err := refuseStore(ctx); err != nil {
		return apporder.CustomerFacts{}, err
	}
	if doc.IsZero() {
		return apporder.CustomerFacts{}, fmt.Errorf("fake: fill no document: %w", shared.ErrInvalid)
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	c, ok := f.byID[id]
	if !ok {
		return apporder.CustomerFacts{}, fmt.Errorf("fake: customer %s: %w", id, shared.ErrNotFound)
	}
	return f.fill(ctx, c, doc), nil
}

// fill gives c doc when it has none; f.mu is held.
func (f *Customers) fill(ctx context.Context, c apporder.CustomerFacts, doc customer.Document) apporder.CustomerFacts {
	if !c.Document.IsZero() {
		return c
	}
	sharedfake.KeepOnRollback(ctx, &f.mu, f.byID, c.ID)
	c.Document = doc
	f.byID[c.ID] = c
	return c
}

// AddAddress implements apporder.Customers with the real checks of
// customer.CheckNewAddress (fields, limit of 10). The address it adds goes
// away when the caller's transaction fails, as in Postgres.
func (f *Customers) AddAddress(ctx context.Context, id shared.CustomerID, a order.DeliveryAddress) (order.DeliveryAddress, error) {
	if err := refuseStore(ctx); err != nil {
		return order.DeliveryAddress{}, err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	c, ok := f.byID[id]
	if !ok {
		return order.DeliveryAddress{}, fmt.Errorf("fake: customer %s: %w", id, shared.ErrNotFound)
	}
	a.ID = shared.AddressID(f.next())
	checked, err := customer.CheckNewAddress(len(c.Addresses), customer.AddressSpec(a))
	if err != nil {
		return order.DeliveryAddress{}, err
	}
	sharedfake.KeepOnRollback(ctx, &f.mu, f.byID, id)
	added := order.DeliveryAddress(checked)
	c.Addresses = append(append([]order.DeliveryAddress(nil), c.Addresses...), added)
	f.byID[id] = c
	return added, nil
}

// Count returns how many customers the store has.
func (f *Customers) Count() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.byID)
}

// Workflows is an apporder.Workflows: a current workflow and every version
// it was given.
type Workflows struct {
	mu       sync.Mutex
	current  workflow.Workflow
	versions []workflow.Workflow
}

var _ apporder.Workflows = (*Workflows)(nil)

// NewWorkflows returns a source whose current workflow is wf.
func NewWorkflows(wf workflow.Workflow) *Workflows {
	return &Workflows{current: wf, versions: []workflow.Workflow{wf}}
}

// Choose makes wf the current workflow, as the owner's choice in settings.
func (f *Workflows) Choose(wf workflow.Workflow) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.current = wf
	f.versions = append(f.versions, wf)
}

// Current implements apporder.Workflows.
func (f *Workflows) Current(context.Context) (workflow.Workflow, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.current, nil
}

// Get implements apporder.Workflows.
func (f *Workflows) Get(_ context.Context, id shared.WorkflowID, version int) (workflow.Workflow, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, w := range f.versions {
		if w.ID() == id && w.Version() == version {
			return w, nil
		}
	}
	return workflow.Workflow{}, fmt.Errorf("fake: workflow %s v%d: %w", id, version, shared.ErrNotFound)
}

// Store is an apporder.Store whose facts a test sets.
type Store struct {
	mu    sync.Mutex
	facts apporder.StoreFacts
}

// NewStore returns a store whose facts are f.
func NewStore(f apporder.StoreFacts) *Store { return &Store{facts: f} }

// Facts implements apporder.Store.
func (s *Store) Facts(context.Context) (apporder.StoreFacts, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.facts, nil
}

// SetPurchaseBeforeDeposit turns "Liberar compras antes do sinal" on or off.
func (s *Store) SetPurchaseBeforeDeposit(on bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.facts.PurchaseBeforeDeposit = on
}

// Tracking builds tracking URLs on a test domain.
type Tracking struct{}

// URL implements apporder.TrackingURLs.
func (Tracking) URL(slug string, token shared.Secret) (string, error) {
	return "https://" + slug + ".encomendo.test/p/" + token.Reveal(), nil
}

// PageURL implements apporder.TrackingURLs.
func (Tracking) PageURL(slug string) (string, error) {
	return "https://" + slug + ".encomendo.test/", nil
}

// WhatsApp builds wa.me links.
type WhatsApp struct{}

// Link implements apporder.WhatsApp.
func (WhatsApp) Link(phone, text string) (string, error) {
	if text == "" {
		return "https://wa.me/" + phone, nil
	}
	return "https://wa.me/" + phone + "?text=" + url.QueryEscape(text), nil
}

// StaffNames implements apporder.Repository, with the names set by
// AddUser.
func (r *Orders) StaffNames(ctx context.Context, ids []shared.UserID) (map[shared.UserID]string, error) {
	if err := refuseStore(ctx); err != nil {
		return nil, err
	}
	if !sharedfake.InTx(ctx) {
		return nil, appshared.ErrNoTransaction
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	out := map[shared.UserID]string{}
	for _, id := range ids {
		if name, ok := r.userNames[id]; ok {
			out[id] = name
		}
	}
	return out, nil
}

// Edit changes the store's facts, as the owner's Configurações would.
func (s *Store) Edit(change func(*apporder.StoreFacts)) {
	s.mu.Lock()
	defer s.mu.Unlock()
	change(&s.facts)
}

// Online is an apporder.OnlineAccount whose answer the test sets per
// store: whether its Asaas account is approved (ADR 0046). It answers for
// the scope's store, as store_takes_online does.
type Online struct {
	mu       sync.Mutex
	approved map[shared.TenantID]bool
	fail     error
}

var _ apporder.OnlineAccount = (*Online)(nil)

// NewOnline returns an account where no store is approved.
func NewOnline() *Online { return &Online{approved: map[shared.TenantID]bool{}} }

// Set says whether tenant's account is approved.
func (o *Online) Set(tenant shared.TenantID, approved bool) {
	o.mu.Lock()
	defer o.mu.Unlock()
	o.approved[tenant] = approved
}

// Fail makes every later call return err.
func (o *Online) Fail(err error) {
	o.mu.Lock()
	defer o.mu.Unlock()
	o.fail = err
}

// TakesOnline implements apporder.OnlineAccount, in the caller's
// transaction.
func (o *Online) TakesOnline(ctx context.Context) (bool, error) {
	if !sharedfake.InTx(ctx) {
		return false, appshared.ErrNoTransaction
	}
	o.mu.Lock()
	defer o.mu.Unlock()
	if o.fail != nil {
		return false, o.fail
	}
	return o.approved[appshared.ScopeFrom(ctx).TenantID], nil
}
