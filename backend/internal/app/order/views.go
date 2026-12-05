package order

import (
	"strings"
	"time"

	"github.com/bergsantana/encomendo/backend/internal/domain/catalog"
	"github.com/bergsantana/encomendo/backend/internal/domain/customer"
	"github.com/bergsantana/encomendo/backend/internal/domain/identity"
	"github.com/bergsantana/encomendo/backend/internal/domain/order"
	"github.com/bergsantana/encomendo/backend/internal/domain/schedule"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
	"github.com/bergsantana/encomendo/backend/internal/domain/workflow"
)

// StatusView is a status with its names for staff and clients.
type StatusView struct {
	Key, Label, ClientLabel string
	Phase                   workflow.Phase
}

// WorkflowView is the workflow an order was made with, at its version.
type WorkflowView struct {
	ID       shared.WorkflowID
	Version  int
	Key      string
	Name     string
	Statuses []StatusView
}

// CustomerRef is the order's customer as the order screen shows it.
// WhatsAppURL is a wa.me link that opens the chat with no text, for "Abrir
// conversa no WhatsApp"; clients never build wa.me links themselves.
type CustomerRef struct {
	ID          shared.CustomerID
	Name, Phone string
	WhatsAppURL string
}

// SupplierView is an item's supplier: staff data, never in a client view.
type SupplierView struct {
	Name     string
	LeadDays int
}

// ItemView is one item of an order, for staff.
type ItemView struct {
	ID           shared.OrderItemID
	Line         shared.OrderLineID
	CatalogItem  shared.ItemID
	Name         string
	SourcingMode catalog.SourcingMode
	Quantity     int
	UnitPrice    shared.Money
	Options      []order.ChosenOption
	Status       order.ItemStatus
	Check        *order.Check
	Expected     shared.CivilDate
	ArrivedOn    *shared.CivilDate
	Arrived      bool
	Alerts       []schedule.Alert
	NextMoves    []order.ItemStatus
	// Stock is what the stock gave a stock item at its order's release
	// (ADR 0032); "" before it, and for other modes. Staff data.
	Stock    order.StockState
	Supplier *SupplierView
	Backup   *SupplierView // while "Usar o fornecedor reserva" is possible
	Cost     *shared.Money // owner only
}

// LineView is one line of an order.
type LineView struct {
	ID    shared.OrderLineID
	Kit   *order.KitSnapshot
	Price shared.Money
	Items []shared.OrderItemID
}

// PaymentView is a payment with who recorded and voided it.
type PaymentView struct {
	ID         shared.PaymentID
	Kind       order.PaymentKind
	Amount     shared.Money
	Method     order.PaymentMethod
	RecordedBy ActorView
	RecordedAt time.Time
	Voided     *VoidView
}

// VoidView is who voided a payment, when and why.
type VoidView struct {
	By     ActorView
	At     time.Time
	Reason string
}

// TermsView is the order's terms as the order screen shows them.
type TermsView struct {
	Handover                       order.Handover
	Address                        *order.DeliveryAddress
	DepositPercent                 int
	AssemblyDays, SafetyMarginDays int
}

// View is an order as staff see it. Costs and margins are filled only
// for the owner (identity.SeesCosts); every other role gets nil. It is
// built only by toView, so no write answer can skip that rule (ADR 0030,
// Amendments).
type View struct {
	ID           shared.OrderID
	Number       string
	Customer     CustomerRef
	Status       StatusView
	Workflow     WorkflowView
	Moves        []StatusView
	Lines        []LineView
	Items        []ItemView
	Terms        TermsView
	Subtotal     shared.Money
	Freight      shared.Money
	Discount     shared.Money
	Total        shared.Money
	DepositDue   shared.Money // the full deposit, whatever was paid
	DepositOwed  shared.Money // the deposit still to pay: what Registrar pagamento prefills for Sinal
	Paid         shared.Money
	BalanceDue   shared.Money
	RefundDue    shared.Money
	DepositPaid  bool
	Released     bool
	Payments     []PaymentView
	ReleaseDate  *shared.CivilDate
	DeliveryDate shared.CivilDate
	DateByHand   bool
	ArrivalLimit shared.CivilDate
	Editable     order.Editability
	CancelReason string
	CreatedAt    time.Time
	Cost         *shared.Money   // owner only
	Margin       *catalog.Margin // owner only
	Version      int

	// Origin is where the order was made: "Da loja" for a store page order.
	Origin order.Origin
	// OnlineOnly says the order is paid only through Asaas: a store page
	// order, old ones included, takes no payment by hand (order.OnlineOnly,
	// ADR 0048). The screen hides "Registrar pagamento" with it.
	OnlineOnly bool
	// Contact is what the client typed on the store page; nil for an order
	// made by the team.
	Contact *ContactView
	// ClientLinked is "Na conta do cliente": the order is in a client
	// account (never whose).
	ClientLinked bool
	// Shipping is the frete option the order took, nil for a frete typed by
	// staff or none (ADR 0038).
	Shipping *ShippingChoiceView
	// CarrierPostedAt is when the carrier posted an order staff had not yet
	// handed over: Hoje shows it until someone moves the order.
	CarrierPostedAt *time.Time
	// SourcingPending is "Fornecedor e custo são fixados no sinal": a store
	// page order no one on the team has saved yet, whose items carry no
	// supplier or cost until then (ADR 0033).
	SourcingPending bool
	// Document is the order's own CPF or CNPJ (ADR 0042), the zero Document
	// for an order made before; it prints redacted. DocumentWhole says the
	// caller may read it whole (identity.SeesDocument: Dono and Admin);
	// anyone else's answer carries the masked form only. DocumentDiffers, the
	// note that the order's document is not the customer's registered one,
	// is set only for a caller who may read it whole.
	Document        customer.Document
	DocumentWhole   bool
	DocumentDiffers bool
	// FromAd and Measurement are the order's Meta ad and measuring consent
	// (ADR 0043, phase 4), nil when it has none.
	FromAd      *FromAdView
	Measurement *MeasurementView
	// Checkout is the order's term under "Pagar ao fazer o pedido" (ADR
	// 0046), nil for none and for an order the team cancelled while it
	// awaited its payment. Every role reads it with the order.
	Checkout *CheckoutView
}

// CheckoutView is an order's checkout term for staff: its state, what it
// asks (the sinal raised to the online minimum, or the whole order), its
// deadline and what became of a payment made after the system's cancel.
type CheckoutView struct {
	State     order.CheckoutState
	Kind      order.PaymentKind
	Amount    shared.Money
	ExpiresAt time.Time
	Late      order.LatePayment
}

// checkoutView is o's term for staff: "Aguardando pagamento" only while it
// awaits, so an order the team cancelled meanwhile shows "Cancelado".
func checkoutView(o *order.Order) *CheckoutView {
	c, ok := o.Checkout()
	if !ok || (c.State == order.CheckoutAwaiting && o.Closed()) {
		return nil
	}
	return &CheckoutView{State: c.State, Kind: o.CheckoutKind(), Amount: o.CheckoutDue(), ExpiresAt: c.ExpiresAt, Late: c.Late}
}

// ContactView is a store page order's typed contact, for staff.
// DiffersFromCustomer is "Pedido feito como {nome}": the typed name is not
// the customer's stored name, which the order was matched to by phone only.
type ContactView struct {
	Name                string
	Email               string // empty when not given
	Note                string // "Observação do cliente"
	DiffersFromCustomer bool
}

// contactView maps o's placed contact against the customer's stored name,
// ignoring case and surrounding spaces.
func contactView(o *order.Order, c CustomerFacts) *ContactView {
	pc, ok := o.Contact()
	if !ok {
		return nil
	}
	name := pc.Name.String()
	return &ContactView{
		Name: name, Email: pc.Email.String(), Note: pc.Note,
		DiffersFromCustomer: !strings.EqualFold(strings.TrimSpace(name), strings.TrimSpace(c.Name)),
	}
}

// viewParts are what the staff view reads beside the order: its customer,
// the names of the staff in its payments, and the Move its moves are listed
// for (ADR 0041).
type viewParts struct {
	customer CustomerFacts
	staff    map[shared.UserID]string
	move     order.Move
}

// toView builds the staff view of o for by, today. It is the only builder
// of View: costs and margins follow identity.SeesCosts(by.Role()).
func toView(o *order.Order, p viewParts, r readCtx) View {
	c, staff, m := p.customer, p.staff, p.move
	by := r.by
	owner := identity.SeesCosts(by.Role())
	terms := o.Terms()
	v := View{
		ID: o.ID(), Number: o.Number().String(), Customer: CustomerRef{ID: c.ID, Name: c.Name, Phone: c.Phone},
		Status: statusView(o.Status()), Workflow: workflowView(o.Workflow()), Moves: moves(o, m),
		Terms: TermsView{
			Handover: terms.Handover, Address: terms.Address, DepositPercent: terms.DepositPercent,
			AssemblyDays: o.AssemblyDaysCounted(), SafetyMarginDays: terms.SafetyMarginDays,
		},
		Subtotal: o.Subtotal(), Freight: terms.Freight, Discount: terms.Discount, Total: total(o),
		DepositDue: o.DepositDue(), DepositOwed: o.DepositOwed(), Paid: o.Paid(), BalanceDue: o.BalanceDue(), RefundDue: o.RefundDue(),
		DepositPaid: o.DepositPaid(), DeliveryDate: o.Promise(), DateByHand: o.PromiseChangedByHand(),
		ArrivalLimit: o.ArrivalLimit(), Editable: o.Editable(), CreatedAt: o.CreatedAt(), Version: o.Version(),
		Origin: o.Origin(), OnlineOnly: o.OnlineOnly(), Contact: contactView(o, c), ClientLinked: !o.ClientAccount().IsZero(),
		SourcingPending: o.HasPendingSourcing(),
		Document:        o.Document(), DocumentWhole: identity.SeesDocument(by.Role()),
	}
	v.DocumentDiffers = v.DocumentWhole && o.DocumentDiffers()
	v.Shipping = shippingChoiceView(o)
	v.Checkout = checkoutView(o)
	if at, ok := o.CarrierPostedAt(); ok {
		v.CarrierPostedAt = &at
	}
	_, v.Released = o.Released()
	if d, ok := o.ReleaseDate(); ok {
		v.ReleaseDate = &d
	}
	v.CancelReason, _ = o.CancelReason()
	v.Lines = lineViews(o)
	v.Items = itemViews(o, r, owner)
	v.Payments = paymentViews(o, staff)
	if owner {
		if cost, ok := o.Cost(); ok {
			v.Cost = &cost
		}
		if m, ok := o.Margin(); ok {
			v.Margin = &m
		}
	}
	return v
}

func statusView(s workflow.Status) StatusView {
	return StatusView{Key: string(s.Key), Label: s.Label, ClientLabel: s.ClientLabel, Phase: s.Phase}
}

func workflowView(w workflow.Workflow) WorkflowView {
	out := WorkflowView{ID: w.ID(), Version: w.Version(), Key: w.Key(), Name: w.Name()}
	for _, s := range w.Statuses() {
		out.Statuses = append(out.Statuses, statusView(s))
	}
	return out
}

// moves are the statuses Advance accepts now for a move made with m,
// cancelled left out: cancel is its own call. The order leaves out the
// statuses it never lets m make (order.Order.Moves; ADR 0041).
func moves(o *order.Order, m order.Move) []StatusView {
	var out []StatusView
	for _, s := range o.Moves(m) {
		if s.Phase != workflow.PhaseCancelled {
			out = append(out, statusView(s))
		}
	}
	return out
}

func lineViews(o *order.Order) []LineView {
	var out []LineView
	for _, l := range o.Lines() {
		lv := LineView{ID: l.ID(), Price: l.Price()}
		if k, ok := l.Kit(); ok {
			lv.Kit = &k
		}
		for _, i := range l.Items() {
			lv.Items = append(lv.Items, i.ID())
		}
		out = append(out, lv)
	}
	return out
}

func itemViews(o *order.Order, r readCtx, owner bool) []ItemView {
	alerts := o.Alerts(r.today)
	var out []ItemView
	for _, i := range o.Items() {
		snap, src := i.Snapshot(), i.Sourcing()
		v := ItemView{
			ID: i.ID(), Line: i.Line(), CatalogItem: snap.CatalogItem, Name: snap.Name, SourcingMode: snap.SourcingMode,
			Quantity: snap.Quantity, UnitPrice: snap.UnitPrice, Options: snap.Options, Status: i.Status(),
			Expected: i.Expected(), Arrived: i.Arrived(), Alerts: alerts[i.ID()], NextMoves: nextMoves(i, r.facts),
			Stock: i.Stock(),
		}
		if c, ok := i.Check(); ok {
			v.Check = &c
		}
		if d, ok := i.ArrivedOn(); ok {
			v.ArrivedOn = &d
		}
		if !src.Supplier.IsZero() {
			v.Supplier = &SupplierView{Name: src.SupplierName, LeadDays: snap.LeadDays}
		}
		if b := src.Backup; b != nil && i.Status() == order.ItemToBuy && !o.Closed() {
			v.Backup = &SupplierView{Name: b.Name, LeadDays: b.LeadDays}
		}
		if owner {
			v.Cost = src.Cost
		}
		out = append(out, v)
	}
	return out
}

func paymentViews(o *order.Order, staff map[shared.UserID]string) []PaymentView {
	var out []PaymentView
	for _, p := range o.Payments() {
		by, at := p.RecordedBy()
		v := PaymentView{ID: p.ID(), Kind: p.Kind(), Amount: p.Amount(), Method: p.Method(),
			RecordedBy: ActorView{ID: by, Name: staff[by]}, RecordedAt: at}
		if vby, vat, reason, ok := p.Void(); ok {
			v.Voided = &VoidView{By: ActorView{ID: vby, Name: staff[vby]}, At: vat, Reason: reason}
		}
		out = append(out, v)
	}
	return out
}

// staffIDs are the users an order's payments name.
func staffIDs(o *order.Order) []shared.UserID {
	var out []shared.UserID
	for _, p := range o.Payments() {
		by, _ := p.RecordedBy()
		out = append(out, by)
		if vby, _, _, ok := p.Void(); ok {
			out = append(out, vby)
		}
	}
	return out
}

// nextMoves is what the order screen may ask MoveItem for: the item's own
// next moves, less those the production board drives while the store has
// Produção on (ADR 0032).
func nextMoves(i order.Item, facts StoreFacts) []order.ItemStatus {
	var out []order.ItemStatus
	for _, to := range i.NextMoves() {
		if !i.MovedByProduction(facts.ProductionEnabled, to) {
			out = append(out, to)
		}
	}
	return out
}
