package order

import (
	"context"
	"fmt"

	"github.com/bergsantana/encomendo/backend/internal/app/shared/authz"
	"github.com/bergsantana/encomendo/backend/internal/domain/identity"
	"github.com/bergsantana/encomendo/backend/internal/domain/order"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// ForStorefront is what the store page asks of orders (ADR 0033). Every
// method calls authz.RequireStore first, so a staff or system caller and
// any scope but a store page's are refused; none returns a customer, a
// supplier, a cost or a date other than the promise. The only write is
// Place's new order (and a claim): the store page writes nothing
// staff-only.
type ForStorefront interface {
	// Quote is Monte o seu's live total, sinal and ready-by date, on the
	// store's own terms. Nothing is written.
	Quote(ctx context.Context, in StoreQuoteInput) (StoreQuoteView, error)
	// Place is "Fazer pedido".
	Place(ctx context.Context, in StorePlaceInput) (StorePlacedView, error)
	// Track is the client's view of the order with that tracking token, or
	// ErrTrackingNotFound.
	Track(ctx context.Context, token shared.Secret) (ClientOrderView, error)
	// Claim adds the order with that tracking token to the logged-in
	// client's account; the first claim wins (order.ErrClaimedByOther).
	Claim(ctx context.Context, token shared.Secret) (ClaimResult, error)
}

// Storefront implements ForStorefront over the Service's ports. It is its
// own type because its Quote is not the staff Quote.
type Storefront struct{ s *Service }

var _ ForStorefront = (*Storefront)(nil)

// Storefront returns the store page's side of the service.
func (s *Service) Storefront() *Storefront { return &Storefront{s: s} }

// StoreQuoteInput is the cart: its lines and how the client receives it.
// The client sends no terms (ADR 0033).
type StoreQuoteInput struct {
	Lines    []LineRequest
	Handover order.Handover
}

// StoreQuoteView is what the store page shows of a cart. It never carries
// the assembly days, the safety margin, a supplier, a cost or an item's
// expected date, only the ready-by date (ADR 0033, Availability and
// capacity).
type StoreQuoteView struct {
	Lines          []StoreQuoteLine
	Total          shared.Money // the lines' total; no frete
	Deposit        shared.Money // "Sinal para confirmar"
	DepositPercent int
	// NoDepositDue is "Sem sinal": no line asks for one, or the store's
	// "Pedir sinal" is off (ADR 0039 section 9). The order is then
	// confirmed as soon as it is placed.
	NoDepositDue   bool
	ReadyBy        shared.CivilDate // "Pronto até", if the sinal were paid today
	FreightToAgree bool             // "Frete a combinar com a loja", on a delivery
}

// StoreQuoteLine is one line of the cart: a kit or a loose item.
type StoreQuoteLine struct {
	Kit   *StoreKitRef
	Price shared.Money
	Items []StoreQuoteItem
}

// StoreKitRef names a kit line's kit.
type StoreKitRef struct {
	ID   shared.KitID
	Name string
}

// StoreQuoteItem is one item of a cart line.
type StoreQuoteItem struct {
	Name      string
	Quantity  int
	UnitPrice shared.Money
	Options   []string // "Cor da costura: Vermelha"
	// ReadyNow is "Pronta entrega": a stock item available now for this
	// quantity. Never a count.
	ReadyNow bool
}

// ClaimResult is a successful claim: ClaimClaimed or ClaimAlreadyYours.
type ClaimResult struct {
	Outcome ClaimOutcome
}

// quoteTracking stands in for the tracking hash of an order a quote makes
// in memory and never saves.
func quoteTracking() shared.SecretHash { return shared.SecretHash{0x9} }

// storeAddressLabel names a store page order's address on the staff
// screen: the client typed it, it is no address of the customer's.
const storeAddressLabel = "Página da loja"

// Quote implements ForStorefront: the order Place would make of the cart
// now, through the same lines, terms, plan and stock checks, with nothing
// written. It returns the catalog's refusal for an item or a kit not on the
// page, and a *shared.ValidationError.
func (f *Storefront) Quote(ctx context.Context, in StoreQuoteInput) (StoreQuoteView, error) {
	s := f.s
	caller, err := authz.RequireStore(ctx)
	if err != nil {
		return StoreQuoteView{}, err
	}
	var out StoreQuoteView
	err = s.d.Tx.WithinTx(ctx, func(ctx context.Context) error {
		w, err := s.storeCtx(ctx)
		if err != nil {
			return err
		}
		w.preview = true
		lines, err := s.storeLines(ctx, in.Lines)
		if err != nil {
			return err
		}
		terms, err := storeTerms(w.facts, lines, in.Handover, s.quoteAddress(in.Handover))
		if err != nil {
			return err
		}
		contact, err := quoteContact()
		if err != nil {
			return err
		}
		o, onShelf, err := s.newStoreOrder(ctx, storeDraft{
			tenant: caller.Tenant, lines: lines, terms: terms, customer: shared.CustomerID(s.d.IDs.NewID()),
			number: 1, tracking: quoteTracking(), contact: contact,
		}, w)
		if err != nil {
			return err
		}
		out = storeQuoteView(o, onShelf)
		return nil
	})
	return out, err
}

// storeCtx reads the store's facts and the clock for a store page call.
// There is no staff author: by stays the zero principal.
func (s *Service) storeCtx(ctx context.Context) (writeCtx, error) {
	return s.writeCtx(ctx, shared.Principal{})
}

// storeLines resolves the cart's lines against the published catalog and
// gives every line and item a fresh id, as newLines does for staff.
func (s *Service) storeLines(ctx context.Context, reqs []LineRequest) ([]order.LineSpec, error) {
	if err := checkRequests(reqs); err != nil {
		return nil, err
	}
	specs, err := s.d.Catalog.StoreLines(ctx, reqs)
	if err != nil {
		return nil, err
	}
	for i := range specs {
		s.freshIDs(&specs[i])
	}
	return specs, nil
}

// storeTerms are a store page order's terms: the store's own deposit
// percent, the days a staff order of these lines would take (the kits' own
// assembly days and safety margin, the longest of them, else the store's;
// 0022 lets the store page scope store them), no discount, and a freight of
// zero, "a combinar" (ADR 0033). The client sends none of them.
func storeTerms(f StoreFacts, lines []order.LineSpec, h order.Handover, addr *order.DeliveryAddress) (order.Terms, error) {
	t, err := newBaseline(f, lines)
	if err != nil {
		return order.Terms{}, err
	}
	t.Handover, t.Address = h, addr
	return t, nil
}

// quoteAddress stands in for the address a delivery quote has not asked
// for yet: an address changes neither price nor date, and it is never
// saved.
func (s *Service) quoteAddress(h order.Handover) *order.DeliveryAddress {
	if h != order.HandoverDelivery {
		return nil
	}
	return &order.DeliveryAddress{ID: shared.AddressID(s.d.IDs.NewID()), Label: storeAddressLabel}
}

// quoteContact stands in for the contact a quote has not asked for yet;
// it is never saved or shown.
func quoteContact() (*order.PlacedContact, error) {
	name, err := identity.ParsePersonName("Cliente")
	if err != nil {
		return nil, err
	}
	return &order.PlacedContact{Name: name}, nil
}

// storeDraft is what a store page order is made of.
type storeDraft struct {
	tenant   shared.TenantID
	lines    []order.LineSpec
	terms    order.Terms
	customer shared.CustomerID
	number   order.Number
	tracking shared.SecretHash
	contact  *order.PlacedContact
}

// newStoreOrder makes the store page order of d on the store's current
// workflow, dated and promised as Create dates a staff order (order.New,
// then the capacity plan and the shelf), and answers which stock items the
// shelf holds now.
func (s *Service) newStoreOrder(ctx context.Context, d storeDraft, w writeCtx) (*order.Order, map[shared.OrderItemID]bool, error) {
	wf, err := s.d.Workflows.Current(ctx)
	if err != nil {
		return nil, nil, fmt.Errorf("current workflow: %w", err)
	}
	o, err := order.New(order.NewSpec{
		Tenant: d.tenant, ID: shared.OrderID(s.d.IDs.NewID()), Number: d.number, Customer: d.customer,
		Workflow: wf, Lines: d.lines, Terms: d.terms, Tracking: d.tracking, Now: w.now, Today: w.today,
		Origin: order.OriginStore, Contact: d.contact,
	})
	if err != nil {
		return nil, nil, err
	}
	onShelf, err := s.prepareStore(ctx, o, w.read())
	if err != nil {
		return nil, nil, err
	}
	return o, onShelf, nil
}

// prepareStore is prepare for a store page scope (ADR 0033): the capacity
// plan counts the week's started units through store_started_units, and
// the shelf answers through AvailableForStore.
func (s *Service) prepareStore(ctx context.Context, o *order.Order, r readCtx) (map[shared.OrderItemID]bool, error) {
	if err := applyPlanWith(ctx, storeQueue{repo: s.d.Repo}, []*order.Order{o}, r); err != nil {
		return nil, err
	}
	if s.d.Stock == nil {
		return nil, nil
	}
	return s.applyStockWith(ctx, []*order.Order{o}, r, s.d.Stock.AvailableForStore)
}

// storeQueue is the capacity plan's reader in a store page scope. The
// queue ("Na fila") is read from orders, which the store page cannot read,
// so a store page order plans as if no released order waited ahead of it;
// the promise is set again when the store records the sinal. The week's
// started units come from store_started_units.
type storeQueue struct{ repo Repository }

// InHouseQueue answers no queue: the store page cannot read one.
func (storeQueue) InHouseQueue(context.Context, shared.TenantID, bool) ([]QueuedItem, error) {
	return nil, nil
}

// StartedUnits ignores the tenant: the store function reads the scope's.
func (q storeQueue) StartedUnits(ctx context.Context, _ shared.TenantID, from, to shared.CivilDate) (int, error) {
	return q.repo.StoreStartedUnits(ctx, from, to)
}

// storeQuoteView maps the in-memory order o for the store page; onShelf
// says which of its stock items the shelf holds now.
func storeQuoteView(o *order.Order, onShelf map[shared.OrderItemID]bool) StoreQuoteView {
	t := o.Terms()
	v := StoreQuoteView{
		Total: total(o), Deposit: o.DepositDue(), DepositPercent: t.DepositPercent, NoDepositDue: o.NoDepositDue(), ReadyBy: o.Promise(),
		FreightToAgree: t.Handover == order.HandoverDelivery,
	}
	for _, l := range o.Lines() {
		ql := StoreQuoteLine{Price: l.Price()}
		if k, ok := l.Kit(); ok {
			ql.Kit = &StoreKitRef{ID: k.Kit, Name: k.Name}
		}
		for _, i := range l.Items() {
			snap := i.Snapshot()
			qi := StoreQuoteItem{Name: snap.Name, Quantity: snap.Quantity, UnitPrice: snap.UnitPrice, ReadyNow: onShelf[i.ID()]}
			for _, opt := range snap.Options {
				qi.Options = append(qi.Options, opt.Name+": "+opt.Label)
			}
			ql.Items = append(ql.Items, qi)
		}
		v.Lines = append(v.Lines, ql)
	}
	return v
}

// Track implements ForStorefront from the client read model only: it
// never reads the history, the sourcing, the progress, the alert marks or
// production. It works whether the page is published or not.
func (f *Storefront) Track(ctx context.Context, token shared.Secret) (ClientOrderView, error) {
	s := f.s
	if _, err := authz.RequireStore(ctx); err != nil {
		return ClientOrderView{}, err
	}
	var out ClientOrderView
	err := s.d.Tx.WithinTx(ctx, func(ctx context.Context) error {
		rec, err := s.d.Repo.ClientByToken(ctx, token)
		if err != nil {
			return fmt.Errorf("track order: %w", err)
		}
		out, err = s.clientView(ctx, rec)
		// The tracking answer leaves the id out: the link is the order's
		// only name there.
		out.ID = shared.OrderID{}
		return err
	})
	return out, err
}

// Claim implements ForStorefront. It needs a logged-in client
// (shared.ErrUnauthenticated otherwise). An order already in this account
// is a success; one in another account is order.ErrClaimedByOther; an
// unknown token is ErrTrackingNotFound.
func (f *Storefront) Claim(ctx context.Context, token shared.Secret) (ClaimResult, error) {
	s := f.s
	caller, err := authz.RequireStore(ctx)
	if err != nil {
		return ClaimResult{}, err
	}
	if caller.Client.IsZero() {
		return ClaimResult{}, shared.ErrUnauthenticated
	}
	var out ClaimResult
	err = s.d.Tx.WithinTx(ctx, func(ctx context.Context) error {
		outcome, err := s.d.Repo.Claim(ctx, token, caller.Client, s.d.Clock.Now())
		if err != nil {
			return fmt.Errorf("claim order: %w", err)
		}
		switch outcome {
		case ClaimClaimed, ClaimAlreadyYours:
			out = ClaimResult{Outcome: outcome}
			return nil
		case ClaimOtherAccount:
			return order.ErrClaimedByOther
		case ClaimNotFound:
			return ErrTrackingNotFound
		}
		return fmt.Errorf("claim order: unknown outcome %q", outcome)
	})
	return out, err
}
