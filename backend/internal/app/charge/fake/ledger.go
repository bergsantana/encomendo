package fake

import (
	"bytes"
	"cmp"
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"time"

	appcharge "github.com/bergsantana/encomendo/backend/internal/app/charge"
	appshared "github.com/bergsantana/encomendo/backend/internal/app/shared"
	sharedfake "github.com/bergsantana/encomendo/backend/internal/app/shared/fake"
	"github.com/bergsantana/encomendo/backend/internal/domain/charge"
	"github.com/bergsantana/encomendo/backend/internal/domain/order"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

type accountRow struct {
	rec       charge.AccountRecord
	secrets   appcharge.AccountSecrets
	refreshed time.Time
}

type pixRow struct{ payload, image string }

type orderRow struct {
	tenant shared.TenantID
	owed   int64
	closed bool
}

type eventRow struct {
	tenant shared.TenantID
	appcharge.InboxEvent
	processed time.Time
	failed    time.Time
	next      time.Time
	lastError string
}

// Ledger is the in-memory rows of the charge context: payment accounts,
// charges with their attempts, the webhook inbox, and the orders the store
// page knows by tracking token. Like adapter/postgres it refuses calls
// outside a fake transaction, keeps rows of a store apart, lets only a staff
// or system scope reach accounts and charges and only a store page scope
// reach the store functions, checks versions, keeps the provider ids of a
// store's attempts unique, and undoes a failed transaction's writes.
type Ledger struct {
	mu       sync.Mutex
	accounts map[shared.TenantID]*accountRow
	refs     map[string]shared.TenantID
	charges  map[shared.ChargeID]charge.Record
	pix      map[shared.ChargeAttemptID]pixRow
	events   map[shared.ID]*eventRow
	notes    []noteRow
	tokens   map[shared.SecretHash]orderRow2
	fail     error
	clock    appshared.Clock
	// checkouts are the orders awaiting their checkout payment (ADR 0046),
	// and the store page orders with a saldo (ADR 0048), for InUse.
	checkouts map[shared.OrderID]checkoutRow
	// feeRates are the stores' own Taxa do Encomendo; a store not in it has
	// the default.
	feeRates map[shared.TenantID]charge.FeeRate
}

type noteRow struct {
	tenant shared.TenantID
	appcharge.Note
}

type orderRow2 struct {
	id shared.OrderID
	orderRow
}

// NewLedger returns an empty ledger.
func NewLedger() *Ledger {
	return &Ledger{
		accounts: map[shared.TenantID]*accountRow{}, refs: map[string]shared.TenantID{}, charges: map[shared.ChargeID]charge.Record{},
		pix: map[shared.ChargeAttemptID]pixRow{}, events: map[shared.ID]*eventRow{}, tokens: map[shared.SecretHash]orderRow2{},
	}
}

// WithClock makes the ledger read the time from clock, which stamps the
// charges and attempts the store page makes and decides expiry; without
// one it reads the wall clock. It returns the ledger.
func (l *Ledger) WithClock(clock appshared.Clock) *Ledger {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.clock = clock
	return l
}

// now is the ledger's time. Call it with mu held or not: the clock is set
// before use.
func (l *Ledger) now() time.Time {
	if l.clock != nil {
		return l.clock.Now()
	}
	return time.Now().UTC()
}

// SetFeeRate makes rate the store's Taxa do Encomendo, as the platform
// sets tenants.fee_basis_points: AddAttempt then refuses an attempt priced
// at any other rate.
func (l *Ledger) SetFeeRate(tenant shared.TenantID, rate charge.FeeRate) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.feeRates == nil {
		l.feeRates = map[shared.TenantID]charge.FeeRate{}
	}
	l.feeRates[tenant] = rate
}

// SetAcceptedTerms rewrites the store's account as if its owner had
// accepted t, such as an older version of the terms before a new one
// shipped. It panics without an account: a test that calls it first opens
// one.
func (l *Ledger) SetAcceptedTerms(tenant shared.TenantID, t charge.TermsAcceptance) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.accounts[tenant].rec.Terms = t
}

// feeRate is the store's rate. Call it with mu held.
func (l *Ledger) feeRate(tenant shared.TenantID) charge.FeeRate {
	if r, ok := l.feeRates[tenant]; ok {
		return r
	}
	return charge.DefaultFeeRate
}

// Fail makes every later call return err; nil heals it.
func (l *Ledger) Fail(err error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.fail = err
}

// AddOrder makes the order of the store known to the store page by token,
// owing owedCents. The store functions of Postgres read the order's total
// less its payments; the fake takes the number.
func (l *Ledger) AddOrder(tenant shared.TenantID, id shared.OrderID, token shared.Secret, owedCents int64) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.tokens[token.Hash()] = orderRow2{id: id, orderRow: orderRow{tenant: tenant, owed: owedCents}}
}

// SetOrder changes what a known order owes and whether it is cancelled.
func (l *Ledger) SetOrder(id shared.OrderID, owedCents int64, closed bool) {
	l.mu.Lock()
	defer l.mu.Unlock()
	for k, o := range l.tokens {
		if o.id == id {
			o.owed, o.closed = owedCents, closed
			l.tokens[k] = o
		}
	}
}

// Deliver puts a webhook event in a store's inbox, as the webhook function
// does after checking the token. It returns false for an event id the store
// already has.
func (l *Ledger) Deliver(tenant shared.TenantID, id shared.ID, providerEventID, eventType string, body []byte, at time.Time) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	for _, e := range l.events {
		if e.tenant == tenant && e.ProviderEventID == providerEventID {
			return false
		}
	}
	l.events[id] = &eventRow{tenant: tenant, InboxEvent: appcharge.InboxEvent{ID: id, ProviderEventID: providerEventID, Type: eventType, Body: bytes.Clone(body), ReceivedAt: at}}
	return true
}

// LastRefreshed returns when the account was last read from the provider.
func (l *Ledger) LastRefreshed(tenant shared.TenantID) time.Time {
	l.mu.Lock()
	defer l.mu.Unlock()
	if a := l.accounts[tenant]; a != nil {
		return a.refreshed
	}
	return time.Time{}
}

// Accounts returns the appcharge.Accounts over the ledger.
func (l *Ledger) Accounts() appcharge.Accounts { return accounts{l} }

// Charges returns the appcharge.Charges over the ledger.
func (l *Ledger) Charges() appcharge.Charges { return charges{l} }

// StoreCharges returns the appcharge.StoreCharges over the ledger.
func (l *Ledger) StoreCharges() appcharge.StoreCharges { return storeCharges{l} }

// Inbox returns the appcharge.Inbox over the ledger.
func (l *Ledger) Inbox() appcharge.Inbox { return inbox{l} }

// Reports returns the appcharge.Reports over the ledger.
func (l *Ledger) Reports() appcharge.Reports { return reports{l} }

// begin checks the call: inside a fake transaction, no injected failure.
func (l *Ledger) begin(ctx context.Context) error {
	if !sharedfake.InTx(ctx) {
		return appshared.ErrNoTransaction
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.fail
}

// staffScope returns the scope of ctx when it is a staff or system scope of
// tenant; otherwise an error, as Postgres's policies would show no row.
func staffScope(ctx context.Context, tenant shared.TenantID) error {
	s := appshared.ScopeFrom(ctx)
	if s.Store || s.TenantID != tenant || tenant.IsZero() || (s.UserID.IsZero() && !s.System) {
		return fmt.Errorf("fake charge ledger: this call needs a staff or system scope of the store")
	}
	return nil
}

func storeScope(ctx context.Context) (shared.TenantID, error) {
	s := appshared.ScopeFrom(ctx)
	if !s.Store || s.TenantID.IsZero() {
		return shared.TenantID{}, errors.New("fake charge ledger: this call needs a store page scope")
	}
	return s.TenantID, nil
}

type accounts struct{ l *Ledger }

func (a accounts) ByTenant(ctx context.Context, tenant shared.TenantID) (*charge.Account, appcharge.AccountSecrets, error) {
	if err := a.l.begin(ctx); err != nil {
		return nil, appcharge.AccountSecrets{}, err
	}
	if err := staffScope(ctx, tenant); err != nil {
		return nil, appcharge.AccountSecrets{}, err
	}
	a.l.mu.Lock()
	defer a.l.mu.Unlock()
	row := a.l.accounts[tenant]
	if row == nil {
		return nil, appcharge.AccountSecrets{}, appcharge.ErrAccountNotFound
	}
	acc, err := charge.RestoreAccount(row.rec)
	if err != nil {
		return nil, appcharge.AccountSecrets{}, err
	}
	sec := row.secrets
	sec.KeyCiphertext = bytes.Clone(sec.KeyCiphertext)
	return acc, sec, nil
}

func (a accounts) Create(ctx context.Context, acc *charge.Account, sec appcharge.AccountSecrets) error {
	if err := a.l.begin(ctx); err != nil {
		return err
	}
	if err := staffScope(ctx, acc.TenantID()); err != nil {
		return err
	}
	a.l.mu.Lock()
	defer a.l.mu.Unlock()
	if _, taken := a.l.accounts[acc.TenantID()]; taken {
		return fmt.Errorf("create account: %w", shared.ErrConflict)
	}
	if _, taken := a.l.refs[sec.Ref]; taken {
		return fmt.Errorf("create account, reference taken: %w", shared.ErrConflict)
	}
	a.l.accounts[acc.TenantID()] = &accountRow{rec: acc.Record(), secrets: sec}
	a.l.refs[sec.Ref] = acc.TenantID()
	tenant := acc.TenantID()
	sharedfake.OnRollback(ctx, func() {
		a.l.mu.Lock()
		defer a.l.mu.Unlock()
		delete(a.l.accounts, tenant)
		delete(a.l.refs, sec.Ref)
	})
	return nil
}

func (a accounts) Save(ctx context.Context, acc *charge.Account) error {
	if err := a.l.begin(ctx); err != nil {
		return err
	}
	if err := staffScope(ctx, acc.TenantID()); err != nil {
		return err
	}
	a.l.mu.Lock()
	defer a.l.mu.Unlock()
	row := a.l.accounts[acc.TenantID()]
	if row == nil {
		return appcharge.ErrAccountNotFound
	}
	if row.rec.Version != acc.Version() {
		return shared.ErrVersionConflict
	}
	old := row.rec
	rec := acc.Record()
	rec.Version++
	row.rec = rec
	sharedfake.OnRollback(ctx, func() {
		a.l.mu.Lock()
		defer a.l.mu.Unlock()
		row.rec = old
	})
	return nil
}

func (a accounts) Refreshed(ctx context.Context, tenant shared.TenantID, at time.Time) error {
	if err := a.l.begin(ctx); err != nil {
		return err
	}
	if err := staffScope(ctx, tenant); err != nil {
		return err
	}
	a.l.mu.Lock()
	defer a.l.mu.Unlock()
	row := a.l.accounts[tenant]
	if row == nil {
		return appcharge.ErrAccountNotFound
	}
	old := row.refreshed
	row.refreshed = at
	sharedfake.OnRollback(ctx, func() {
		a.l.mu.Lock()
		defer a.l.mu.Unlock()
		row.refreshed = old
	})
	return nil
}

type charges struct{ l *Ledger }

// restore rebuilds a charge from its stored record, a copy the caller owns.
func restore(rec charge.Record) (*charge.Charge, error) {
	c, err := charge.Restore(rec)
	if err != nil {
		return nil, fmt.Errorf("fake charge ledger: stored charge: %w", err)
	}
	return c, nil
}

// find returns the charges of tenant that keep, newest first.
func (c charges) find(ctx context.Context, tenant shared.TenantID, keep func(charge.Record) bool) ([]*charge.Charge, error) {
	if err := c.l.begin(ctx); err != nil {
		return nil, err
	}
	if err := staffScope(ctx, tenant); err != nil {
		return nil, err
	}
	c.l.mu.Lock()
	defer c.l.mu.Unlock()
	var recs []charge.Record
	for _, r := range c.l.charges {
		if r.Tenant == tenant && keep(r) {
			recs = append(recs, r)
		}
	}
	slices.SortFunc(recs, func(a, b charge.Record) int {
		if d := b.CreatedAt.Compare(a.CreatedAt); d != 0 {
			return d
		}
		return bytes.Compare(b.ID[:], a.ID[:])
	})
	out := make([]*charge.Charge, 0, len(recs))
	for _, r := range recs {
		ch, err := restore(r)
		if err != nil {
			return nil, err
		}
		out = append(out, ch)
	}
	return out, nil
}

func (c charges) ByID(ctx context.Context, tenant shared.TenantID, id shared.ChargeID) (*charge.Charge, error) {
	got, err := c.find(ctx, tenant, func(r charge.Record) bool { return r.ID == id })
	if err != nil {
		return nil, err
	}
	if len(got) == 0 {
		return nil, appcharge.ErrChargeNotFound
	}
	return got[0], nil
}

func (c charges) ByOrder(ctx context.Context, tenant shared.TenantID, ord shared.OrderID) ([]*charge.Charge, error) {
	return c.find(ctx, tenant, func(r charge.Record) bool { return r.Order == ord })
}

func (c charges) OpenByOrder(ctx context.Context, tenant shared.TenantID, ord shared.OrderID) ([]*charge.Charge, error) {
	return c.find(ctx, tenant, func(r charge.Record) bool { return r.Order == ord && r.State == charge.StateOpen })
}

func (c charges) byRef(ctx context.Context, tenant shared.TenantID, match func(charge.ProviderRefs) bool) (*charge.Charge, error) {
	got, err := c.find(ctx, tenant, func(r charge.Record) bool {
		return slices.ContainsFunc(r.Attempts, func(a charge.AttemptRecord) bool { return match(a.Provider) })
	})
	if err != nil {
		return nil, err
	}
	if len(got) == 0 {
		return nil, appcharge.ErrChargeNotFound
	}
	return got[0], nil
}

func (c charges) ByProviderPayment(ctx context.Context, tenant shared.TenantID, id string) (*charge.Charge, error) {
	return c.byRef(ctx, tenant, func(r charge.ProviderRefs) bool { return r.Payment == id })
}

func (c charges) ByProviderInstallment(ctx context.Context, tenant shared.TenantID, id string) (*charge.Charge, error) {
	return c.byRef(ctx, tenant, func(r charge.ProviderRefs) bool { return r.Installment != "" && r.Installment == id })
}

func (c charges) Attention(ctx context.Context, tenant shared.TenantID) ([]*charge.Charge, error) {
	got, err := c.find(ctx, tenant, func(r charge.Record) bool { return r.State == charge.StateToRefund || r.State == charge.StateContested })
	slices.Reverse(got) // oldest first
	return got, err
}

func (c charges) Stale(ctx context.Context, tenant shared.TenantID, olderThan time.Time, limit int) ([]*charge.Charge, error) {
	got, err := c.find(ctx, tenant, func(r charge.Record) bool {
		return slices.ContainsFunc(r.Attempts, func(a charge.AttemptRecord) bool {
			return a.State == charge.AttemptPending && a.CreatedAt.Before(olderThan)
		})
	})
	slices.Reverse(got)
	if limit > 0 && len(got) > limit {
		got = got[:limit]
	}
	return got, err
}

func (c charges) Expiring(ctx context.Context, tenant shared.TenantID, now time.Time, limit int) ([]*charge.Charge, error) {
	got, err := c.find(ctx, tenant, func(r charge.Record) bool {
		return r.State == charge.StateOpen && !r.ExpiresAt.IsZero() && !r.ExpiresAt.After(now)
	})
	slices.SortStableFunc(got, func(a, b *charge.Charge) int {
		ea, _ := a.ExpiresAt()
		eb, _ := b.ExpiresAt()
		return ea.Compare(eb)
	})
	if limit > 0 && len(got) > limit {
		got = got[:limit]
	}
	return got, err
}

// holdingStates are the attempt states whose money the provider accepted
// and could still give back or lose.
var holdingStates = []charge.AttemptState{
	charge.AttemptConfirmed, charge.AttemptReceived, charge.AttemptPartiallyRefunded, charge.AttemptContested, charge.AttemptToRefund,
}

func (c charges) Holding(ctx context.Context, tenant shared.TenantID, since time.Time, limit int) ([]*charge.Charge, error) {
	got, err := c.find(ctx, tenant, func(r charge.Record) bool {
		return slices.ContainsFunc(r.Attempts, func(a charge.AttemptRecord) bool {
			return slices.Contains(holdingStates, a.State) && !a.CreatedAt.Before(since)
		})
	})
	if limit > 0 && len(got) > limit {
		got = got[:limit]
	}
	return got, err
}

// providerTaken reports whether another attempt of the store already has one
// of the record's provider payment ids.
func (l *Ledger) providerTaken(rec charge.Record) bool {
	for _, a := range rec.Attempts {
		for _, o := range l.charges {
			if o.Tenant != rec.Tenant {
				continue
			}
			for _, oa := range o.Attempts {
				if oa.Provider.Payment == a.Provider.Payment && oa.ID != a.ID {
					return true
				}
			}
		}
	}
	return false
}

func (c charges) Create(ctx context.Context, ch *charge.Charge) error {
	if err := c.l.begin(ctx); err != nil {
		return err
	}
	if err := staffScope(ctx, ch.TenantID()); err != nil {
		return err
	}
	c.l.mu.Lock()
	defer c.l.mu.Unlock()
	rec := ch.Record()
	if _, taken := c.l.charges[rec.ID]; taken || c.l.providerTaken(rec) {
		return fmt.Errorf("create charge: %w", shared.ErrConflict)
	}
	c.l.charges[rec.ID] = rec
	sharedfake.OnRollback(ctx, func() {
		c.l.mu.Lock()
		defer c.l.mu.Unlock()
		delete(c.l.charges, rec.ID)
	})
	return nil
}

func (c charges) Save(ctx context.Context, ch *charge.Charge) error {
	if err := c.l.begin(ctx); err != nil {
		return err
	}
	if err := staffScope(ctx, ch.TenantID()); err != nil {
		return err
	}
	c.l.mu.Lock()
	defer c.l.mu.Unlock()
	old, ok := c.l.charges[ch.ID()]
	if !ok || old.Tenant != ch.TenantID() {
		return appcharge.ErrChargeNotFound
	}
	if old.Version != ch.Version() {
		return shared.ErrVersionConflict
	}
	rec := ch.Record()
	if c.l.providerTaken(rec) {
		return fmt.Errorf("save charge: %w", shared.ErrConflict)
	}
	rec.Version++
	c.l.charges[rec.ID] = rec
	sharedfake.OnRollback(ctx, func() {
		c.l.mu.Lock()
		defer c.l.mu.Unlock()
		c.l.charges[old.ID] = old
	})
	return nil
}

// Note implements appcharge.Charges.
func (c charges) Note(ctx context.Context, n appcharge.Note) error {
	if err := c.l.begin(ctx); err != nil {
		return err
	}
	scope := appshared.ScopeFrom(ctx)
	if err := staffScope(ctx, scope.TenantID); err != nil {
		return err
	}
	c.l.mu.Lock()
	defer c.l.mu.Unlock()
	if rec, ok := c.l.charges[n.Charge]; !ok || rec.Tenant != scope.TenantID {
		return appcharge.ErrChargeNotFound
	}
	c.l.notes = append(c.l.notes, noteRow{tenant: scope.TenantID, Note: n})
	sharedfake.OnRollback(ctx, func() {
		c.l.mu.Lock()
		defer c.l.mu.Unlock()
		c.l.notes = slices.DeleteFunc(c.l.notes, func(r noteRow) bool { return r.ID == n.ID })
	})
	return nil
}

// Notes implements appcharge.Charges.
func (c charges) Notes(ctx context.Context, tenant shared.TenantID, ord shared.OrderID) ([]appcharge.Note, error) {
	if err := c.l.begin(ctx); err != nil {
		return nil, err
	}
	if err := staffScope(ctx, tenant); err != nil {
		return nil, err
	}
	c.l.mu.Lock()
	defer c.l.mu.Unlock()
	var out []appcharge.Note
	for _, r := range c.l.notes {
		if rec, ok := c.l.charges[r.Charge]; r.tenant == tenant && ok && rec.Order == ord {
			out = append(out, r.Note)
		}
	}
	slices.SortStableFunc(out, func(a, b appcharge.Note) int { return a.At.Compare(b.At) })
	return out, nil
}

type storeCharges struct{ l *Ledger }

// order finds the store's order by token, as the store functions do: a
// token of another store is no order.
func (s storeCharges) order(ctx context.Context, token shared.Secret) (orderRow2, bool, error) {
	if err := s.l.begin(ctx); err != nil {
		return orderRow2{}, false, err
	}
	tenant, err := storeScope(ctx)
	if err != nil {
		return orderRow2{}, false, err
	}
	s.l.mu.Lock()
	defer s.l.mu.Unlock()
	o, ok := s.l.tokens[token.Hash()]
	if !ok || o.tenant != tenant {
		return orderRow2{}, false, nil
	}
	return o, true, nil
}

func (s storeCharges) Settings(ctx context.Context) (appcharge.StoreSettings, error) {
	if err := s.l.begin(ctx); err != nil {
		return appcharge.StoreSettings{}, err
	}
	tenant, err := storeScope(ctx)
	if err != nil {
		return appcharge.StoreSettings{}, err
	}
	s.l.mu.Lock()
	defer s.l.mu.Unlock()
	row := s.l.accounts[tenant]
	if row == nil || row.rec.State != charge.AccountApproved {
		return appcharge.StoreSettings{}, nil
	}
	return appcharge.StoreSettings{
		Approved: true, InstallmentCost: row.rec.InstallmentCost, Anticipation: row.rec.Anticipation,
		AnticipationPayer: row.rec.AnticipationPayer,
	}, nil
}

func (s storeCharges) Key(ctx context.Context, token shared.Secret) (appcharge.StoreKey, bool, error) {
	o, ok, err := s.order(ctx, token)
	if err != nil || !ok {
		return appcharge.StoreKey{}, false, err
	}
	s.l.mu.Lock()
	defer s.l.mu.Unlock()
	row := s.l.accounts[o.tenant]
	if row == nil || row.rec.State != charge.AccountApproved || o.closed || o.owed <= 0 {
		return appcharge.StoreKey{}, false, nil
	}
	return appcharge.StoreKey{
		Ciphertext: bytes.Clone(row.secrets.KeyCiphertext), KeyID: row.secrets.KeyID,
		ProviderAccount: row.rec.ProviderAccount, Account: row.rec.ID,
	}, true, nil
}

func (s storeCharges) OrderByToken(ctx context.Context, token shared.Secret) (shared.OrderID, bool, error) {
	o, ok, err := s.order(ctx, token)
	return o.id, ok, err
}

func (s storeCharges) Charges(ctx context.Context, token shared.Secret) ([]appcharge.StoreCharge, error) {
	o, ok, err := s.order(ctx, token)
	if err != nil || !ok {
		return nil, err
	}
	s.l.mu.Lock()
	defer s.l.mu.Unlock()
	var recs []charge.Record
	for _, r := range s.l.charges {
		if r.Tenant == o.tenant && r.Order == o.id && (r.State == charge.StateOpen || r.State == charge.StatePaid) {
			recs = append(recs, r)
		}
	}
	slices.SortFunc(recs, func(a, b charge.Record) int {
		return cmp.Or(b.CreatedAt.Compare(a.CreatedAt), bytes.Compare(b.ID[:], a.ID[:]))
	})
	out := make([]appcharge.StoreCharge, 0, len(recs))
	for _, r := range recs {
		sc := appcharge.StoreCharge{ID: r.ID, Kind: r.Kind, Amount: r.Amount, Origin: r.Origin, State: r.State, ExpiresAt: r.ExpiresAt}
		for i := len(r.Attempts) - 1; i >= 0; i-- {
			if a := r.Attempts[i]; a.State != charge.AttemptCancelled {
				p := s.l.pix[a.ID]
				sc.Attempts = append(sc.Attempts, appcharge.StoreAttempt{
					ID: a.ID, ProviderPayment: a.Provider.Payment, Method: a.Method, Installments: a.Installments, CardCost: a.Price.CardCost,
					PixExpiresAt: a.Provider.PixExpiry, PixPayload: p.payload, PixImage: p.image, InvoiceURL: a.Provider.InvoiceURL, State: a.State,
				})
			}
		}
		out = append(out, sc)
	}
	return out, nil
}

func (s storeCharges) OpenCharge(ctx context.Context, token shared.Secret, id shared.ChargeID, kind order.PaymentKind, amount shared.Money) (bool, error) {
	o, ok, err := s.order(ctx, token)
	if err != nil || !ok {
		return false, err
	}
	s.l.mu.Lock()
	defer s.l.mu.Unlock()
	// Since 0041 the store function first checks that the store still has an
	// approved account (ADR 0047).
	if !s.l.approved(o.tenant) || !kind.Valid() || amount.Cents() < 1 || o.closed || amount.Cents() > o.owed {
		return false, nil
	}
	for _, r := range s.l.charges {
		if r.Tenant == o.tenant && r.Order == o.id && r.Origin == charge.OriginStorePage && r.State == charge.StateOpen && r.Kind == kind {
			return false, nil
		}
	}
	rec := charge.Record{
		Tenant: o.tenant, ID: id, Order: o.id, Kind: kind, Amount: amount, Origin: charge.OriginStorePage, State: charge.StateOpen,
		CreatedAt: s.l.now(), Version: 1,
	}
	s.l.charges[id] = rec
	sharedfake.OnRollback(ctx, func() {
		s.l.mu.Lock()
		defer s.l.mu.Unlock()
		delete(s.l.charges, id)
	})
	return true, nil
}

func (s storeCharges) AddAttempt(ctx context.Context, token shared.Secret, a appcharge.NewAttempt) (bool, error) {
	o, ok, err := s.order(ctx, token)
	if err != nil || !ok {
		return false, err
	}
	s.l.mu.Lock()
	defer s.l.mu.Unlock()
	rec, ok := s.l.charges[a.Charge]
	// As store_add_charge_attempt: an open, unexpired Cobrança of the order
	// that asks no more than the order still owes, priced at the store's own
	// fee rate (0042): the default, as tenants.fee_basis_points starts,
	// unless SetFeeRate said otherwise.
	if !ok || !s.l.approved(o.tenant) || rec.Tenant != o.tenant || rec.Order != o.id || rec.State != charge.StateOpen || o.closed ||
		(!rec.ExpiresAt.IsZero() && !s.l.now().Before(rec.ExpiresAt)) || rec.Amount.Cents() > o.owed ||
		a.Price.FeeRate != s.l.feeRate(o.tenant) {
		return false, nil
	}
	next := rec
	next.Attempts = append(slices.Clone(rec.Attempts), charge.AttemptRecord{
		ID: a.ID, Method: a.Method, Installments: a.Installments, Price: a.Price, Provider: a.Refs, State: charge.AttemptPending,
		Refunded: zeroOf(rec.Amount), FeeRefunded: zeroOf(rec.Amount), CreatedAt: s.l.now(),
	})
	if _, err := charge.Restore(next); err != nil || s.l.providerTaken(next) {
		return false, fmt.Errorf("add attempt: %w", shared.ErrInvalid)
	}
	s.l.charges[a.Charge] = next
	s.l.pix[a.ID] = pixRow{payload: a.PixPayload, image: a.PixImage}
	sharedfake.OnRollback(ctx, func() {
		s.l.mu.Lock()
		defer s.l.mu.Unlock()
		s.l.charges[a.Charge] = rec
		delete(s.l.pix, a.ID)
	})
	return true, nil
}

func zeroOf(m shared.Money) shared.Money {
	z, _ := shared.ZeroMoney(m.Currency())
	return z
}

type inbox struct{ l *Ledger }

func (i inbox) Pending(ctx context.Context, tenant shared.TenantID, now time.Time, limit int) ([]appcharge.InboxEvent, error) {
	if err := i.l.begin(ctx); err != nil {
		return nil, err
	}
	if err := staffScope(ctx, tenant); err != nil {
		return nil, err
	}
	i.l.mu.Lock()
	defer i.l.mu.Unlock()
	var out []appcharge.InboxEvent
	for _, e := range i.l.events {
		if e.tenant == tenant && e.processed.IsZero() && e.failed.IsZero() && !e.next.After(now) {
			ev := e.InboxEvent
			ev.Body = bytes.Clone(ev.Body)
			out = append(out, ev)
		}
	}
	slices.SortFunc(out, func(a, b appcharge.InboxEvent) int {
		return cmp.Or(a.ReceivedAt.Compare(b.ReceivedAt), bytes.Compare(a.ID[:], b.ID[:]))
	})
	if limit > 0 && len(out) > limit {
		out = out[:limit]
	}
	return out, nil
}

func (i inbox) row(tenant shared.TenantID, id shared.ID) (*eventRow, error) {
	e := i.l.events[id]
	if e == nil || e.tenant != tenant || !e.processed.IsZero() || !e.failed.IsZero() {
		return nil, fmt.Errorf("open charge event %s: %w", id, shared.ErrNotFound)
	}
	return e, nil
}

func (i inbox) Processed(ctx context.Context, tenant shared.TenantID, id shared.ID, at time.Time) error {
	return i.change(ctx, tenant, id, func(e *eventRow) {
		e.processed, e.Body, e.Attempts, e.lastError = at, nil, e.Attempts+1, ""
	})
}

func (i inbox) Failed(ctx context.Context, tenant shared.TenantID, id shared.ID, reason string, next time.Time) error {
	return i.change(ctx, tenant, id, func(e *eventRow) {
		e.Attempts++
		e.lastError = truncate(reason, 500)
		e.next = next
	})
}

func (i inbox) Postpone(ctx context.Context, tenant shared.TenantID, id shared.ID, next time.Time) error {
	return i.change(ctx, tenant, id, func(e *eventRow) { e.next = next })
}

func (i inbox) GaveUp(ctx context.Context, tenant shared.TenantID, id shared.ID, reason string, at time.Time) error {
	return i.change(ctx, tenant, id, func(e *eventRow) {
		e.Attempts++
		e.lastError = truncate(reason, 500)
		e.failed, e.Body = at, nil
	})
}

// change applies fn to an open event of the store, undone on rollback. A
// closed event (processed or given up on) is not found, as it is no longer
// the worker's to change.
func (i inbox) change(ctx context.Context, tenant shared.TenantID, id shared.ID, fn func(*eventRow)) error {
	if err := i.l.begin(ctx); err != nil {
		return err
	}
	if err := staffScope(ctx, tenant); err != nil {
		return err
	}
	i.l.mu.Lock()
	defer i.l.mu.Unlock()
	e, err := i.row(tenant, id)
	if err != nil {
		return err
	}
	old := *e
	fn(e)
	sharedfake.OnRollback(ctx, func() {
		i.l.mu.Lock()
		defer i.l.mu.Unlock()
		*e = old
	})
	return nil
}

// EventState returns what the inbox keeps of an event: its tries, whether
// it was processed or given up on, its retry time and whether its body is
// still there.
func (l *Ledger) EventState(id shared.ID) (attempts int, processed, failed bool, next time.Time, hasBody bool) {
	l.mu.Lock()
	defer l.mu.Unlock()
	e := l.events[id]
	if e == nil {
		return 0, false, false, time.Time{}, false
	}
	return e.Attempts, !e.processed.IsZero(), !e.failed.IsZero(), e.next, len(e.Body) > 0
}

// LastError returns the reason the last failed try of an event gave.
func (l *Ledger) LastError(id shared.ID) string {
	l.mu.Lock()
	defer l.mu.Unlock()
	if e := l.events[id]; e != nil {
		return e.lastError
	}
	return ""
}

func truncate(s string, n int) string {
	if r := []rune(s); len(r) > n {
		return strings.TrimSpace(string(r[:n]))
	}
	return s
}

type reports struct{ l *Ledger }

func (r reports) MonthFees(ctx context.Context, tenant shared.TenantID, since time.Time, zone *time.Location) ([]appcharge.MonthFee, error) {
	if err := r.l.begin(ctx); err != nil {
		return nil, err
	}
	if err := staffScope(ctx, tenant); err != nil {
		return nil, err
	}
	r.l.mu.Lock()
	defer r.l.mu.Unlock()
	type sums struct{ n, received, fee, back int64 }
	months := map[time.Time]*sums{}
	for _, rec := range r.l.charges {
		if rec.Tenant != tenant {
			continue
		}
		for _, a := range rec.Attempts {
			if !moneyMoved(a.State) {
				continue
			}
			at := a.CreatedAt.In(zone)
			first := time.Date(at.Year(), at.Month(), 1, 0, 0, 0, 0, zone)
			if first.Before(since.In(zone)) {
				continue
			}
			s := months[first]
			if s == nil {
				s = &sums{}
				months[first] = s
			}
			s.n++
			s.received += a.Price.Total.Cents() - a.Price.Fee.Cents()
			s.fee += a.Price.Fee.Cents()
			s.back += a.FeeRefunded.Cents()
		}
	}
	keys := make([]time.Time, 0, len(months))
	for k := range months {
		keys = append(keys, k)
	}
	slices.SortFunc(keys, func(a, b time.Time) int { return b.Compare(a) })
	out := make([]appcharge.MonthFee, 0, len(keys))
	for _, k := range keys {
		s := months[k]
		day, _ := shared.NewCivilDate(k.Year(), k.Month(), 1)
		out = append(out, appcharge.MonthFee{
			Month: day, Payments: int(s.n), Received: cents(s.received), Fee: cents(s.fee), FeeReturned: cents(s.back),
		})
	}
	return out, nil
}

// moneyMoved reports whether an attempt in state s counts as a payment in
// the monthly report: the provider accepted the client's money.
func moneyMoved(s charge.AttemptState) bool {
	switch s {
	case charge.AttemptConfirmed, charge.AttemptReceived, charge.AttemptPartiallyRefunded, charge.AttemptRefunded,
		charge.AttemptContested, charge.AttemptToRefund:
		return true
	}
	return false
}

func cents(n int64) shared.Money {
	m, _ := shared.NewMoney(n, appcharge.Currency)
	return m
}
