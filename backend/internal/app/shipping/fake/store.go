package fake

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"sync"
	"time"

	appshared "github.com/bergsantana/encomendo/backend/internal/app/shared"
	sharedfake "github.com/bergsantana/encomendo/backend/internal/app/shared/fake"
	appshipping "github.com/bergsantana/encomendo/backend/internal/app/shipping"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
	"github.com/bergsantana/encomendo/backend/internal/domain/shipping"
)

// ErrWrongScope is what a repository returns for a call from a scope the
// database would not let reach the table. It matches shared.ErrForbidden.
var ErrWrongScope = fmt.Errorf("fake shipping store: this scope cannot reach the table: %w", shared.ErrForbidden)

type eventRow struct {
	tenant   shared.TenantID
	shipment shared.ShipmentID
	event    shipping.TrackingEvent
	applied  time.Time
}

type clientLink struct{ account shared.ClientAccountID }

type freightRow struct {
	tenant  shared.TenantID
	freight appshipping.OrderFreight
}

// Store is the in-memory rows of the shipping context: settings with their
// rules, the Melhor Envio connection, shipments and their events. Like
// adapter/postgres it needs a fake transaction, keeps stores apart by the
// scope's tenant, shuts the store page out of everything but the source, the
// rules and the client view, keeps one live label per order and volume, raises
// versions, and undoes a failed transaction.
type Store struct {
	mu        sync.Mutex
	clock     appshared.Clock
	ids       appshared.IDGenerator
	settings  map[shared.TenantID]shipping.SettingsRecord
	conns     map[shared.TenantID]shipping.ConnectionRecord
	shipments map[shared.ShipmentID]shipping.ShipmentRecord
	events    map[shared.ID]eventRow
	links     map[shared.OrderID]clientLink
	freights  map[shared.OrderID]freightRow
	locks     []shared.TenantID
	fail      error
}

// NewStore returns an empty store whose times and ids come from clock and ids.
func NewStore(clock appshared.Clock, ids appshared.IDGenerator) *Store {
	return &Store{
		clock: clock, ids: ids, settings: map[shared.TenantID]shipping.SettingsRecord{},
		conns: map[shared.TenantID]shipping.ConnectionRecord{}, shipments: map[shared.ShipmentID]shipping.ShipmentRecord{},
		events: map[shared.ID]eventRow{}, links: map[shared.OrderID]clientLink{}, freights: map[shared.OrderID]freightRow{},
	}
}

// SetOrderFreight gives the store's order a frete and a posting fee, as the
// orders table holds them, for Freights to read. A zero-value PostingFee is
// a null fee: Freights reads it as zero in the frete's currency.
func (s *Store) SetOrderFreight(tenant shared.TenantID, order shared.OrderID, f appshipping.OrderFreight) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.freights[order] = freightRow{tenant: tenant, freight: f}
}

// Fail makes every later call return err; nil heals it.
func (s *Store) Fail(err error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.fail = err
}

// LinkClientOrder makes the order one of the client account's, so a client
// area scope may read its shipments.
func (s *Store) LinkClientOrder(order shared.OrderID, account shared.ClientAccountID) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.links[order] = clientLink{account: account}
}

// staffTenant returns the tenant of a staff or system scope, and refuses a
// call outside a transaction and one from the store page or a client.
func (s *Store) staffTenant(ctx context.Context) (shared.TenantID, error) {
	if !sharedfake.InTx(ctx) {
		return shared.TenantID{}, appshared.ErrNoTransaction
	}
	sc := appshared.ScopeFrom(ctx)
	if sc.Store || sc.TenantID.IsZero() || !sc.ClientAccountID.IsZero() {
		return shared.TenantID{}, ErrWrongScope
	}
	return sc.TenantID, s.failure()
}

// storeTenant returns the tenant of a store page scope.
func (s *Store) storeTenant(ctx context.Context) (shared.TenantID, error) {
	if !sharedfake.InTx(ctx) {
		return shared.TenantID{}, appshared.ErrNoTransaction
	}
	sc := appshared.ScopeFrom(ctx)
	if !sc.Store || sc.TenantID.IsZero() {
		return shared.TenantID{}, ErrWrongScope
	}
	return sc.TenantID, s.failure()
}

func (s *Store) failure() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.fail
}

// Settings returns the SettingsRepo over the store.
func (s *Store) Settings() appshipping.SettingsRepo { return settingsRepo{s} }

// Connections returns the Connections repository over the store.
func (s *Store) Connections() appshipping.Connections { return connectionsRepo{s} }

// Shipments returns the Shipments repository over the store.
func (s *Store) Shipments() appshipping.Shipments { return shipmentsRepo{s} }

// Events returns the Events repository over the store.
func (s *Store) Events() appshipping.Events { return eventsRepo{s} }

// StoreSource returns the store page's source read over the store.
func (s *Store) StoreSource() appshipping.StoreSource { return storeSource{s} }

// StoreRules returns the store page's rules read over the store.
func (s *Store) StoreRules() appshipping.StoreRules { return storeRules{s} }

// ClientReads returns the client view of shipments over the store.
func (s *Store) ClientReads() appshipping.ClientReads { return clientReads{s} }

// Freights returns the orders' frete read over the store.
func (s *Store) Freights() appshipping.OrderFreights { return freights{s} }

// Inbox returns the webhook inbox over the store.
func (s *Store) Inbox() appshipping.WebhookInbox { return inbox{s} }

type settingsRepo struct{ s *Store }

// Get implements appshipping.SettingsRepo.
func (r settingsRepo) Get(ctx context.Context) (*shipping.Settings, error) {
	tenant, err := r.s.staffTenant(ctx)
	if err != nil {
		return nil, err
	}
	r.s.mu.Lock()
	defer r.s.mu.Unlock()
	rec, ok := r.s.settings[tenant]
	if !ok {
		return shipping.NewSettings(tenant), nil
	}
	return shipping.RestoreSettings(rec)
}

// Save implements appshipping.SettingsRepo. The stored version is the saved
// one plus one, a first save included, so a screen that read before it can
// never save twice.
func (r settingsRepo) Save(ctx context.Context, st *shipping.Settings) error {
	return r.write(ctx, st, func(_, next shipping.SettingsRecord) shipping.SettingsRecord { return next })
}

// SaveOrigin implements appshipping.SettingsRepo: the sender and the switch
// only, the rules and the fee kept as stored.
func (r settingsRepo) SaveOrigin(ctx context.Context, st *shipping.Settings) error {
	return r.write(ctx, st, func(stored, next shipping.SettingsRecord) shipping.SettingsRecord {
		stored.Origin, stored.DeclareValue = next.Origin, next.DeclareValue
		return stored
	})
}

// SavePostingFee implements appshipping.SettingsRepo: the fee only.
func (r settingsRepo) SavePostingFee(ctx context.Context, st *shipping.Settings) error {
	return r.write(ctx, st, func(stored, next shipping.SettingsRecord) shipping.SettingsRecord {
		stored.PostingFee = next.PostingFee
		return stored
	})
}

// write stores merge(stored, st's record) at the next version, under the
// version lock. A store with no row yet starts from the defaults, as a first
// insert does: a narrow save brings only its own part.
func (r settingsRepo) write(ctx context.Context, st *shipping.Settings, merge func(stored, next shipping.SettingsRecord) shipping.SettingsRecord) error {
	tenant, err := r.s.staffTenant(ctx)
	if err != nil {
		return err
	}
	if st.Tenant() != tenant {
		return fmt.Errorf("settings of another store: %w", shared.ErrForbidden)
	}
	r.s.mu.Lock()
	defer r.s.mu.Unlock()
	next := st.Record()
	cur, ok := r.s.settings[tenant]
	if !ok {
		cur = shipping.NewSettings(tenant).Record()
	}
	if st.Version() != cur.Version {
		return shared.ErrVersionConflict
	}
	sharedfake.KeepOnRollback(ctx, &r.s.mu, r.s.settings, tenant)
	rec := merge(cur, next)
	rec.Version = cur.Version + 1
	r.s.settings[tenant] = rec
	return nil
}

type connectionsRepo struct{ s *Store }

// Get implements appshipping.Connections.
func (r connectionsRepo) Get(ctx context.Context) (*shipping.Connection, bool, error) {
	tenant, err := r.s.staffTenant(ctx)
	if err != nil {
		return nil, false, err
	}
	r.s.mu.Lock()
	defer r.s.mu.Unlock()
	rec, ok := r.s.conns[tenant]
	if !ok {
		return nil, false, nil
	}
	c, err := shipping.RestoreConnection(rec)
	return c, err == nil, err
}

// Save implements appshipping.Connections: a new link is stored as it is, an
// existing one needs its version and raises it.
func (r connectionsRepo) Save(ctx context.Context, c *shipping.Connection) error {
	tenant, err := r.s.staffTenant(ctx)
	if err != nil {
		return err
	}
	if c.Tenant() != tenant {
		return fmt.Errorf("connection of another store: %w", shared.ErrForbidden)
	}
	r.s.mu.Lock()
	defer r.s.mu.Unlock()
	rec := c.Record()
	if cur, ok := r.s.conns[tenant]; ok {
		if cur.Version != rec.Version {
			return shared.ErrVersionConflict
		}
		rec.Version++
	}
	sharedfake.KeepOnRollback(ctx, &r.s.mu, r.s.conns, tenant)
	r.s.conns[tenant] = rec
	return nil
}

// Delete implements appshipping.Connections.
func (r connectionsRepo) Delete(ctx context.Context) error {
	tenant, err := r.s.staffTenant(ctx)
	if err != nil {
		return err
	}
	r.s.mu.Lock()
	defer r.s.mu.Unlock()
	sharedfake.KeepOnRollback(ctx, &r.s.mu, r.s.conns, tenant)
	delete(r.s.conns, tenant)
	return nil
}

// kindRank orders events at the same time the way the domain does.
func kindRank(k shipping.EventKind) int {
	switch k {
	case shipping.EventPosted:
		return 1
	case shipping.EventOutForDelivery:
		return 2
	case shipping.EventDelivered, shipping.EventUndelivered:
		return 3
	}
	return 0
}

// appliedEvents returns the shipment's applied events, ordered as the domain
// keeps them. Call it with mu held.
func (s *Store) appliedEvents(id shared.ShipmentID) []shipping.TrackingEvent {
	var out []shipping.TrackingEvent
	for _, e := range s.events {
		if e.shipment == id && !e.applied.IsZero() {
			out = append(out, e.event)
		}
	}
	slices.SortFunc(out, func(a, b shipping.TrackingEvent) int {
		return cmp.Or(a.At.Compare(b.At), kindRank(a.Kind)-kindRank(b.Kind))
	})
	return out
}

// shipment rebuilds a stored shipment with its applied events. Call it with
// mu held.
func (s *Store) shipment(rec shipping.ShipmentRecord) (*shipping.Shipment, error) {
	rec.Events = s.appliedEvents(rec.ID)
	return shipping.RestoreShipment(rec)
}

type shipmentsRepo struct{ s *Store }

// list returns the tenant's shipments that keep, ordered by creation and
// volume.
func (r shipmentsRepo) list(ctx context.Context, keep func(shipping.ShipmentRecord) bool) ([]*shipping.Shipment, error) {
	tenant, err := r.s.staffTenant(ctx)
	if err != nil {
		return nil, err
	}
	r.s.mu.Lock()
	defer r.s.mu.Unlock()
	var recs []shipping.ShipmentRecord
	for _, rec := range r.s.shipments {
		if rec.Tenant == tenant && keep(rec) {
			recs = append(recs, rec)
		}
	}
	slices.SortFunc(recs, func(a, b shipping.ShipmentRecord) int {
		return cmp.Or(a.CreatedAt.Compare(b.CreatedAt), a.Volume-b.Volume, cmp.Compare(a.ID.String(), b.ID.String()))
	})
	out := make([]*shipping.Shipment, 0, len(recs))
	for _, rec := range recs {
		sh, err := r.s.shipment(rec)
		if err != nil {
			return nil, err
		}
		out = append(out, sh)
	}
	return out, nil
}

// ByOrder implements appshipping.Shipments.
func (r shipmentsRepo) ByOrder(ctx context.Context, order shared.OrderID) ([]*shipping.Shipment, error) {
	return r.list(ctx, func(rec shipping.ShipmentRecord) bool { return rec.Order == order })
}

// LiveLabels implements appshipping.Shipments.
func (r shipmentsRepo) LiveLabels(ctx context.Context, order shared.OrderID) ([]*shipping.Shipment, error) {
	list, err := r.list(ctx, func(rec shipping.ShipmentRecord) bool {
		return rec.Order == order && rec.Kind == shipping.ShipmentLabel && rec.State != shipping.StateCancelled
	})
	slices.SortStableFunc(list, func(a, b *shipping.Shipment) int { return a.Volume() - b.Volume() })
	return list, err
}

// Open implements appshipping.Shipments.
func (r shipmentsRepo) Open(ctx context.Context) ([]*shipping.Shipment, error) {
	return r.list(ctx, func(rec shipping.ShipmentRecord) bool {
		return rec.Kind == shipping.ShipmentLabel && (rec.State == shipping.StateGenerated || rec.State == shipping.StatePosted)
	})
}

// ByID implements appshipping.Shipments.
func (r shipmentsRepo) ByID(ctx context.Context, id shared.ShipmentID) (*shipping.Shipment, error) {
	tenant, err := r.s.staffTenant(ctx)
	if err != nil {
		return nil, err
	}
	r.s.mu.Lock()
	defer r.s.mu.Unlock()
	rec, ok := r.s.shipments[id]
	if !ok || rec.Tenant != tenant {
		return nil, fmt.Errorf("shipment %s: %w", id, shared.ErrNotFound)
	}
	return r.s.shipment(rec)
}

// Insert implements appshipping.Shipments.
func (r shipmentsRepo) Insert(ctx context.Context, sh *shipping.Shipment) error {
	tenant, err := r.s.staffTenant(ctx)
	if err != nil {
		return err
	}
	if sh.Tenant() != tenant {
		return fmt.Errorf("shipment of another store: %w", shared.ErrForbidden)
	}
	r.s.mu.Lock()
	defer r.s.mu.Unlock()
	if _, ok := r.s.shipments[sh.ID()]; ok {
		return fmt.Errorf("shipment %s: %w", sh.ID(), shared.ErrConflict)
	}
	for _, o := range r.s.shipments {
		if sh.Kind() == shipping.ShipmentLabel && o.Tenant == tenant && o.Order == sh.Order() && o.Kind == shipping.ShipmentLabel &&
			o.Volume == sh.Volume() && o.State != shipping.StateCancelled {
			return shipping.ErrShipmentBusy
		}
	}
	sharedfake.KeepOnRollback(ctx, &r.s.mu, r.s.shipments, sh.ID())
	r.s.shipments[sh.ID()] = sh.Record()
	return nil
}

// Update implements appshipping.Shipments: the stored version must be the
// shipment's and rises by one; events the shipment holds that the store does
// not have yet are stored as applied.
func (r shipmentsRepo) Update(ctx context.Context, sh *shipping.Shipment) error {
	tenant, err := r.s.staffTenant(ctx)
	if err != nil {
		return err
	}
	r.s.mu.Lock()
	defer r.s.mu.Unlock()
	cur, ok := r.s.shipments[sh.ID()]
	if !ok || cur.Tenant != tenant {
		return fmt.Errorf("shipment %s: %w", sh.ID(), shared.ErrNotFound)
	}
	if cur.Version != sh.Version() {
		return shared.ErrVersionConflict
	}
	sharedfake.KeepOnRollback(ctx, &r.s.mu, r.s.shipments, sh.ID())
	rec := sh.Record()
	rec.Version++
	rec.Events = nil
	r.s.shipments[sh.ID()] = rec
	for _, e := range sh.Events() {
		r.s.storeEventLocked(ctx, tenant, sh.ID(), e, r.s.clock.Now())
	}
	return nil
}

// storeEventLocked adds an event unless the shipment has one of that kind and
// time, and reports whether it was added. A new event is applied at at, or
// pending when at is zero. Call it with mu held.
func (s *Store) storeEventLocked(ctx context.Context, tenant shared.TenantID, ship shared.ShipmentID, e shipping.TrackingEvent, at time.Time) bool {
	for _, o := range s.events {
		if o.shipment == ship && o.event.Kind == e.Kind && o.event.At.Equal(e.At) {
			return false
		}
	}
	id := s.ids.NewID()
	sharedfake.KeepOnRollback(ctx, &s.mu, s.events, id)
	s.events[id] = eventRow{tenant: tenant, shipment: ship, event: e, applied: at}
	return true
}

// Delete implements appshipping.Shipments.
func (r shipmentsRepo) Delete(ctx context.Context, id shared.ShipmentID) error {
	tenant, err := r.s.staffTenant(ctx)
	if err != nil {
		return err
	}
	r.s.mu.Lock()
	defer r.s.mu.Unlock()
	rec, ok := r.s.shipments[id]
	if !ok || rec.Tenant != tenant {
		return fmt.Errorf("shipment %s: %w", id, shared.ErrNotFound)
	}
	if rec.Kind != shipping.ShipmentTyped {
		return shipping.ErrNotTyped
	}
	sharedfake.KeepOnRollback(ctx, &r.s.mu, r.s.shipments, id)
	delete(r.s.shipments, id)
	return nil
}

type eventsRepo struct{ s *Store }

// LockApply implements appshipping.Events. In memory there is one process,
// so it only records the store it locked, for ApplyLocks; it needs a
// transaction and a store scope, as adapter/postgres does.
func (r eventsRepo) LockApply(ctx context.Context) error {
	tenant, err := r.s.staffTenant(ctx)
	if err != nil {
		return err
	}
	r.s.mu.Lock()
	defer r.s.mu.Unlock()
	r.s.locks = append(r.s.locks, tenant)
	return nil
}

// ApplyLocks returns the store of every Events.LockApply so far, oldest first.
func (s *Store) ApplyLocks() []shared.TenantID {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.Clone(s.locks)
}

// Pending implements appshipping.Events.
func (r eventsRepo) Pending(ctx context.Context, limit int) ([]appshipping.PendingEvent, error) {
	tenant, err := r.s.staffTenant(ctx)
	if err != nil {
		return nil, err
	}
	r.s.mu.Lock()
	defer r.s.mu.Unlock()
	var out []appshipping.PendingEvent
	for id, e := range r.s.events {
		if e.tenant == tenant && e.applied.IsZero() {
			out = append(out, appshipping.PendingEvent{ID: id, Shipment: e.shipment, Event: e.event})
		}
	}
	slices.SortFunc(out, func(a, b appshipping.PendingEvent) int { return slices.Compare(a.ID[:], b.ID[:]) })
	if limit > 0 && len(out) > limit {
		out = out[:limit]
	}
	return out, nil
}

// Add implements appshipping.Events.
func (r eventsRepo) Add(ctx context.Context, ship shared.ShipmentID, e shipping.TrackingEvent) (bool, error) {
	tenant, err := r.s.staffTenant(ctx)
	if err != nil {
		return false, err
	}
	r.s.mu.Lock()
	defer r.s.mu.Unlock()
	if rec, ok := r.s.shipments[ship]; !ok || rec.Tenant != tenant {
		return false, fmt.Errorf("shipment %s: %w", ship, shared.ErrNotFound)
	}
	return r.s.storeEventLocked(ctx, tenant, ship, e, time.Time{}), nil
}

// MarkApplied implements appshipping.Events.
func (r eventsRepo) MarkApplied(ctx context.Context, ids []shared.ID, at time.Time) error {
	tenant, err := r.s.staffTenant(ctx)
	if err != nil {
		return err
	}
	r.s.mu.Lock()
	defer r.s.mu.Unlock()
	for _, id := range ids {
		e, ok := r.s.events[id]
		if !ok || e.tenant != tenant {
			return fmt.Errorf("tracking event %s: %w", id, shared.ErrNotFound)
		}
		sharedfake.KeepOnRollback(ctx, &r.s.mu, r.s.events, id)
		if e.applied.IsZero() {
			e.applied = at
			r.s.events[id] = e
		}
	}
	return nil
}

// Drop implements appshipping.Events: only pending events can be dropped.
func (r eventsRepo) Drop(ctx context.Context, ids []shared.ID) error {
	tenant, err := r.s.staffTenant(ctx)
	if err != nil {
		return err
	}
	r.s.mu.Lock()
	defer r.s.mu.Unlock()
	for _, id := range ids {
		e, ok := r.s.events[id]
		if !ok || e.tenant != tenant || !e.applied.IsZero() {
			return fmt.Errorf("pending tracking event %s: %w", id, shared.ErrNotFound)
		}
		sharedfake.KeepOnRollback(ctx, &r.s.mu, r.s.events, id)
		delete(r.s.events, id)
	}
	return nil
}

type storeSource struct{ s *Store }

// Get implements appshipping.StoreSource as store_shipping_source() does: the
// origin CEP, the switch and the posting fee, and the sealed access token
// only while the connection is connected and unexpired (L2).
func (r storeSource) Get(ctx context.Context) (appshipping.StoreSourceFacts, error) {
	tenant, err := r.s.storeTenant(ctx)
	if err != nil {
		return appshipping.StoreSourceFacts{}, err
	}
	r.s.mu.Lock()
	defer r.s.mu.Unlock()
	facts := appshipping.StoreSourceFacts{DeclareValue: true}
	if st, ok := r.s.settings[tenant]; ok {
		facts.DeclareValue, facts.PostingFee = st.DeclareValue, st.PostingFee
		if st.Origin != nil {
			facts.OriginPostalCode = st.Origin.PostalCode
		}
	}
	if c, ok := r.s.conns[tenant]; ok && c.State == shipping.ConnectionConnected && c.AccessExpires.After(r.s.clock.Now()) {
		facts.Connected, facts.Access, facts.AccessExpires = true, c.Access, c.AccessExpires
	}
	return facts, nil
}

type freights struct{ s *Store }

// Freight implements appshipping.OrderFreights: staff and system scopes
// only, and only the scope's own orders.
func (r freights) Freight(ctx context.Context, order shared.OrderID) (appshipping.OrderFreight, bool, error) {
	tenant, err := r.s.staffTenant(ctx)
	if err != nil {
		return appshipping.OrderFreight{}, false, err
	}
	r.s.mu.Lock()
	defer r.s.mu.Unlock()
	row, ok := r.s.freights[order]
	if !ok || row.tenant != tenant {
		return appshipping.OrderFreight{}, false, nil
	}
	f := row.freight
	if f.PostingFee.Currency() == "" {
		// As orders: a choice without a fee (or none) reads as zero, in the
		// order's currency.
		zero, err := shared.ZeroMoney(f.Freight.Currency())
		if err != nil {
			return appshipping.OrderFreight{}, false, err
		}
		f.PostingFee = zero
	}
	return f, true, nil
}

type storeRules struct{ s *Store }

// All implements appshipping.StoreRules.
func (r storeRules) All(ctx context.Context) ([]shipping.Rule, error) {
	tenant, err := r.s.storeTenant(ctx)
	if err != nil {
		return nil, err
	}
	r.s.mu.Lock()
	defer r.s.mu.Unlock()
	rec, ok := r.s.settings[tenant]
	if !ok {
		return nil, nil
	}
	st, err := shipping.RestoreSettings(rec)
	if err != nil {
		return nil, err
	}
	return st.Rules(), nil
}

type clientReads struct{ s *Store }

// ByOrder implements appshipping.ClientReads as client_order_shipments does:
// in a store page scope the store's shipments of the order, in a client scope
// those of an order linked to the account; never a draft, cart, paid or
// cancelled shipment, and only the events a client may see, with no source
// and no code.
func (r clientReads) ByOrder(ctx context.Context, order shared.OrderID) ([]appshipping.ClientShipment, error) {
	if !sharedfake.InTx(ctx) {
		return nil, appshared.ErrNoTransaction
	}
	if err := r.s.failure(); err != nil {
		return nil, err
	}
	sc := appshared.ScopeFrom(ctx)
	r.s.mu.Lock()
	defer r.s.mu.Unlock()
	switch {
	case sc.Store && !sc.TenantID.IsZero():
	case !sc.ClientAccountID.IsZero() && sc.TenantID.IsZero():
		if l, ok := r.s.links[order]; !ok || l.account != sc.ClientAccountID {
			return nil, nil
		}
	default:
		return nil, ErrWrongScope
	}
	return r.s.clientView(order, sc), nil
}

// clientView builds the client's shipments of the order. Call it with mu held.
func (s *Store) clientView(order shared.OrderID, sc appshared.Scope) []appshipping.ClientShipment {
	var recs []shipping.ShipmentRecord
	for _, rec := range s.shipments {
		if rec.Order != order || (sc.Store && rec.Tenant != sc.TenantID) || hiddenFromClient(rec.State) {
			continue
		}
		recs = append(recs, rec)
	}
	slices.SortFunc(recs, func(a, b shipping.ShipmentRecord) int {
		return cmp.Or(a.CreatedAt.Compare(b.CreatedAt), a.Volume-b.Volume)
	})
	out := make([]appshipping.ClientShipment, 0, len(recs))
	for _, rec := range recs {
		cs := appshipping.ClientShipment{
			Carrier: rec.Ref.Carrier(), CarrierName: rec.Ref.CarrierName(), Code: rec.Ref.Code(), ServiceName: rec.ServiceName,
			State: rec.State, PostedAt: rec.PostedAt, DeliveredAt: rec.DeliveredAt,
		}
		for _, e := range s.appliedEvents(rec.ID) {
			if e.Kind.ForClient() {
				cs.Events = append(cs.Events, appshipping.ClientEvent{Kind: e.Kind, At: e.At})
			}
		}
		out = append(out, cs)
	}
	return out
}

// hiddenFromClient reports the states client_order_shipments leaves out.
func hiddenFromClient(s shipping.ShipmentState) bool {
	switch s {
	case shipping.StateDraft, shipping.StateCart, shipping.StatePaid, shipping.StateCancelled:
		return true
	}
	return false
}

type inbox struct{ s *Store }

// Store implements appshipping.WebhookInbox as melhor_envio_webhook_event
// does: in an empty scope only, it finds the label by its Melhor Envio order
// id in any store and stores the event once per shipment, kind and time.
func (r inbox) Store(ctx context.Context, e shipping.WebhookEvent) (appshipping.WebhookOutcome, error) {
	if sc := appshared.ScopeFrom(ctx); sc != (appshared.Scope{}) {
		return "", ErrWrongScope
	}
	if err := r.s.failure(); err != nil {
		return "", err
	}
	r.s.mu.Lock()
	defer r.s.mu.Unlock()
	if e.ProviderOrderID == "" {
		return appshipping.WebhookUnknown, nil
	}
	for _, rec := range r.s.shipments {
		if rec.ProviderOrderID != e.ProviderOrderID {
			continue
		}
		id := r.s.ids.NewID()
		if !r.s.addLocked(id, rec.Tenant, rec.ID, e.Event) {
			return appshipping.WebhookDuplicate, nil
		}
		return appshipping.WebhookStored, nil
	}
	return appshipping.WebhookUnknown, nil
}

// addLocked stores a pending event under id unless the shipment has one of
// that kind and time. Call it with mu held.
func (s *Store) addLocked(id shared.ID, tenant shared.TenantID, ship shared.ShipmentID, e shipping.TrackingEvent) bool {
	for _, o := range s.events {
		if o.shipment == ship && o.event.Kind == e.Kind && o.event.At.Equal(e.At) {
			return false
		}
	}
	s.events[id] = eventRow{tenant: tenant, shipment: ship, event: e}
	return true
}
