package fake

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"time"

	appbilling "github.com/bergsantana/encomendo/backend/internal/app/billing"
	appshared "github.com/bergsantana/encomendo/backend/internal/app/shared"
	sharedfake "github.com/bergsantana/encomendo/backend/internal/app/shared/fake"
	"github.com/bergsantana/encomendo/backend/internal/domain/billing"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

var (
	errScope      = errors.New("fake billing: the billing tables need a staff or system scope of the store the call names")
	errSystemOnly = errors.New("fake billing: only the system scope may write this")
	errRefused    = errors.New("fake billing: refused for a staff scope, as 0045 refuses it")
)

type subRow struct {
	rec  billing.SubscriptionRecord
	next time.Time
}

type noticeKey struct {
	tenant shared.TenantID
	kind   appbilling.NoticeKind
	day    shared.CivilDate
}

type eventRow struct {
	tenant shared.TenantID
	appbilling.InboxEvent
	processed, failed, next time.Time
	lastError               string
}

// Store is the in-memory rows of the billing context: the catalogue, the
// subscriptions, invoices, payments, notices and the webhook inbox. Like
// adapter/postgres it refuses calls outside a fake transaction, lets only a
// staff or system scope of the store named reach its rows, checks
// versions, keeps 0045's unique keys, refuses what a staff scope may not
// write (system-only updates, the Asaas subscription id, inserts other
// than 0045's policies allow, a later next action), and undoes a failed
// transaction's writes. The rest of subscriptions_staff_guard is the
// domain's to keep: the fake does not repeat it.
type Store struct {
	mu       sync.Mutex
	cat      *billing.Catalogue
	created  map[shared.TenantID]time.Time
	subs     map[shared.TenantID]subRow
	invoices map[shared.ID]billing.InvoiceRecord
	payments map[shared.ID]billing.PaymentRecord
	notices  map[noticeKey]shared.ID
	events   map[shared.ID]*eventRow
}

var (
	_ appbilling.Repository = (*Store)(nil)
	_ appbilling.Inbox      = (*Store)(nil)
)

// NewStore returns an empty store over the catalogue cat.
func NewStore(cat *billing.Catalogue) *Store {
	return &Store{
		cat: cat, created: map[shared.TenantID]time.Time{}, subs: map[shared.TenantID]subRow{},
		invoices: map[shared.ID]billing.InvoiceRecord{}, payments: map[shared.ID]billing.PaymentRecord{},
		notices: map[noticeKey]shared.ID{}, events: map[shared.ID]*eventRow{},
	}
}

// AddStore records when a store was made, as tenants.created_at.
func (s *Store) AddStore(tenant shared.TenantID, createdAt time.Time) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.created[tenant] = createdAt
}

// Seed stores a subscription, its next action and invoices as they are,
// outside any transaction or scope: test setup.
func (s *Store) Seed(sub *billing.Subscription, next time.Time, invoices ...*billing.Invoice) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.subs[sub.TenantID()] = subRow{rec: subRecord(sub), next: next}
	for _, inv := range invoices {
		s.invoices[inv.ID()] = invoiceRecord(inv)
	}
}

// SeedPayment stores a payment as it is: test setup.
func (s *Store) SeedPayment(p *billing.Payment) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.payments[p.ID()] = paymentRecord(p)
}

// Deliver puts a webhook event in the store's inbox, as
// asaas_billing_event would, and reports false for an Asaas event id the
// store already has.
func (s *Store) Deliver(tenant shared.TenantID, id shared.ID, asaasID, eventType string, body []byte, at time.Time) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, e := range s.events {
		if e.tenant == tenant && e.AsaasID == asaasID {
			return false
		}
	}
	s.events[id] = &eventRow{tenant: tenant, InboxEvent: appbilling.InboxEvent{
		ID: id, AsaasID: asaasID, Type: eventType, Body: slices.Clone(body), ReceivedAt: at,
	}}
	return true
}

// SubscriptionOf returns the store's stored subscription and next action.
func (s *Store) SubscriptionOf(tenant shared.TenantID) (billing.SubscriptionRecord, time.Time, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	row, ok := s.subs[tenant]
	return row.rec, row.next, ok
}

// InvoicesOf returns the store's stored invoices, oldest issued first.
func (s *Store) InvoicesOf(tenant shared.TenantID) []billing.InvoiceRecord {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []billing.InvoiceRecord
	for _, r := range s.invoices {
		if r.Tenant == tenant {
			out = append(out, r)
		}
	}
	slices.SortFunc(out, func(a, b billing.InvoiceRecord) int {
		return cmp.Or(a.IssuedAt.Compare(b.IssuedAt), strings.Compare(a.ID.String(), b.ID.String()))
	})
	return out
}

// PaymentsOf returns the store's stored payments, oldest first.
func (s *Store) PaymentsOf(tenant shared.TenantID) []billing.PaymentRecord {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []billing.PaymentRecord
	for _, r := range s.payments {
		if r.Tenant == tenant {
			out = append(out, r)
		}
	}
	slices.SortFunc(out, comparePayments)
	return out
}

// EventOf returns a stored inbox event's state: closed (processed or given
// up), its attempts and its last error.
func (s *Store) EventOf(id shared.ID) (closed bool, attempts int, lastError string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	e := s.events[id]
	if e == nil {
		return false, 0, ""
	}
	return !e.processed.IsZero() || !e.failed.IsZero(), e.Attempts, e.lastError
}

func comparePayments(a, b billing.PaymentRecord) int {
	return cmp.Or(a.CreatedAt.Compare(b.CreatedAt), strings.Compare(a.ID.String(), b.ID.String()))
}

// scope checks the call: a fake transaction, a staff or system scope of
// tenant. It returns the scope.
func scope(ctx context.Context, tenant shared.TenantID) (appshared.Scope, error) {
	if !sharedfake.InTx(ctx) {
		return appshared.Scope{}, appshared.ErrNoTransaction
	}
	sc := appshared.ScopeFrom(ctx)
	if sc.Store || tenant.IsZero() || sc.TenantID != tenant || (sc.UserID.IsZero() && !sc.System) {
		return appshared.Scope{}, errScope
	}
	return sc, nil
}

func systemOnly(ctx context.Context, tenant shared.TenantID) error {
	sc, err := scope(ctx, tenant)
	if err != nil {
		return err
	}
	if !sc.System {
		return errSystemOnly
	}
	return nil
}

// Catalogue implements appbilling.Repository.
func (s *Store) Catalogue(ctx context.Context) (*billing.Catalogue, error) {
	if !sharedfake.InTx(ctx) {
		return nil, appshared.ErrNoTransaction
	}
	return s.cat, nil
}

// Subscription implements appbilling.Repository.
func (s *Store) Subscription(ctx context.Context, tenant shared.TenantID) (*billing.Subscription, error) {
	if _, err := scope(ctx, tenant); err != nil {
		return nil, err
	}
	s.mu.Lock()
	row, ok := s.subs[tenant]
	s.mu.Unlock()
	if !ok {
		return nil, appbilling.ErrSubscriptionNotFound
	}
	return billing.RestoreSubscription(row.rec)
}

// CreateSubscription implements appbilling.Repository.
func (s *Store) CreateSubscription(ctx context.Context, sub *billing.Subscription, next time.Time) error {
	sc, err := scope(ctx, sub.TenantID())
	if err != nil {
		return err
	}
	rec := subRecord(sub)
	if !sc.System && !isNew(s.cat, rec, next) {
		return errRefused
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.subs[rec.Tenant]; ok {
		return fmt.Errorf("the store has a subscription: %w", shared.ErrConflict)
	}
	if err := s.uniqueSubscription(rec); err != nil {
		return err
	}
	sharedfake.KeepOnRollback(ctx, &s.mu, s.subs, rec.Tenant)
	s.subs[rec.Tenant] = subRow{rec: rec, next: next}
	return nil
}

// uniqueSubscription keeps Asaas's customer and subscription ids unique
// across stores. Call it with mu held.
func (s *Store) uniqueSubscription(rec billing.SubscriptionRecord) error {
	for t, o := range s.subs {
		if t == rec.Tenant {
			continue
		}
		if (rec.AsaasCustomer != "" && o.rec.AsaasCustomer == rec.AsaasCustomer) ||
			(rec.AsaasSubscription != "" && o.rec.AsaasSubscription == rec.AsaasSubscription) {
			return fmt.Errorf("another store has Asaas's id: %w", shared.ErrConflict)
		}
	}
	return nil
}

// isNew reports whether rec is the row billing.New makes (0045's
// staff_insert_new).
func isNew(cat *billing.Catalogue, rec billing.SubscriptionRecord, next time.Time) bool {
	return rec.State == billing.StateTrialing && rec.TrialEndsOn.IsZero() && rec.Plan.Key == cat.TrialPlan().Ref.Key &&
		rec.Plan.Cycle == cat.TrialPlan().Ref.Cycle && next.IsZero() && rec.Details.IsZero() && rec.Terms.IsZero() &&
		rec.AsaasCustomer == "" && rec.AsaasSubscription == ""
}

// staffNext is the next action a staff write leaves: only earlier, and
// never from none (subscriptions_staff_guard).
func staffNext(sc appshared.Scope, old, next time.Time) time.Time {
	if sc.System {
		return next
	}
	if old.IsZero() || next.IsZero() || next.After(old) {
		return old
	}
	return next
}

// SaveSubscription implements appbilling.Repository.
func (s *Store) SaveSubscription(ctx context.Context, sub *billing.Subscription, next time.Time) error {
	sc, err := scope(ctx, sub.TenantID())
	if err != nil {
		return err
	}
	rec := subRecord(sub)
	s.mu.Lock()
	defer s.mu.Unlock()
	row, ok := s.subs[rec.Tenant]
	if !ok || row.rec.ID != rec.ID || row.rec.Version != rec.Version {
		return fmt.Errorf("save subscription %s: %w", rec.ID, shared.ErrVersionConflict)
	}
	if !sc.System && (rec.AsaasSubscription != row.rec.AsaasSubscription ||
		(row.rec.AsaasCustomer != "" && rec.AsaasCustomer != row.rec.AsaasCustomer)) {
		return errRefused
	}
	if err := s.uniqueSubscription(rec); err != nil {
		return err
	}
	sharedfake.KeepOnRollback(ctx, &s.mu, s.subs, rec.Tenant)
	rec.Version++
	s.subs[rec.Tenant] = subRow{rec: rec, next: staffNext(sc, row.next, next)}
	return nil
}

// ScheduleNext implements appbilling.Repository.
func (s *Store) ScheduleNext(ctx context.Context, tenant shared.TenantID, next time.Time) error {
	sc, err := scope(ctx, tenant)
	if err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	row, ok := s.subs[tenant]
	if !ok {
		return appbilling.ErrSubscriptionNotFound
	}
	sharedfake.KeepOnRollback(ctx, &s.mu, s.subs, tenant)
	row.next = staffNext(sc, row.next, next)
	s.subs[tenant] = row
	return nil
}

// Ledger implements appbilling.Repository.
func (s *Store) Ledger(ctx context.Context, sub *billing.Subscription) ([]*billing.Invoice, error) {
	if _, err := scope(ctx, sub.TenantID()); err != nil {
		return nil, err
	}
	s.mu.Lock()
	var recs []billing.InvoiceRecord
	for _, r := range s.invoices {
		if r.Tenant != sub.TenantID() || r.Subscription != sub.ID() {
			continue
		}
		paidOfPeriod := r.State == billing.InvoiceStatePaid && (sub.PeriodStart().IsZero() || r.PeriodEnd.After(sub.PeriodStart()))
		if r.State == billing.InvoiceStateOpen || paidOfPeriod {
			recs = append(recs, r)
		}
	}
	s.mu.Unlock()
	slices.SortFunc(recs, func(a, b billing.InvoiceRecord) int {
		return cmp.Or(a.IssuedAt.Compare(b.IssuedAt), strings.Compare(a.ID.String(), b.ID.String()))
	})
	return restoreInvoices(recs)
}

func restoreInvoices(recs []billing.InvoiceRecord) ([]*billing.Invoice, error) {
	out := make([]*billing.Invoice, 0, len(recs))
	for _, r := range recs {
		inv, err := billing.RestoreInvoice(r)
		if err != nil {
			return nil, err
		}
		out = append(out, inv)
	}
	return out, nil
}

// Invoice implements appbilling.Repository.
func (s *Store) Invoice(ctx context.Context, tenant shared.TenantID, id shared.ID) (*billing.Invoice, error) {
	if _, err := scope(ctx, tenant); err != nil {
		return nil, err
	}
	s.mu.Lock()
	r, ok := s.invoices[id]
	s.mu.Unlock()
	if !ok || r.Tenant != tenant {
		return nil, appbilling.ErrInvoiceNotFound
	}
	return billing.RestoreInvoice(r)
}

// InsertInvoice implements appbilling.Repository.
func (s *Store) InsertInvoice(ctx context.Context, inv *billing.Invoice) error {
	sc, err := scope(ctx, inv.TenantID())
	if err != nil {
		return err
	}
	rec := invoiceRecord(inv)
	s.mu.Lock()
	defer s.mu.Unlock()
	if !sc.System && !s.staffMayIssue(rec) {
		return errRefused
	}
	if _, ok := s.invoices[rec.ID]; ok {
		return fmt.Errorf("invoice %s exists: %w", rec.ID, shared.ErrConflict)
	}
	for _, o := range s.invoices {
		samePeriod := o.Kind == rec.Kind && o.PeriodStart == rec.PeriodStart
		twoReactivations := o.Kind == billing.InvoiceReactivation && rec.Kind == billing.InvoiceReactivation &&
			o.State == billing.InvoiceStateOpen && rec.State == billing.InvoiceStateOpen
		if o.Subscription == rec.Subscription && o.State != billing.InvoiceStateVoid && rec.State != billing.InvoiceStateVoid &&
			(samePeriod || twoReactivations) {
			return fmt.Errorf("the subscription has a %s invoice for %s: %w", rec.Kind, rec.PeriodStart, shared.ErrConflict)
		}
	}
	sharedfake.KeepOnRollback(ctx, &s.mu, s.invoices, rec.ID)
	s.invoices[rec.ID] = rec
	return nil
}

// staffMayIssue is 0045's staff_insert_open. Call it with mu held.
func (s *Store) staffMayIssue(rec billing.InvoiceRecord) bool {
	row, ok := s.subs[rec.Tenant]
	if !ok || row.rec.ID != rec.Subscription || rec.State != billing.InvoiceStateOpen {
		return false
	}
	switch rec.Kind {
	case billing.InvoiceProration:
		return row.rec.State == billing.StateActive
	case billing.InvoiceReactivation:
		cur, err := s.cat.Current(rec.Plan.Key, rec.Plan.Cycle)
		return row.rec.State == billing.StateCancelled && err == nil && cur.Ref == rec.Plan && cur.Price == rec.Amount
	}
	return false
}

// SaveInvoice implements appbilling.Repository.
func (s *Store) SaveInvoice(ctx context.Context, inv *billing.Invoice) error {
	if err := systemOnly(ctx, inv.TenantID()); err != nil {
		return err
	}
	rec := invoiceRecord(inv)
	s.mu.Lock()
	defer s.mu.Unlock()
	old, ok := s.invoices[rec.ID]
	if !ok || old.Tenant != rec.Tenant || old.Version != rec.Version {
		return fmt.Errorf("save invoice %s: %w", rec.ID, shared.ErrVersionConflict)
	}
	sharedfake.KeepOnRollback(ctx, &s.mu, s.invoices, rec.ID)
	rec.Version++
	s.invoices[rec.ID] = rec
	return nil
}

// cursorPrefix marks the fake's cursors.
const cursorPrefix = "fake."

// Invoices implements appbilling.Repository.
func (s *Store) Invoices(ctx context.Context, tenant shared.TenantID, cursor string, limit int) ([]*billing.Invoice, string, error) {
	if _, err := scope(ctx, tenant); err != nil {
		return nil, "", err
	}
	s.mu.Lock()
	var recs []billing.InvoiceRecord
	for _, r := range s.invoices {
		if r.Tenant == tenant {
			recs = append(recs, r)
		}
	}
	s.mu.Unlock()
	slices.SortFunc(recs, func(a, b billing.InvoiceRecord) int {
		return cmp.Or(b.IssuedAt.Compare(a.IssuedAt), strings.Compare(b.ID.String(), a.ID.String()))
	})
	start := 0
	if cursor != "" {
		i := slices.IndexFunc(recs, func(r billing.InvoiceRecord) bool { return cursorPrefix+r.ID.String() == cursor })
		if i < 0 {
			return nil, "", shared.NewValidationError(shared.FieldError{Field: "cursor", Message: "Cursor inválido."})
		}
		start = i + 1
	}
	recs = recs[start:]
	next := ""
	if limit > 0 && len(recs) > limit {
		recs = recs[:limit]
		next = cursorPrefix + recs[limit-1].ID.String()
	}
	out, err := restoreInvoices(recs)
	return out, next, err
}

// Payment implements appbilling.Repository.
func (s *Store) Payment(ctx context.Context, tenant shared.TenantID, id shared.ID) (*billing.Payment, error) {
	if _, err := scope(ctx, tenant); err != nil {
		return nil, err
	}
	s.mu.Lock()
	r, ok := s.payments[id]
	s.mu.Unlock()
	if !ok || r.Tenant != tenant {
		return nil, appbilling.ErrPaymentNotFound
	}
	return billing.RestorePayment(r)
}

// PaymentByAsaas implements appbilling.Repository.
func (s *Store) PaymentByAsaas(ctx context.Context, tenant shared.TenantID, asaasID string) (*billing.Payment, error) {
	if _, err := scope(ctx, tenant); err != nil {
		return nil, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, r := range s.payments {
		if r.Tenant == tenant && asaasID != "" && (r.Asaas.PaymentID == asaasID || r.Asaas.InstallmentID == asaasID) {
			return billing.RestorePayment(r)
		}
	}
	return nil, appbilling.ErrPaymentNotFound
}

// InvoicePayments implements appbilling.Repository.
func (s *Store) InvoicePayments(ctx context.Context, tenant shared.TenantID, invoice shared.ID) ([]*billing.Payment, error) {
	return s.listPayments(ctx, tenant, func(r billing.PaymentRecord) bool { return r.Invoice == invoice }, 0)
}

func (s *Store) listPayments(ctx context.Context, tenant shared.TenantID, keep func(billing.PaymentRecord) bool, limit int) ([]*billing.Payment, error) {
	if _, err := scope(ctx, tenant); err != nil {
		return nil, err
	}
	s.mu.Lock()
	var recs []billing.PaymentRecord
	for _, r := range s.payments {
		if r.Tenant == tenant && keep(r) {
			recs = append(recs, r)
		}
	}
	s.mu.Unlock()
	slices.SortFunc(recs, comparePayments)
	if limit > 0 && len(recs) > limit {
		recs = recs[:limit]
	}
	out := make([]*billing.Payment, 0, len(recs))
	for _, r := range recs {
		p, err := billing.RestorePayment(r)
		if err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, nil
}

// InsertPayment implements appbilling.Repository.
func (s *Store) InsertPayment(ctx context.Context, p *billing.Payment) error {
	sc, err := scope(ctx, p.TenantID())
	if err != nil {
		return err
	}
	rec := paymentRecord(p)
	s.mu.Lock()
	defer s.mu.Unlock()
	if !sc.System && !s.staffMayPay(rec) {
		return errRefused
	}
	if _, ok := s.payments[rec.ID]; ok {
		return fmt.Errorf("payment %s exists: %w", rec.ID, shared.ErrConflict)
	}
	if err := s.uniqueAsaas(rec); err != nil {
		return err
	}
	sharedfake.KeepOnRollback(ctx, &s.mu, s.payments, rec.ID)
	s.payments[rec.ID] = rec
	return nil
}

// staffMayPay is 0045's staff_insert_creating. Call it with mu held.
func (s *Store) staffMayPay(rec billing.PaymentRecord) bool {
	inv, ok := s.invoices[rec.Invoice]
	return ok && inv.Tenant == rec.Tenant && rec.State == billing.PaymentCreating && rec.Asaas == (billing.AsaasRef{}) &&
		(rec.Source == billing.PaymentOneOff || (rec.Source == billing.PaymentInstallments && inv.Plan.Cycle == billing.CycleYearly)) &&
		inv.State == billing.InvoiceStateOpen && inv.Amount == rec.Amount
}

// uniqueAsaas keeps Asaas's ids unique. Call it with mu held.
func (s *Store) uniqueAsaas(rec billing.PaymentRecord) error {
	for _, o := range s.payments {
		if o.ID == rec.ID {
			continue
		}
		if (rec.Asaas.PaymentID != "" && o.Asaas.PaymentID == rec.Asaas.PaymentID) ||
			(rec.Asaas.InstallmentID != "" && o.Asaas.InstallmentID == rec.Asaas.InstallmentID) {
			return fmt.Errorf("another payment has Asaas's id: %w", shared.ErrConflict)
		}
	}
	return nil
}

// SavePayment implements appbilling.Repository.
func (s *Store) SavePayment(ctx context.Context, p *billing.Payment) error {
	if err := systemOnly(ctx, p.TenantID()); err != nil {
		return err
	}
	rec := paymentRecord(p)
	s.mu.Lock()
	defer s.mu.Unlock()
	old, ok := s.payments[rec.ID]
	if !ok || old.Tenant != rec.Tenant || old.Version != rec.Version {
		return fmt.Errorf("save payment %s: %w", rec.ID, shared.ErrVersionConflict)
	}
	if err := s.uniqueAsaas(rec); err != nil {
		return err
	}
	sharedfake.KeepOnRollback(ctx, &s.mu, s.payments, rec.ID)
	rec.Version++
	s.payments[rec.ID] = rec
	return nil
}

// Unsettled implements appbilling.Repository.
func (s *Store) Unsettled(ctx context.Context, tenant shared.TenantID, before time.Time, limit int) ([]*billing.Payment, error) {
	return s.listPayments(ctx, tenant, func(r billing.PaymentRecord) bool {
		return (r.State == billing.PaymentCreating || r.State == billing.PaymentPending || r.State == billing.PaymentRefundDue) &&
			r.CreatedAt.Before(before)
	}, limit)
}

// StoreCreatedAt implements appbilling.Repository.
func (s *Store) StoreCreatedAt(ctx context.Context, tenant shared.TenantID) (time.Time, error) {
	if _, err := scope(ctx, tenant); err != nil {
		return time.Time{}, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	at, ok := s.created[tenant]
	if !ok {
		return time.Time{}, fmt.Errorf("store %s: %w", tenant, shared.ErrNotFound)
	}
	return at, nil
}

// RecordNotice implements appbilling.Repository.
func (s *Store) RecordNotice(ctx context.Context, tenant shared.TenantID, id shared.ID, kind appbilling.NoticeKind, day shared.CivilDate) (bool, error) {
	if err := systemOnly(ctx, tenant); err != nil {
		return false, err
	}
	k := noticeKey{tenant: tenant, kind: kind, day: day}
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.notices[k]; ok {
		return false, nil
	}
	sharedfake.KeepOnRollback(ctx, &s.mu, s.notices, k)
	s.notices[k] = id
	return true, nil
}

// NoticeSent implements appbilling.Repository.
func (s *Store) NoticeSent(ctx context.Context, tenant shared.TenantID, kind appbilling.NoticeKind, day shared.CivilDate) (bool, error) {
	if err := systemOnly(ctx, tenant); err != nil {
		return false, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	_, ok := s.notices[noticeKey{tenant: tenant, kind: kind, day: day}]
	return ok, nil
}

// Pending implements appbilling.Inbox.
func (s *Store) Pending(ctx context.Context, tenant shared.TenantID, now time.Time, limit int) ([]appbilling.InboxEvent, error) {
	if err := systemOnly(ctx, tenant); err != nil {
		return nil, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []appbilling.InboxEvent
	for _, e := range s.events {
		if e.tenant == tenant && e.processed.IsZero() && e.failed.IsZero() && (e.next.IsZero() || !e.next.After(now)) {
			ev := e.InboxEvent
			ev.Body = slices.Clone(ev.Body)
			out = append(out, ev)
		}
	}
	slices.SortFunc(out, func(a, b appbilling.InboxEvent) int {
		return cmp.Or(a.ReceivedAt.Compare(b.ReceivedAt), strings.Compare(a.ID.String(), b.ID.String()))
	})
	if limit > 0 && len(out) > limit {
		out = out[:limit]
	}
	return out, nil
}

// update changes an open event of the store.
func (s *Store) update(ctx context.Context, tenant shared.TenantID, id shared.ID, fn func(e *eventRow)) error {
	if err := systemOnly(ctx, tenant); err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	e := s.events[id]
	if e == nil || e.tenant != tenant || !e.processed.IsZero() || !e.failed.IsZero() {
		return fmt.Errorf("billing event %s: %w", id, shared.ErrNotFound)
	}
	old := *e
	sharedfake.OnRollback(ctx, func() {
		s.mu.Lock()
		defer s.mu.Unlock()
		*e = old
	})
	fn(e)
	return nil
}

// Processed implements appbilling.Inbox.
func (s *Store) Processed(ctx context.Context, tenant shared.TenantID, id shared.ID, at time.Time) error {
	return s.update(ctx, tenant, id, func(e *eventRow) {
		e.processed, e.Body, e.next, e.lastError = at, nil, time.Time{}, ""
		e.Attempts++
	})
}

// Failed implements appbilling.Inbox.
func (s *Store) Failed(ctx context.Context, tenant shared.TenantID, id shared.ID, reason string, next time.Time) error {
	return s.update(ctx, tenant, id, func(e *eventRow) {
		e.Attempts++
		e.lastError, e.next = cut(reason), next
	})
}

// Postpone implements appbilling.Inbox.
func (s *Store) Postpone(ctx context.Context, tenant shared.TenantID, id shared.ID, next time.Time) error {
	return s.update(ctx, tenant, id, func(e *eventRow) { e.next = next })
}

// GaveUp implements appbilling.Inbox.
func (s *Store) GaveUp(ctx context.Context, tenant shared.TenantID, id shared.ID, reason string, at time.Time) error {
	return s.update(ctx, tenant, id, func(e *eventRow) {
		e.Attempts++
		e.failed, e.Body, e.next, e.lastError = at, nil, time.Time{}, cut(reason)
	})
}

func cut(reason string) string {
	if r := []rune(reason); len(r) > 500 {
		return string(r[:500])
	}
	return reason
}
