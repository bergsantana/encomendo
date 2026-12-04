package shipping

import (
	"fmt"
	"slices"
	"time"

	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// ShipmentKind says how a shipment came to be.
type ShipmentKind string

// The two kinds of shipment.
const (
	ShipmentTyped ShipmentKind = "typed" // a code staff typed (hand-over or "Informar código")
	ShipmentLabel ShipmentKind = "label" // a Melhor Envio label bought in Encomendo
)

// ShipmentState is where a shipment is: a typed shipment is born posted. A label moves
// draft, cart, paid, generated, posted, and then delivered or undelivered,
// and to cancelled from draft, cart, paid or generated.
type ShipmentState string

// The states of a shipment.
const (
	StateDraft       ShipmentState = "draft"     // planned, nothing at Melhor Envio yet
	StateCart        ShipmentState = "cart"      // in the account's cart (POST /me/cart)
	StatePaid        ShipmentState = "paid"      // checkout from the balance
	StateGenerated   ShipmentState = "generated" // printable
	StatePosted      ShipmentState = "posted"
	StateDelivered   ShipmentState = "delivered"
	StateUndelivered ShipmentState = "undelivered"
	StateCancelled   ShipmentState = "cancelled"
)

// Shipment is one package of an order on its way (ADR 0038). A label purchase
// makes one per cart item: Volume is its place (1..n) in the purchase,
// Volumes how many boxes it holds.
type Shipment struct {
	tenant          shared.TenantID
	id              shared.ShipmentID
	order           shared.OrderID
	kind            ShipmentKind
	state           ShipmentState
	ref             TrackingRef // the code may be empty until a label is posted
	service         string
	serviceName     string
	providerOrderID string
	protocol        string
	volume, volumes int
	labelCost       *shared.Money // owner only
	leaseUntil      time.Time
	// postUnconfirmed is true when the label became posted on an event that
	// Melhor Envio did not confirm when asked (the store could not be asked),
	// until the next confirmed word on it (amendment A19).
	postUnconfirmed bool
	postedAt        time.Time
	deliveredAt     time.Time
	cancelledAt     time.Time
	events          []TrackingEvent
	createdBy       shared.UserID
	createdAt       time.Time
	version         int
}

// NewTyped makes a typed shipment, posted at now. It returns
// ErrInvalidShipment for a zero tenant, id or order, no carrier or no time.
func NewTyped(tenant shared.TenantID, id shared.ShipmentID, order shared.OrderID, ref TrackingRef, by shared.UserID, now time.Time) (*Shipment, error) {
	if tenant.IsZero() || id.IsZero() || order.IsZero() || ref.IsZero() || ref.Code() == "" || now.IsZero() {
		return nil, fmt.Errorf("a typed shipment needs a store, id, order, carrier, code and time: %w", ErrInvalidShipment)
	}
	return &Shipment{
		tenant: tenant, id: id, order: order, kind: ShipmentTyped, state: StatePosted, ref: ref,
		volume: 1, volumes: 1, postedAt: now, createdBy: by, createdAt: now, version: 1,
	}, nil
}

// LabelPlan is one cart item of a purchase: which products, which boxes.
type LabelPlan struct {
	Volume  int // its place in the purchase, from 1
	Volumes []Volume
	Parcels []Parcel
}

// PlanLabels splits a Melhor Envio option's packing into cart items: one per
// volume for a carrier that takes one volume per label, else one with all.
// The parcels of each plan are the ones its volumes hold; a parcel spread
// over several volumes is split between their plans in proportion to the
// quantity in each, so the declared values still add up to the line's. It
// returns ErrNothingPacked when the option has no volumes, and
// ErrInvalidShipment when a volume holds a product that is not in parcels.
func PlanLabels(o Option, parcels []Parcel) ([]LabelPlan, error) {
	if len(o.Packed) == 0 {
		return nil, ErrNothingPacked
	}
	if !o.Carrier.OneVolumePerLabel() {
		return []LabelPlan{{Volume: 1, Volumes: slices.Clone(o.Packed), Parcels: slices.Clone(parcels)}}, nil
	}
	plans := make([]LabelPlan, len(o.Packed))
	for i, v := range o.Packed {
		plans[i] = LabelPlan{Volume: i + 1, Volumes: []Volume{v}}
	}
	for _, p := range parcels {
		var at []int
		var weights []int64
		for i, v := range o.Packed {
			if q := quantityOf(v, p.Ref); q > 0 {
				at = append(at, i)
				weights = append(weights, int64(q))
			}
		}
		values := SplitValue(p.Value, weights)
		for k, i := range at {
			part := p
			part.Quantity = int(weights[k])
			part.Value = values[k]
			plans[i].Parcels = append(plans[i].Parcels, part)
		}
	}
	return plans, checkPacked(o.Packed, parcels)
}

// quantityOf returns how many units of the product ref the volume holds.
func quantityOf(v Volume, ref string) int {
	n := 0
	for _, vp := range v.Products {
		if vp.Ref == ref {
			n += vp.Quantity
		}
	}
	return n
}

// checkPacked refuses a volume that holds a product the cart does not have.
func checkPacked(volumes []Volume, parcels []Parcel) error {
	for _, v := range volumes {
		for _, vp := range v.Products {
			if !slices.ContainsFunc(parcels, func(p Parcel) bool { return p.Ref == vp.Ref }) {
				return fmt.Errorf("a volume holds %q, which is not in the cart: %w", vp.Ref, ErrInvalidShipment)
			}
		}
	}
	return nil
}

// NewLabel makes a draft label shipment of a purchase. It returns
// ErrInvalidShipment for a zero id, tenant or order, an option that is not
// Melhor Envio's with a known carrier and a service, a plan without a place
// or volumes, or no time.
func NewLabel(tenant shared.TenantID, id shared.ShipmentID, order shared.OrderID, o Option, plan LabelPlan, by shared.UserID, now time.Time) (*Shipment, error) {
	if tenant.IsZero() || id.IsZero() || order.IsZero() || now.IsZero() ||
		o.Source != SourceMelhorEnvio || !o.Carrier.Valid() || o.Service == "" ||
		plan.Volume < 1 || len(plan.Volumes) == 0 {
		return nil, fmt.Errorf("a label needs a store, id, order, Melhor Envio option and plan: %w", ErrInvalidShipment)
	}
	name := o.CarrierName
	if o.Carrier != CarrierOther {
		name = o.Carrier.Name()
	}
	return &Shipment{
		tenant: tenant, id: id, order: order, kind: ShipmentLabel, state: StateDraft,
		ref: RestoreTrackingRef(o.Carrier, name, ""), service: o.Service, serviceName: o.ServiceName,
		volume: plan.Volume, volumes: len(plan.Volumes), createdBy: by, createdAt: now, version: 1,
	}, nil
}

// Lease takes the shipment for one purchase or cancel step until now+d. A
// shipment held by an unexpired lease returns ErrShipmentBusy, so two
// requests never pay for one label twice.
func (s *Shipment) Lease(now time.Time, d time.Duration) error {
	if s.leaseUntil.After(now) {
		return ErrShipmentBusy
	}
	s.leaseUntil = now.Add(d)
	return nil
}

// Release clears the lease.
func (s *Shipment) Release() { s.leaseUntil = time.Time{} }

// step moves a label from one state to the next, or returns ErrNotLabel for a
// typed shipment and ErrShipmentState for a label in another state.
func (s *Shipment) step(from, to ShipmentState) error {
	if s.kind != ShipmentLabel {
		return ErrNotLabel
	}
	if s.state != from {
		return fmt.Errorf("%s, not %s: %w", s.state, from, ErrShipmentState)
	}
	s.state = to
	return nil
}

// InCart records that the label is in the Melhor Envio cart (draft to cart),
// with its Melhor Envio order id, protocol and cost. It returns
// ErrShipmentState from any other state, and ErrInvalidShipment for no order
// id or a cost below zero or not in BRL.
func (s *Shipment) InCart(providerOrderID, protocol string, cost shared.Money) error {
	if s.kind == ShipmentLabel && s.state == StateDraft &&
		(providerOrderID == "" || cost.Currency() != Currency || cost.IsNegative()) {
		return fmt.Errorf("a cart item needs the provider order id and a BRL cost: %w", ErrInvalidShipment)
	}
	if err := s.step(StateDraft, StateCart); err != nil {
		return err
	}
	s.providerOrderID, s.protocol, s.labelCost = providerOrderID, protocol, &cost
	return nil
}

// Paid records the checkout from the balance (cart to paid); ErrShipmentState
// from any other state.
func (s *Shipment) Paid() error { return s.step(StateCart, StatePaid) }

// Generated records that the label is printable (paid to generated);
// ErrShipmentState from any other state.
func (s *Shipment) Generated() error { return s.step(StatePaid, StateGenerated) }

// Cancel cancels a label that is draft, cart, paid or generated. It returns
// ErrNotLabel for a typed shipment (a typo is removed, never cancelled) and
// ErrShipmentState once the label is posted or final.
func (s *Shipment) Cancel(now time.Time) error {
	if s.kind != ShipmentLabel {
		return ErrNotLabel
	}
	if !s.preposted() {
		return fmt.Errorf("%s: %w", s.state, ErrShipmentState)
	}
	s.state, s.cancelledAt = StateCancelled, now
	return nil
}

// preposted reports a label that is not yet posted and not cancelled.
func (s *Shipment) preposted() bool {
	switch s.state {
	case StateDraft, StateCart, StatePaid, StateGenerated:
		return true
	}
	return false
}

// CanRemove reports a typed shipment, which staff may remove when they made a
// typo. A label is cancelled instead.
func (s *Shipment) CanRemove() bool { return s.kind == ShipmentTyped }

// Applied says what ApplyEvent did.
type Applied struct {
	// Recorded is true when the event was new and kept.
	Recorded bool
	// BecamePosted is true once, when the shipment first passed from a state
	// before posted to posted or later, so the app publishes ShipmentPosted
	// once.
	BecamePosted bool
	// BecameDelivered is true when the shipment passed to delivered, from
	// any other state, so the app publishes ShipmentDelivered once the
	// order's every live label is (ADR 0041).
	BecameDelivered bool
}

// ApplyEvent records a tracking event once per (kind, time) and moves the
// state forward only (posted, then out for delivery, then delivered or
// undelivered; a delivery after an "undelivered" replaces it). A repeat, an
// event for a cancelled label, and a "cancelled" for a label already posted
// are not recorded and are not errors: a webhook is answered either way. A
// "cancelled" for a label not yet posted cancels it. A code the event carries
// fills an empty code. It returns ErrNotLabel for a typed shipment.
func (s *Shipment) ApplyEvent(e TrackingEvent) (Applied, error) {
	if s.kind != ShipmentLabel {
		return Applied{}, ErrNotLabel
	}
	if s.state == StateCancelled || slices.ContainsFunc(s.events, func(o TrackingEvent) bool { return o.Kind == e.Kind && o.At.Equal(e.At) }) {
		return Applied{}, nil
	}
	if e.Kind == EventCancelled && !s.preposted() {
		return Applied{}, nil
	}
	s.insertEvent(e)
	if e.Code != "" && s.ref.code == "" {
		s.ref.code = e.Code
	}
	if e.Kind == EventCancelled {
		s.state, s.cancelledAt = StateCancelled, e.At
		return Applied{Recorded: true}, nil
	}
	wasDelivered := s.state == StateDelivered
	posted := s.advance(e)
	return Applied{Recorded: true, BecamePosted: posted, BecameDelivered: !wasDelivered && s.state == StateDelivered}, nil
}

// insertEvent keeps events ordered by time, then by the order of the kinds.
func (s *Shipment) insertEvent(e TrackingEvent) {
	i, _ := slices.BinarySearchFunc(s.events, e, func(a, b TrackingEvent) int {
		if c := a.At.Compare(b.At); c != 0 {
			return c
		}
		return a.Kind.rank() - b.Kind.rank()
	})
	s.events = slices.Insert(s.events, i, e)
}

// advance moves the state forward for a non-cancel event and reports whether
// the shipment just became posted.
func (s *Shipment) advance(e TrackingEvent) bool {
	became := s.preposted()
	if became {
		s.state, s.postedAt = StatePosted, e.At
	}
	switch {
	case e.Kind == EventDelivered && s.state != StateDelivered:
		s.state, s.deliveredAt = StateDelivered, e.At
	case e.Kind == EventUndelivered && s.state == StatePosted:
		s.state = StateUndelivered
	}
	return became
}

// NoteUnconfirmedPost remembers that the label became posted on an event that
// Melhor Envio did not confirm, so the app promotes it when a later event or
// the poll does. It returns ErrNotLabel for a typed shipment and
// ErrShipmentState for a label that is not posted yet.
func (s *Shipment) NoteUnconfirmedPost() error {
	if s.kind != ShipmentLabel {
		return ErrNotLabel
	}
	if !s.PostedOrLater() {
		return fmt.Errorf("a label in state %s: %w", s.state, ErrShipmentState)
	}
	s.postUnconfirmed = true
	return nil
}

// PostUnconfirmed reports a post that is still only noted: Melhor Envio has
// not confirmed it since the label became posted.
func (s *Shipment) PostUnconfirmed() bool { return s.postUnconfirmed }

// ConfirmPost clears a post that was only noted and reports whether there was
// one, so the app publishes the confirmed post once.
func (s *Shipment) ConfirmPost() bool {
	was := s.postUnconfirmed
	s.postUnconfirmed = false
	return was
}

// PostedOrLater reports a label the carrier has: posted, delivered or
// undelivered. A cancelled or not yet posted label, and a typed shipment,
// are not.
func (s *Shipment) PostedOrLater() bool {
	if s.kind != ShipmentLabel {
		return false
	}
	switch s.state {
	case StatePosted, StateDelivered, StateUndelivered:
		return true
	}
	return false
}

// OrderTracking is what an order's shipments say of its trip (ADR 0041),
// for the order's guards and Hoje.
type OrderTracking struct {
	// HasCode: a shipment carries a tracking code, a label the carrier
	// posted (whose code may come later) or a code staff typed.
	HasCode bool
	// Delivered: the order has a live label, and every live label was
	// delivered.
	Delivered bool
	// Undelivered: a live label's carrier reported "Não entregue" and has
	// not delivered it since.
	Undelivered bool
	// Typed: the order's code was typed by staff, with no live label: no
	// event will ever say it was delivered.
	Typed bool
}

// TrackOrder reads OrderTracking from every shipment of one order: a
// cancelled label is not live and counts for nothing.
func TrackOrder(shipments []*Shipment) OrderTracking {
	var out OrderTracking
	labels, delivered, typed := 0, 0, 0
	for _, s := range shipments {
		switch {
		case s.kind == ShipmentTyped:
			// A typed code has no events: it is never delivered.
			typed++
			out.HasCode = true
			continue
		case s.state == StateCancelled:
			continue
		default:
			labels++
		}
		if s.PostedOrLater() {
			out.HasCode = true
		}
		switch s.state {
		case StateDelivered:
			delivered++
		case StateUndelivered:
			out.Undelivered = true
		}
	}
	out.Delivered = labels > 0 && delivered == labels
	out.Typed = typed > 0 && labels == 0
	return out
}

// Final reports delivered, undelivered or cancelled: the poll skips it.
func (s *Shipment) Final() bool {
	switch s.state {
	case StateDelivered, StateUndelivered, StateCancelled:
		return true
	}
	return false
}

// Tenant returns the store.
func (s *Shipment) Tenant() shared.TenantID { return s.tenant }

// ID returns the shipment's id.
func (s *Shipment) ID() shared.ShipmentID { return s.id }

// Order returns the order the package belongs to.
func (s *Shipment) Order() shared.OrderID { return s.order }

// Kind returns typed or label.
func (s *Shipment) Kind() ShipmentKind { return s.kind }

// State returns the shipment's state.
func (s *Shipment) State() ShipmentState { return s.state }

// Ref returns the carrier and tracking code; the code is empty while a label
// has none.
func (s *Shipment) Ref() TrackingRef { return s.ref }

// Service returns Melhor Envio's service id, "" for a typed shipment.
func (s *Shipment) Service() string { return s.service }

// ServiceName returns the service's name, such as "PAC".
func (s *Shipment) ServiceName() string { return s.serviceName }

// ProviderOrderID returns Melhor Envio's order id, "" before the cart. It is
// never shown to a client.
func (s *Shipment) ProviderOrderID() string { return s.providerOrderID }

// Protocol returns Melhor Envio's protocol, "" before the cart.
func (s *Shipment) Protocol() string { return s.protocol }

// Volume returns the shipment's place in its purchase, from 1.
func (s *Shipment) Volume() int { return s.volume }

// Volumes returns how many boxes the shipment holds.
func (s *Shipment) Volumes() int { return s.volumes }

// LabelCost returns what the label cost and whether it is known. It is the
// owner's only (rule 7).
func (s *Shipment) LabelCost() (shared.Money, bool) {
	if s.labelCost == nil {
		return shared.Money{}, false
	}
	return *s.labelCost, true
}

// LeaseUntil returns when the current lease ends, the zero time for none.
func (s *Shipment) LeaseUntil() time.Time { return s.leaseUntil }

// PostedAt returns when the package was posted, the zero time before.
func (s *Shipment) PostedAt() time.Time { return s.postedAt }

// DeliveredAt returns when the package was delivered, the zero time before.
func (s *Shipment) DeliveredAt() time.Time { return s.deliveredAt }

// CancelledAt returns when the label was cancelled, the zero time otherwise.
func (s *Shipment) CancelledAt() time.Time { return s.cancelledAt }

// Events returns the tracking events by time, a copy.
func (s *Shipment) Events() []TrackingEvent { return slices.Clone(s.events) }

// CreatedBy returns who typed the code or bought the label.
func (s *Shipment) CreatedBy() shared.UserID { return s.createdBy }

// CreatedAt returns when the shipment was made.
func (s *Shipment) CreatedAt() time.Time { return s.createdAt }

// Version returns the version for optimistic locking; a new shipment is 1.
func (s *Shipment) Version() int { return s.version }

// CheckVersion returns shared.ErrVersionConflict unless expected is the
// shipment's version.
func (s *Shipment) CheckVersion(expected int) error {
	if s.version != expected {
		return shared.ErrVersionConflict
	}
	return nil
}

// ShipmentRecord is the stored form of Shipment, and the read model the apps
// hand each other.
type ShipmentRecord struct {
	Tenant          shared.TenantID
	ID              shared.ShipmentID
	Order           shared.OrderID
	Kind            ShipmentKind
	State           ShipmentState
	Ref             TrackingRef
	Service         string
	ServiceName     string
	ProviderOrderID string
	Protocol        string
	Volume, Volumes int
	LabelCost       *shared.Money
	LeaseUntil      time.Time
	PostUnconfirmed bool
	PostedAt        time.Time
	DeliveredAt     time.Time
	CancelledAt     time.Time
	Events          []TrackingEvent
	CreatedBy       shared.UserID
	CreatedAt       time.Time
	Version         int
}

// Record returns the stored form.
func (s *Shipment) Record() ShipmentRecord {
	r := ShipmentRecord{
		Tenant: s.tenant, ID: s.id, Order: s.order, Kind: s.kind, State: s.state, Ref: s.ref,
		Service: s.service, ServiceName: s.serviceName, ProviderOrderID: s.providerOrderID, Protocol: s.protocol,
		Volume: s.volume, Volumes: s.volumes, LeaseUntil: s.leaseUntil, PostUnconfirmed: s.postUnconfirmed, PostedAt: s.postedAt,
		DeliveredAt: s.deliveredAt, CancelledAt: s.cancelledAt, Events: slices.Clone(s.events),
		CreatedBy: s.createdBy, CreatedAt: s.createdAt, Version: s.version,
	}
	if s.labelCost != nil {
		c := *s.labelCost
		r.LabelCost = &c
	}
	return r
}

// RestoreShipment rebuilds a stored shipment. It returns ErrInvalidShipment
// for a missing tenant, id, order or creation time, an unknown kind or state,
// a volume below 1 or a version below 1.
func RestoreShipment(r ShipmentRecord) (*Shipment, error) {
	if r.Tenant.IsZero() || r.ID.IsZero() || r.Order.IsZero() || r.CreatedAt.IsZero() ||
		r.Version < 1 || r.Volume < 1 || r.Volumes < 1 || !validKind(r.Kind) || !validState(r.State) {
		return nil, fmt.Errorf("shipment %s: %w", r.ID, ErrInvalidShipment)
	}
	s := &Shipment{
		tenant: r.Tenant, id: r.ID, order: r.Order, kind: r.Kind, state: r.State, ref: r.Ref,
		service: r.Service, serviceName: r.ServiceName, providerOrderID: r.ProviderOrderID, protocol: r.Protocol,
		volume: r.Volume, volumes: r.Volumes, leaseUntil: r.LeaseUntil, postUnconfirmed: r.PostUnconfirmed, postedAt: r.PostedAt,
		deliveredAt: r.DeliveredAt, cancelledAt: r.CancelledAt, events: slices.Clone(r.Events),
		createdBy: r.CreatedBy, createdAt: r.CreatedAt, version: r.Version,
	}
	if r.LabelCost != nil {
		c := *r.LabelCost
		s.labelCost = &c
	}
	return s, nil
}

func validKind(k ShipmentKind) bool { return k == ShipmentTyped || k == ShipmentLabel }

func validState(s ShipmentState) bool {
	switch s {
	case StateDraft, StateCart, StatePaid, StateGenerated, StatePosted, StateDelivered, StateUndelivered, StateCancelled:
		return true
	}
	return false
}
