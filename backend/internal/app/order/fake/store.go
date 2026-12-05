package fake

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	apporder "github.com/bergsantana/encomendo/backend/internal/app/order"
	appshared "github.com/bergsantana/encomendo/backend/internal/app/shared"
	"github.com/bergsantana/encomendo/backend/internal/app/shared/authz"
	sharedfake "github.com/bergsantana/encomendo/backend/internal/app/shared/fake"
	"github.com/bergsantana/encomendo/backend/internal/domain/customer"
	"github.com/bergsantana/encomendo/backend/internal/domain/identity"
	"github.com/bergsantana/encomendo/backend/internal/domain/order"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
	"github.com/bergsantana/encomendo/backend/internal/domain/shipping"
	"github.com/bergsantana/encomendo/backend/internal/domain/workflow"
)

// The store page and client area half of Orders, as 0021's store functions
// and client views answer: a store page scope reaches only its own store's
// rows and only through these, a client scope only its account's orders,
// and every other scope none of them.

var (
	errNotStoreScope  = errors.New("fake: needs a store page scope (42501)")
	errNotClientScope = errors.New("fake: needs a client scope")
	errNotStaffScope  = errors.New("fake: needs a staff scope (42501)")
	errStoreInsert    = errors.New("fake: new row violates row-level security policy for a store page order")
)

// SetStore sets what the client views join for tenant's orders: the
// store's name, slug, logo and pickup address.
func (r *Orders) SetStore(tenant shared.TenantID, s apporder.ClientStore) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.stores[tenant] = s
}

// enterStore checks the call runs in a store page scope's transaction and
// returns with the lock held and the scope's tenant.
func (r *Orders) enterStore(ctx context.Context) (shared.TenantID, error) {
	scope := appshared.ScopeFrom(ctx)
	if !scope.Store || scope.Validate() != nil {
		return shared.TenantID{}, errNotStoreScope
	}
	return scope.TenantID, r.enterAny(ctx, scope.TenantID)
}

// InsertFromStore implements apporder.Repository with 0021's tenant_insert
// checks for a store page scope: a store order with no author, account,
// release, deposit, freight, discount, payment, sourcing or hand-over, at
// version 1, at its workflow's first awaiting_deposit status, with only its
// created entry.
func (r *Orders) InsertFromStore(ctx context.Context, o *order.Order) error {
	tenant, err := r.enterStore(ctx)
	if err != nil {
		return err
	}
	defer r.mu.Unlock()
	if tenant != o.TenantID() {
		return errors.New("fake: new row violates row-level security policy")
	}
	rec := o.Record()
	if err := checkStoreInsert(rec, o); err != nil {
		return err
	}
	if err := r.checkStoreTerms(ctx, rec); err != nil {
		return err
	}
	k := orderKey{o.TenantID(), o.ID()}
	if _, ok := r.rows[k]; ok {
		return fmt.Errorf("fake: order %s exists: %w", o.ID(), shared.ErrConflict)
	}
	if err := r.heldElsewhere(k, rec); err != nil {
		return err
	}
	r.store(ctx, k, rec, o.PendingHistory())
	return nil
}

// freightIsNotTheChoices mirrors 0030's store page insert policy: the frete
// is zero with no quoted option and the option's price with one. (The policy
// also checks a table option against the store's own rules, which the fake
// has no table for; the shipping contract tests cover that half.)
func freightIsNotTheChoices(t order.Terms) bool {
	if t.Shipping == nil {
		return !t.Freight.IsZero()
	}
	return t.Freight != t.Shipping.Option.Price
}

func checkStoreInsert(rec order.Record, o *order.Order) error {
	first, ok := firstAwaiting(o.Workflow())
	switch {
	case rec.Origin != order.OriginStore, !rec.CreatedBy.IsZero(), !rec.ClientAccount.IsZero(), rec.Contact == nil,
		!rec.ReleaseDate.IsZero(), !rec.ReleasedBy.IsZero(), rec.DepositConfirmedCents != nil, len(rec.Payments) > 0,
		freightIsNotTheChoices(rec.Terms), !rec.Terms.Discount.IsZero(), !rec.CancelledAt.IsZero(), !rec.HandedOverAt.IsZero(),
		!rec.CarrierPostedAt.IsZero(),
		rec.PromiseChangedByHand, rec.Version != 1, !ok || rec.StatusKey != first:
		return errStoreInsert
	}
	for _, l := range rec.Lines {
		for _, it := range l.Items {
			if !it.SourcingPending || it.Check != nil || !it.ArrivedOn.IsZero() ||
				(it.Status != order.ItemToBuy && it.Status != order.ItemPlanned) {
				return errStoreInsert
			}
		}
	}
	for _, e := range o.PendingHistory() {
		if e.Kind != order.HistoryCreated || !e.By.IsZero() {
			return errStoreInsert
		}
	}
	return nil
}

// LinkStore gives InsertFromStore the store's settings, which 0021's
// tenant_insert compares a store page order with.
func (r *Orders) LinkStore(s apporder.Store) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.settings = s
}

// checkStoreTerms is the rest of tenant_insert for a store page scope: the
// store's current workflow, its deposit percent, and the number the counter
// gave this store last. The days are free within their bounds, because a
// kit's own days apply to a store page order as to a staff one (0022). Without
// LinkStore and Link it checks nothing more. The caller holds the lock.
func (r *Orders) checkStoreTerms(ctx context.Context, rec order.Record) error {
	if r.settings == nil || r.workflows == nil {
		return nil
	}
	f, err := r.settings.Facts(ctx)
	if err != nil {
		return err
	}
	wf, err := r.workflows.Current(ctx)
	if err != nil {
		return err
	}
	t := rec.Terms
	// 0029: the store's percent while "Pedir sinal" is on, or 0% (no sinal
	// due, ADR 0039 section 9).
	percentOK := t.DepositPercent == 0 || (f.AsksDeposit && t.DepositPercent == f.DepositPercent)
	if !percentOK || !dayBound(t.AssemblyDays) || !dayBound(t.SafetyMarginDays) ||
		rec.WorkflowID != wf.ID() || rec.WorkflowVersion != wf.Version() || rec.Number != r.numbers[rec.Tenant] {
		return errStoreInsert
	}
	return nil
}

// dayBound is the CHECK of orders.assembly_days and safety_margin_days.
func dayBound(days int) bool { return days >= 0 && days <= 60 }

func firstAwaiting(wf workflow.Workflow) (workflow.StatusKey, bool) {
	for _, s := range wf.Statuses() {
		if s.Phase == workflow.PhaseAwaitingDeposit {
			return s.Key, true
		}
	}
	return "", false
}

// StoreStartedUnits implements apporder.Repository as store_started_units:
// a store page scope, and a window of 0 to 7 days.
func (r *Orders) StoreStartedUnits(ctx context.Context, from, to shared.CivilDate) (int, error) {
	tenant, err := r.enterStore(ctx)
	if err != nil {
		return 0, err
	}
	defer r.mu.Unlock()
	if days := from.DaysUntil(to); days < 0 || days > 7 {
		return 0, fmt.Errorf("fake: store_started_units window of %d days (22023)", days)
	}
	units := 0
	for _, rec := range r.scopeRows(tenant) {
		for _, l := range rec.Lines {
			for _, it := range l.Items {
				if d := it.StartedOn; !d.IsZero() && !d.Before(from) && d.Before(to) {
					units += it.Snapshot.Quantity
				}
			}
		}
	}
	return units, nil
}

// ClientByToken implements apporder.Repository: the store's order with
// token, in a store page scope, or ErrTrackingNotFound.
func (r *Orders) ClientByToken(ctx context.Context, token shared.Secret) (apporder.ClientOrderRecord, error) {
	tenant, err := r.enterStore(ctx)
	if err != nil {
		return apporder.ClientOrderRecord{}, err
	}
	defer r.mu.Unlock()
	for _, rec := range r.scopeRows(tenant) {
		if rec.Tracking == token.Hash() {
			out, err := r.clientRecord(ctx, rec)
			out.HasDocument = !rec.Document.IsZero()
			return out, err
		}
	}
	return apporder.ClientOrderRecord{}, apporder.ErrTrackingNotFound
}

// ClientOrders implements apporder.Repository: the client scope's account's
// orders of every store, newest first. The cursor is an offset.
func (r *Orders) ClientOrders(ctx context.Context, p shared.PageRequest) (shared.Page[apporder.ClientOrderRecord], error) {
	account, err := r.enterClient(ctx)
	if err != nil {
		return shared.Page[apporder.ClientOrderRecord]{}, err
	}
	defer r.mu.Unlock()
	start := 0
	if c := p.Cursor(); c != "" {
		if start, err = strconv.Atoi(c); err != nil || start < 0 {
			return shared.Page[apporder.ClientOrderRecord]{}, cursorError()
		}
	}
	var mine []order.Record
	for _, rec := range r.rows {
		if rec.ClientAccount == account {
			mine = append(mine, rec)
		}
	}
	slices.SortFunc(mine, func(a, b order.Record) int {
		return cmp.Or(b.CreatedAt.Compare(a.CreatedAt), cmp.Compare(b.ID.String(), a.ID.String()))
	})
	var out shared.Page[apporder.ClientOrderRecord]
	for i := start; i < len(mine) && len(out.Items) < p.Limit(); i++ {
		cr, err := r.clientRecord(ctx, mine[i])
		if err != nil {
			return shared.Page[apporder.ClientOrderRecord]{}, err
		}
		out.Items = append(out.Items, cr)
	}
	if next := start + len(out.Items); next < len(mine) {
		out.NextCursor = strconv.Itoa(next)
	}
	return out, nil
}

// ClientOrder implements apporder.Repository: in a client scope an order of
// the account's, in a store page scope one of the store's.
func (r *Orders) ClientOrder(ctx context.Context, id shared.OrderID) (apporder.ClientOrderRecord, error) {
	scope := appshared.ScopeFrom(ctx)
	var sees func(order.Record) bool
	switch {
	case scope.Store:
		tenant, err := r.enterStore(ctx)
		if err != nil {
			return apporder.ClientOrderRecord{}, err
		}
		sees = func(rec order.Record) bool { return rec.Tenant == tenant }
	default:
		account, err := r.enterClient(ctx)
		if err != nil {
			return apporder.ClientOrderRecord{}, err
		}
		sees = func(rec order.Record) bool { return rec.ClientAccount == account }
	}
	defer r.mu.Unlock()
	for k, rec := range r.rows {
		if k.id == id && sees(rec) {
			return r.clientRecord(ctx, rec)
		}
	}
	return apporder.ClientOrderRecord{}, apporder.ErrNotFound
}

// enterClient checks the call runs in a client scope's transaction and
// returns with the lock held and the account.
func (r *Orders) enterClient(ctx context.Context) (shared.ClientAccountID, error) {
	scope := appshared.ScopeFrom(ctx)
	if scope.ClientAccountID.IsZero() || scope.Validate() != nil {
		return shared.ClientAccountID{}, errNotClientScope
	}
	if !sharedfake.InTx(ctx) {
		return shared.ClientAccountID{}, appshared.ErrNoTransaction
	}
	r.mu.Lock()
	if r.fail != nil {
		r.mu.Unlock()
		return shared.ClientAccountID{}, r.fail
	}
	return scope.ClientAccountID, nil
}

// Claim implements apporder.Repository as store_claim_order.
func (r *Orders) Claim(ctx context.Context, token shared.Secret, account shared.ClientAccountID, at time.Time) (apporder.ClaimOutcome, error) {
	tenant, err := r.enterStore(ctx)
	if err != nil {
		return "", err
	}
	defer r.mu.Unlock()
	if account.IsZero() {
		return "", errors.New("fake: store_claim_order: no account (22023)")
	}
	for k, rec := range r.rows {
		if k.tenant != tenant || rec.Tracking != token.Hash() {
			continue
		}
		switch rec.ClientAccount {
		case account:
			return apporder.ClaimAlreadyYours, nil
		case shared.ClientAccountID{}:
			rec.ClientAccount = account
			r.store(ctx, k, rec, []order.HistoryEntry{{Kind: order.HistoryClientLinked, At: at}})
			return apporder.ClaimClaimed, nil
		default:
			return apporder.ClaimOtherAccount, nil
		}
	}
	return apporder.ClaimNotFound, nil
}

// UnlinkClient implements apporder.Repository as staff_unlink_client: a
// staff scope, and only when the order is in account.
func (r *Orders) UnlinkClient(ctx context.Context, id shared.OrderID, account shared.ClientAccountID) (bool, error) {
	scope := appshared.ScopeFrom(ctx)
	if scope.Store || scope.UserID.IsZero() {
		return false, errNotStaffScope
	}
	if err := r.enter(ctx, scope.TenantID); err != nil {
		return false, err
	}
	defer r.mu.Unlock()
	k := orderKey{scope.TenantID, id}
	rec, ok := r.rows[k]
	if !ok || account.IsZero() || rec.ClientAccount != account {
		return false, nil
	}
	rec.ClientAccount = shared.ClientAccountID{}
	r.store(ctx, k, rec, nil)
	return true, nil
}

// clientRecord is rec as the client views show it. The caller holds the
// lock.
func (r *Orders) clientRecord(ctx context.Context, rec order.Record) (apporder.ClientOrderRecord, error) {
	if r.workflows == nil {
		return apporder.ClientOrderRecord{}, errors.New("fake: Link the workflows first")
	}
	wf, err := r.workflows.Get(ctx, rec.WorkflowID, rec.WorkflowVersion)
	if err != nil {
		return apporder.ClientOrderRecord{}, err
	}
	return ClientRecordOf(rec, wf, r.stores[rec.Tenant])
}

// ClientRecordOf builds the client read model of rec, made on wf, in store,
// as the client views compute it: the client state of each item with
// order.ClientStateOf (the views' CASE), the payments that are not voided
// summed by kind, and nothing else of the order.
func ClientRecordOf(rec order.Record, wf workflow.Workflow, store apporder.ClientStore) (apporder.ClientOrderRecord, error) {
	st, ok := wf.Status(rec.StatusKey)
	if !ok {
		return apporder.ClientOrderRecord{}, fmt.Errorf("fake: status %q not in %s", rec.StatusKey, wf.Key())
	}
	phase := st.Phase
	cancelled := !rec.CancelledAt.IsZero()
	if cancelled {
		phase = workflow.PhaseCancelled
	}
	currency := rec.Terms.Freight.Currency()
	out := apporder.ClientOrderRecord{
		ID: rec.ID, Tenant: rec.Tenant, Store: store, Number: rec.Number, Origin: originOf(rec),
		WorkflowID: rec.WorkflowID, WorkflowVersion: rec.WorkflowVersion, StatusKey: rec.StatusKey,
		Cancelled: cancelled, Promise: rec.Promise, Handover: rec.Terms.Handover,
		Freight: rec.Terms.Freight, Discount: rec.Terms.Discount, DepositPercent: rec.Terms.DepositPercent,
		DepositConfirmedCents: rec.DepositConfirmedCents, Linked: !rec.ClientAccount.IsZero(), CreatedAt: rec.CreatedAt,
	}
	if c := rec.Checkout; c != nil {
		cc := *c
		out.Checkout = &cc
	}
	if c := rec.Terms.Shipping; c != nil {
		days := c.Option.Days
		out.ShippingCarrierName, out.ShippingServiceName, out.ShippingDays = c.Option.CarrierName, c.Option.ServiceName, &days
		out.ShipsByCarrier = rec.Terms.Handover == order.HandoverDelivery && c.Option.Source == shipping.SourceMelhorEnvio
	}
	var subtotal, deposit, balance int64
	for _, l := range rec.Lines {
		subtotal += l.Price.Cents()
		out.Lines = append(out.Lines, clientLine(l, phase))
	}
	for _, p := range rec.Payments {
		switch {
		case !p.VoidedAt.IsZero():
		case p.Kind == order.PaymentDeposit:
			deposit += p.Amount.Cents()
		default:
			balance += p.Amount.Cents()
		}
	}
	var err error
	if out.Subtotal, err = shared.NewMoney(subtotal, currency); err != nil {
		return apporder.ClientOrderRecord{}, err
	}
	if out.DepositPaid, err = shared.NewMoney(deposit, currency); err != nil {
		return apporder.ClientOrderRecord{}, err
	}
	out.BalancePaid, err = shared.NewMoney(balance, currency)
	return out, err
}

func originOf(rec order.Record) order.Origin {
	if rec.Origin == "" {
		return order.OriginAdmin
	}
	return rec.Origin
}

func clientLine(l order.LineRecord, phase workflow.Phase) apporder.ClientLineRecord {
	var out apporder.ClientLineRecord
	if l.Kit != nil {
		out.KitName = l.Kit.Name
	}
	for _, it := range l.Items {
		ci := apporder.ClientItemRecord{
			Name: it.Snapshot.Name, Quantity: it.Snapshot.Quantity,
			State: order.ClientStateOf(it.Status, it.Snapshot.SourcingMode, phase),
		}
		for _, o := range it.Snapshot.Options {
			ci.Options = append(ci.Options, apporder.ClientOption{Name: o.Name, Label: o.Label})
		}
		out.Items = append(out.Items, ci)
	}
	return out
}

// Catalog: the store page's lines and the sourcing a store page order
// takes at the team's first save.

// ErrNotOnStore is the fake catalog's refusal of an item or a kit that is
// not on the store page (unpublished or archived), as app/catalog's will
// be (step 7.7).
var ErrNotOnStore = fmt.Errorf("fake catalog: not on the store page: %w", shared.ErrNotFound)

// StoreLines implements apporder.Catalog: published, unarchived items and
// kits only, priced as OrderLines prices them, with no sourcing, in a store
// page scope.
func (c *Catalog) StoreLines(ctx context.Context, reqs []apporder.LineRequest) ([]order.LineSpec, error) {
	if !appshared.ScopeFrom(ctx).Store {
		return nil, errNotStoreScope
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	out := make([]order.LineSpec, 0, len(reqs))
	for i, r := range reqs {
		if err := c.onStore(r); err != nil {
			return nil, fmt.Errorf("lines[%d]: %w", i, err)
		}
		if err := c.onRequest(i, r); err != nil {
			return nil, err
		}
		l, err := c.line(r)
		if err != nil {
			return nil, err
		}
		for j := range l.Items {
			l.Items[j].Sourcing = order.Sourcing{}
		}
		out = append(out, l)
	}
	return out, nil
}

func (c *Catalog) onStore(r apporder.LineRequest) error {
	ids := []shared.ItemID{r.Item}
	if !r.Kit.IsZero() {
		k, ok := c.kits[r.Kit]
		if !ok || !k.Published {
			return ErrNotOnStore
		}
		ids = k.Order
	}
	for _, id := range ids {
		if it, ok := c.items[id]; !ok || !it.Published || it.Archived {
			return ErrNotOnStore
		}
	}
	return nil
}

// Sourcing implements apporder.Catalog: each known item's sourcing now,
// for a staff scope with order:write.
func (c *Catalog) Sourcing(ctx context.Context, ids []shared.ItemID) (map[shared.ItemID]order.Sourcing, error) {
	if err := requireOrderWrite(ctx); err != nil {
		return nil, err
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	c.sourcingCalls++
	out := map[shared.ItemID]order.Sourcing{}
	for _, id := range ids {
		if it, ok := c.items[id]; ok {
			out[id] = it.Sourcing
		}
	}
	return out, nil
}

// SourcingCalls returns how many times Sourcing was asked.
func (c *Catalog) SourcingCalls() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.sourcingCalls
}

// ForStoreOrder implements apporder.Customers as store_customer: in a
// store page scope, the store's customer with phone, its name kept, or a
// new one. A customer Add stored belongs to every store, as the fake is
// one store's; one this made belongs to the store that made it. The name
// must be trimmed, 1 to 120 characters (22023 otherwise). doc, required,
// goes only to a customer this call creates, as store_customer_document
// fills only a customer of its own transaction; for any other, differs says
// doc is not the customer's document (a customer with none differs).
func (f *Customers) ForStoreOrder(ctx context.Context, phone, name string, doc customer.Document) (shared.CustomerID, bool, error) {
	scope := appshared.ScopeFrom(ctx)
	if !scope.Store {
		return shared.CustomerID{}, false, errNotStoreScope
	}
	if n := strings.TrimSpace(name); !shared.ValidWhatsAppPhone(phone) || n == "" || n != name || utf8.RuneCountInString(n) > 120 {
		return shared.CustomerID{}, false, errors.New("fake: store_customer: bad phone or name (22023)")
	}
	if doc.IsZero() {
		return shared.CustomerID{}, false, errors.New("fake: store_customer_document: no document (22023)")
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, c := range f.byID {
		if store, made := f.storeOf[c.ID]; c.Phone == phone && (!made || store == scope.TenantID) {
			return c.ID, !c.Document.Equal(doc), nil
		}
	}
	c := apporder.CustomerFacts{ID: shared.CustomerID(f.next()), Name: name, Phone: phone, Document: doc}
	sharedfake.KeepOnRollback(ctx, &f.mu, f.byID, c.ID)
	sharedfake.KeepOnRollback(ctx, &f.mu, f.storeOf, c.ID)
	f.byID[c.ID] = c
	f.storeOf[c.ID] = scope.TenantID
	return c.ID, false, nil
}

// DocumentOf returns the document the fake keeps for customer id.
func (f *Customers) DocumentOf(id shared.CustomerID) customer.Document {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.byID[id].Document
}

func requireOrderWrite(ctx context.Context) error {
	_, err := authz.Require(ctx, identity.PermOrderWrite)
	return err
}

// refuseStore is what a staff-only port answers a store page scope.
func refuseStore(ctx context.Context) error {
	if appshared.ScopeFrom(ctx).Store {
		return errFence
	}
	return nil
}
