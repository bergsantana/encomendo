package order

import (
	"context"
	"fmt"
	"slices"
	"time"

	"github.com/bergsantana/encomendo/backend/internal/app/shared/authz"
	"github.com/bergsantana/encomendo/backend/internal/domain/charge"
	"github.com/bergsantana/encomendo/backend/internal/domain/order"
	"github.com/bergsantana/encomendo/backend/internal/domain/portal"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
	"github.com/bergsantana/encomendo/backend/internal/domain/workflow"
)

// ClientOrderRecord is an order as the client views of 0021 show it
// (client_orders, client_order_items, client_order_payments): the read
// model behind tracking and Minhas encomendas (ADR 0033). It is never the
// aggregate, so nothing that restores an order runs in a store page or
// client scope. It has no field for a supplier, a cost, a margin, an
// expected date, a check, an address, the placed contact, the customer,
// the tracking hash, the history or who did anything.
type ClientOrderRecord struct {
	ID              shared.OrderID
	Tenant          shared.TenantID
	Store           ClientStore
	Number          order.Number
	Origin          order.Origin
	WorkflowID      shared.WorkflowID
	WorkflowVersion int
	StatusKey       workflow.StatusKey // the last real status; a cancelled order keeps the one it left
	Cancelled       bool
	Promise         shared.CivilDate // the promise; a forecast until the sinal
	Handover        order.Handover
	Lines           []ClientLineRecord
	// The totals' parts, as orders keeps them, and the payments that are not
	// voided, summed by kind.
	Subtotal, Freight, Discount shared.Money
	DepositPercent              int
	DepositConfirmedCents       *int64 // the deposit due when it was confirmed; nil before
	DepositPaid, BalancePaid    shared.Money
	// ShippingCarrierName and ShippingServiceName name the quoted option the
	// frete came from ("Correios", "SEDEX"; a table rule has only its name),
	// and ShippingDays is its "chega em até {n} dias úteis depois de
	// enviado". All empty and nil for an order with no quoted option. They
	// are the three client_orders columns of ADR 0038; no label cost or
	// account is among them.
	ShippingCarrierName, ShippingServiceName string
	ShippingDays                             *int
	// ShipsByCarrier says the frete is a Melhor Envio option: only then
	// does the order pass through a status of phase shipped ("Enviado"),
	// so the client's steps show one (ADR 0041).
	ShipsByCarrier bool
	Linked         bool // in a client account (never whose)
	CreatedAt      time.Time
	// HasDocument says the order keeps the CPF or CNPJ the client typed
	// (ADR 0042); set only by ClientByToken, for the payment step. Never the
	// document itself.
	HasDocument bool
	// Checkout is the order's checkout term (ADR 0046), the three columns
	// client_orders gains in 0040; nil for an order placed without one.
	Checkout *order.Checkout
}

// ClientStore is the store an order belongs to, as the client views join
// it. LogoKey is the logo's storage key, empty without one: it stays on the
// server (it names the tenant), so no client view carries it; the views
// carry the logo's photo id. Pix and WhatsApp are what anyone who places an
// order there is shown, the receiver's name included (ADR 0033): Minhas
// encomendas shows them as the tracking page does.
type ClientStore struct {
	Name, Slug    string
	LogoKey       string
	PickupAddress string // "Endereço para retirada"; empty when the store set none
	Pix           portal.PixKey
	WhatsApp      string // the store's public WhatsApp number; empty when it set none
	// PaysOnline says the store's Asaas account is approved (ADR 0039): it
	// is all the client views learn of the account.
	PaysOnline bool
}

// ClientStoreView is the store of an order in a client view. The logo is
// served by the store page's own photo route, under the store's host, so
// the view carries its photo id only.
type ClientStoreView struct {
	Name, Slug string
	HasLogo    bool
	// Logo is the logo's photo id, for /api/v1/store/photos/{id}; nil
	// without a logo, or when the stored key is not the store's own logo.
	Logo *shared.PhotoID
}

// storeView is rec's store as a client view shows it.
func storeView(rec ClientOrderRecord) ClientStoreView {
	v := ClientStoreView{Name: rec.Store.Name, Slug: rec.Store.Slug, HasLogo: rec.Store.LogoKey != ""}
	if !v.HasLogo {
		return v
	}
	if id, err := portal.ParsePortalPhotoKey(rec.Store.LogoKey, rec.Tenant, portal.SlotLogo); err == nil {
		v.Logo = &id
	}
	return v
}

// ClientPix is the store's PIX key as Minhas encomendas shows it while the
// sinal is due.
type ClientPix struct {
	Kind     portal.PixKind
	Value    string
	Receiver string
}

// ClientLineRecord is one line of the order: a kit's items under its name,
// or one loose item with no kit name.
type ClientLineRecord struct {
	KitName string
	Items   []ClientItemRecord
}

// ClientItemRecord is one item in the client's words: its snapshot's name,
// quantity and option labels, and its client state ("" before the sinal).
type ClientItemRecord struct {
	Name     string
	Quantity int
	Options  []ClientOption
	State    order.ClientState
}

// ClientOption is one chosen option, by name and label.
type ClientOption struct{ Name, Label string }

// ClientOrderView is the order as its client sees it, on the tracking page
// and in Minhas encomendas. It is its own type, never View with fields
// left out (backend/CLAUDE.md, product rules): a supplier, a cost, a
// margin, an alert, an expected date, a check, a staff name, the history,
// an address or what the store knows of the customer has no field here,
// and none may be added (docs/architecture.md section 2, rule 7).
type ClientOrderView struct {
	ID              shared.OrderID // the client area's; zero on the tracking page
	Store           ClientStoreView
	Number          string
	Steps           []TrackingStep
	Cancelled       bool
	AwaitingDeposit bool              // "Aguardando o sinal": not released by the sinal yet
	DeliveryDate    *shared.CivilDate // the promise; nil while awaiting the sinal and once cancelled
	Handover        order.Handover
	PickupAddress   string // the store's, for a pickup only
	Items           []ClientItem
	Total, Paid     shared.Money
	BalanceDue      shared.Money
	DepositDue      shared.Money // what is still due of the sinal; zero once paid
	Linked          bool
	// Freight is the frete in Total, and Shipping the option it came from in
	// the client's words, nil for none ("Frete R$ {valor} ({opção})"). Never
	// the quoted price, which staff may have adjusted, a cost or an account.
	Freight  shared.Money
	Shipping *StoreShippingChoice
	// Shipments are the packages on their way, with the carrier, the code
	// and the events a client may see (ADR 0038): never a label's cost, a
	// supplier's code, the store's document or Melhor Envio's ids.
	Shipments []ClientShipmentView
	// Pix and WhatsApp are Minhas encomendas' own (MyOrder): the store's
	// PIX key while the sinal is due, and its WhatsApp number for "Falar
	// com a loja". The tracking page leaves both out: the store page reads
	// them from the portal itself.
	Pix      *ClientPix
	WhatsApp string
	// PayViaLink is Minhas encomendas' too: the store takes online payment
	// and something is due that can be paid online, so the PIX key is not
	// shown and the client pays on the order's link that the store sent.
	// Minhas encomendas has no payment block of its own (ADR 0039).
	PayViaLink bool
	// OrderDocument is the tracking page's: the order keeps the CPF or CNPJ
	// the client typed, so the payment step offers "Usar o CPF/CNPJ
	// informado no pedido" (ADR 0042). Never the document.
	OrderDocument bool
	// PaymentTerm is "Aguardando pagamento" while the order waits for its
	// payment at checkout, or why an expired one was cancelled and what
	// became of a late payment (ADR 0046 section 7); nil once it is paid or
	// released, and for every other order. Amounts and dates only.
	PaymentTerm *ClientCheckoutView
}

// ClientCheckoutView is an order's checkout term as its client sees it:
// awaiting or expired, the kind and amount asked, the deadline, and what
// became of a payment made after the cancel. Never a staff name, the
// account or the Taxa do Encomendo (rule 7). Whole says the amount is the
// whole order, frete included, whatever Kind says (ADR 0048 choice D).
type ClientCheckoutView struct {
	State     order.CheckoutState
	Kind      order.PaymentKind
	Amount    shared.Money
	ExpiresAt time.Time
	Late      order.LatePayment
	Whole     bool
}

// TrackingStep is one status of the order's workflow by its client label:
// done (a check), current ("Agora") or upcoming.
type TrackingStep struct {
	Label string
	State StepState
}

// StepState is where a step stands. The values are part of the contract.
type StepState string

// The step states.
const (
	StepDone     StepState = "done"
	StepCurrent  StepState = "current"
	StepUpcoming StepState = "upcoming"
)

// ClientItem is one item in plain words: no status, date or check, only
// its client state.
type ClientItem struct {
	Name     string
	Quantity int
	Options  []string // "Cor da costura: Vermelha"
	State    order.ClientState
}

// ClientOrderSummary is one card of Minhas encomendas.
type ClientOrderSummary struct {
	ID              shared.OrderID
	Store           ClientStoreView
	Number          string
	Step            string // the current status's client label
	Cancelled       bool
	AwaitingDeposit bool
	// AwaitingPayment is "Aguardando pagamento" in place of the step and the
	// date: the order waits for its payment at checkout (ADR 0046).
	AwaitingPayment bool
	DeliveryDate    *shared.CivilDate
	BalanceDue      shared.Money
}

// NewClientOrderView builds the client's view of rec, whose workflow
// version is wf. The steps are wf's client labels in order; a cancelled
// order shows one step. Before the sinal (phase draft or awaiting_deposit)
// the date is left out: the promise is set when the store records it (ADR
// 0033). It returns an error for a status wf does not hold, a broken
// record.
func NewClientOrderView(rec ClientOrderRecord, wf workflow.Workflow) (ClientOrderView, error) {
	phase, err := clientPhase(rec, wf)
	if err != nil {
		return ClientOrderView{}, err
	}
	a, err := clientAmountsOf(rec)
	if err != nil {
		return ClientOrderView{}, err
	}
	v := ClientOrderView{
		ID: rec.ID, Store: storeView(rec), Number: rec.Number.String(), Steps: clientSteps(rec, wf),
		Cancelled: rec.Cancelled, AwaitingDeposit: awaitingSinal(rec, phase), DeliveryDate: clientDate(rec, phase),
		Handover: rec.Handover, Items: clientItems(rec), Total: a.total, Paid: a.paid, BalanceDue: a.balanceDue,
		DepositDue: a.depositOwed, Linked: rec.Linked, Freight: rec.Freight, Shipping: recordChoice(rec),
		PaymentTerm: clientCheckout(rec, a),
	}
	if rec.Handover == order.HandoverPickup {
		v.PickupAddress = rec.Store.PickupAddress
	}
	return v, nil
}

// newClientSummary builds rec's card of Minhas encomendas.
func newClientSummary(rec ClientOrderRecord, wf workflow.Workflow) (ClientOrderSummary, error) {
	phase, err := clientPhase(rec, wf)
	if err != nil {
		return ClientOrderSummary{}, err
	}
	a, err := clientAmountsOf(rec)
	if err != nil {
		return ClientOrderSummary{}, err
	}
	step := workflow.Cancelled.ClientLabel
	if !rec.Cancelled {
		st, _ := wf.Status(rec.StatusKey) // clientPhase found it
		step = st.ClientLabel
	}
	return ClientOrderSummary{
		ID: rec.ID, Store: storeView(rec), Number: rec.Number.String(), Step: step,
		Cancelled: rec.Cancelled, AwaitingDeposit: awaitingSinal(rec, phase), DeliveryDate: clientDate(rec, phase),
		BalanceDue: a.balanceDue, AwaitingPayment: awaitsCheckout(rec),
	}, nil
}

// recordChoice is the option rec's frete came from in the client's words, nil
// for an order with none.
func recordChoice(rec ClientOrderRecord) *StoreShippingChoice {
	if rec.ShippingDays == nil {
		return nil
	}
	return &StoreShippingChoice{Name: optionName(rec.ShippingCarrierName, rec.ShippingServiceName), Days: *rec.ShippingDays}
}

// clientPhase is the phase of rec's status in wf, or cancelled.
func clientPhase(rec ClientOrderRecord, wf workflow.Workflow) (workflow.Phase, error) {
	if wf.ID() != rec.WorkflowID || wf.Version() != rec.WorkflowVersion {
		return "", fmt.Errorf("client view of order %s: workflow %s v%d given for v%d: %w",
			rec.ID, wf.ID(), wf.Version(), rec.WorkflowVersion, order.ErrInvalidRecord)
	}
	st, ok := wf.Status(rec.StatusKey)
	if !ok {
		return "", fmt.Errorf("client view of order %s: status %q: %w", rec.ID, rec.StatusKey, order.ErrInvalidRecord)
	}
	if rec.Cancelled {
		return workflow.PhaseCancelled, nil
	}
	return st.Phase, nil
}

// awaitingSinal reports whether rec still waits for its sinal: its status
// is before the sinal's phase (draft or awaiting_deposit) and no sinal was
// confirmed. A recorded sinal fixes the promise at once, while the team
// moves the status on later, so the confirmation counts too.
func awaitingSinal(rec ClientOrderRecord, p workflow.Phase) bool {
	// An order with no sinal due (0%) awaits nothing: the page says "Pedido
	// confirmado!" at once, although the system releases it a moment later
	// (ADR 0039 section 9).
	if rec.DepositPercent == 0 || awaitsCheckout(rec) {
		return false
	}
	return (p == workflow.PhaseDraft || p == workflow.PhaseAwaitingDeposit) && rec.DepositConfirmedCents == nil
}

// clientDate is the promise, or nil while the sinal is due and once the
// order is cancelled: before the sinal the date is only a forecast (ADR
// 0033, "Aguardando o sinal. A data é confirmada quando a loja recebe o
// sinal.").
func clientDate(rec ClientOrderRecord, p workflow.Phase) *shared.CivilDate {
	if awaitingSinal(rec, p) || awaitsCheckout(rec) || p == workflow.PhaseCancelled || rec.Promise.IsZero() {
		return nil
	}
	d := rec.Promise
	return &d
}

// clientSteps are the client's words for the order's way: every status of
// its workflow, less those of phase shipped for an order that does not ship
// by a carrier, which never passes through them (ADR 0041).
func clientSteps(rec ClientOrderRecord, wf workflow.Workflow) []TrackingStep {
	if rec.Cancelled {
		return []TrackingStep{{Label: workflow.Cancelled.ClientLabel, State: StepCurrent}}
	}
	statuses := slices.DeleteFunc(wf.Statuses(), func(s workflow.Status) bool {
		return s.Phase == workflow.PhaseShipped && !rec.ShipsByCarrier
	})
	current := slices.IndexFunc(statuses, func(s workflow.Status) bool { return s.Key == rec.StatusKey })
	out := make([]TrackingStep, len(statuses))
	for i, s := range statuses {
		state := StepUpcoming
		switch {
		case i < current:
			state = StepDone
		case i == current:
			state = StepCurrent
		}
		out[i] = TrackingStep{Label: s.ClientLabel, State: state}
	}
	return out
}

func clientItems(rec ClientOrderRecord) []ClientItem {
	var out []ClientItem
	for _, l := range rec.Lines {
		for _, it := range l.Items {
			ci := ClientItem{Name: it.Name, Quantity: it.Quantity, State: it.State}
			for _, o := range it.Options {
				ci.Options = append(ci.Options, o.Name+": "+o.Label)
			}
			out = append(out, ci)
		}
	}
	return out
}

// clientAmounts are an order's money as the client sees it.
type clientAmounts struct {
	total, paid, balanceDue, deposit, depositOwed shared.Money
}

// clientAmountsOf computes rec's amounts from its parts, as the aggregate
// does (domain/order pricing.go; TestClientAmounts_MatchTheDomain keeps the
// two equal): total = subtotal + freight − discount; the deposit is the
// deposit base, subtotal − discount, times the percent, rounded half up, or,
// once confirmed, the amount confirmed, never above that base (the frete
// leaves the sinal, ADR 0038); what is still due never goes below zero.
func clientAmountsOf(rec ClientOrderRecord) (clientAmounts, error) {
	currency := rec.Subtotal.Currency()
	total := rec.Subtotal.Cents() + rec.Freight.Cents() - rec.Discount.Cents()
	base := max(rec.Subtotal.Cents()-rec.Discount.Cents(), 0)
	deposit := (base*int64(rec.DepositPercent) + 50) / 100
	if rec.DepositConfirmedCents != nil {
		deposit = min(*rec.DepositConfirmedCents, base)
	}
	paid := rec.DepositPaid.Cents() + rec.BalancePaid.Cents()
	cents := []int64{total, paid, max(total-paid, 0), deposit, max(deposit-rec.DepositPaid.Cents(), 0)}
	money := make([]shared.Money, len(cents))
	for i, c := range cents {
		m, err := shared.NewMoney(c, currency)
		if err != nil {
			return clientAmounts{}, fmt.Errorf("client view of order %s: %w", rec.ID, err)
		}
		money[i] = m
	}
	return clientAmounts{total: money[0], paid: money[1], balanceDue: money[2], deposit: money[3], depositOwed: money[4]}, nil
}

// ForClients is what the client area asks of orders (Minhas encomendas).
// Every method calls authz.RequireClient and reads the client read model
// only: never the history, the sourcing, the progress, the alert marks or
// production (ADR 0033).
type ForClients interface {
	// MyOrders returns one page of the account's orders, from every store,
	// newest first.
	MyOrders(ctx context.Context, p shared.PageRequest) (shared.Page[ClientOrderSummary], error)
	// MyOrder returns one of the account's orders; any other is ErrNotFound,
	// the same as one that does not exist.
	MyOrder(ctx context.Context, id shared.OrderID) (ClientOrderView, error)
}

var _ ForClients = (*Service)(nil)

// MyOrders implements ForClients.
func (s *Service) MyOrders(ctx context.Context, p shared.PageRequest) (shared.Page[ClientOrderSummary], error) {
	if _, err := authz.RequireClient(ctx); err != nil {
		return shared.Page[ClientOrderSummary]{}, err
	}
	var out shared.Page[ClientOrderSummary]
	err := s.d.Tx.WithinTx(ctx, func(ctx context.Context) error {
		page, err := s.d.Repo.ClientOrders(ctx, p)
		if err != nil {
			return fmt.Errorf("client orders: %w", err)
		}
		flows := newWorkflowCache(s.d.Workflows)
		out = shared.Page[ClientOrderSummary]{Items: make([]ClientOrderSummary, 0, len(page.Items)), NextCursor: page.NextCursor}
		for _, rec := range page.Items {
			wf, err := flows.get(ctx, rec.WorkflowID, rec.WorkflowVersion)
			if err != nil {
				return err
			}
			sum, err := newClientSummary(rec, wf)
			if err != nil {
				return err
			}
			out.Items = append(out.Items, sum)
		}
		return nil
	})
	return out, err
}

// MyOrder implements ForClients.
func (s *Service) MyOrder(ctx context.Context, id shared.OrderID) (ClientOrderView, error) {
	if _, err := authz.RequireClient(ctx); err != nil {
		return ClientOrderView{}, err
	}
	var out ClientOrderView
	err := s.d.Tx.WithinTx(ctx, func(ctx context.Context) error {
		rec, err := s.d.Repo.ClientOrder(ctx, id)
		if err != nil {
			return fmt.Errorf("client order %s: %w", id, err)
		}
		if out, err = s.clientView(ctx, rec); err != nil {
			return err
		}
		withStoreReach(&out, rec.Store)
		return nil
	})
	return out, err
}

// withStoreReach adds what Minhas encomendas shows of the store besides the
// order: the WhatsApp number, and while something is due either the PIX key
// (as the tracking page shows it) or, once the store's Asaas account is
// approved and the amount reaches Asaas's minimum, PayViaLink in its place
// (ADR 0039 sections 1 and 13). The key stays below the minimum.
func withStoreReach(v *ClientOrderView, s ClientStore) {
	v.WhatsApp = s.WhatsApp
	if v.Cancelled {
		return
	}
	if v.PaymentTerm != nil {
		// Paid online only, on the order's link: never the manual PIX key,
		// whatever the amount (ADR 0046 answer 2).
		v.PayViaLink = s.PaysOnline
		return
	}
	due := v.DepositDue
	if due.Cents() <= 0 {
		due = v.BalanceDue
	}
	online := s.PaysOnline && charge.PayableOnline(due)
	v.PayViaLink = online && due.Cents() > 0
	if v.DepositDue.Cents() <= 0 || s.Pix.Zero() || (s.PaysOnline && charge.PayableOnline(v.DepositDue)) {
		return
	}
	v.Pix = &ClientPix{Kind: s.Pix.Kind, Value: s.Pix.Value, Receiver: s.Pix.Receiver}
}

// clientView builds rec's client view with its own workflow version and its
// shipments.
func (s *Service) clientView(ctx context.Context, rec ClientOrderRecord) (ClientOrderView, error) {
	wf, err := s.d.Workflows.Get(ctx, rec.WorkflowID, rec.WorkflowVersion)
	if err != nil {
		return ClientOrderView{}, fmt.Errorf("workflow of order %s: %w", rec.ID, err)
	}
	v, err := NewClientOrderView(rec, wf)
	v.OrderDocument = rec.HasDocument
	if err != nil || s.d.Shipping == nil {
		return v, err
	}
	// The record's id is known here and never reaches the tracking page.
	list, err := s.d.Shipping.ClientShipments(ctx, rec.ID)
	if err != nil {
		return ClientOrderView{}, fmt.Errorf("shipments of order %s: %w", rec.ID, err)
	}
	v.Shipments = clientShipments(list)
	return v, nil
}

// workflowCache reads each workflow version once per call.
type workflowCache struct {
	source Workflows
	known  map[workflowVersion]workflow.Workflow
}

type workflowVersion struct {
	id shared.WorkflowID
	n  int
}

func newWorkflowCache(w Workflows) *workflowCache {
	return &workflowCache{source: w, known: map[workflowVersion]workflow.Workflow{}}
}

func (c *workflowCache) get(ctx context.Context, id shared.WorkflowID, n int) (workflow.Workflow, error) {
	k := workflowVersion{id, n}
	if wf, ok := c.known[k]; ok {
		return wf, nil
	}
	wf, err := c.source.Get(ctx, id, n)
	if err != nil {
		return workflow.Workflow{}, fmt.Errorf("workflow %s v%d: %w", id, n, err)
	}
	c.known[k] = wf
	return wf, nil
}

// awaitsCheckout reports whether rec is open and waits for its payment at
// checkout (ADR 0046).
func awaitsCheckout(rec ClientOrderRecord) bool {
	return rec.Checkout != nil && rec.Checkout.State == order.CheckoutAwaiting && !rec.Cancelled
}

// clientCheckout is rec's checkout term as the client sees it, nil once it
// is paid or released, or cancelled by the team (ADR 0046 section 7). The
// amount mirrors order.Order.CheckoutDue on the client amounts.
func clientCheckout(rec ClientOrderRecord, a clientAmounts) *ClientCheckoutView {
	c := rec.Checkout
	if c == nil || (!awaitsCheckout(rec) && c.State != order.CheckoutExpired) {
		return nil
	}
	kind, amount := checkoutAsk(a)
	return &ClientCheckoutView{State: c.State, Kind: kind, Amount: amount, ExpiresAt: c.ExpiresAt, Late: c.Late, Whole: amount.Cents() == a.total.Cents()}
}

// checkoutAsk is what the checkout asks of an order with amounts a:
// order.CheckoutAmount, the domain's own rule, so the amount the store page
// charges is always the one that settles the term (ADR 0046 choices D and
// F, ADR 0048 choice D).
func checkoutAsk(a clientAmounts) (order.PaymentKind, shared.Money) {
	if a.deposit.IsZero() {
		return order.PaymentBalance, a.total
	}
	return order.PaymentDeposit, order.CheckoutAmount(a.total, a.deposit)
}
