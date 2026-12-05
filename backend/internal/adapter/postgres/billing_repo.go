package postgres

import (
	"context"
	"errors"
	"fmt"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"github.com/bergsantana/encomendo/backend/internal/adapter/postgres/models"
	appbilling "github.com/bergsantana/encomendo/backend/internal/app/billing"
	"github.com/bergsantana/encomendo/backend/internal/domain/billing"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

var (
	errBillingScope      = errors.New("postgres: the billing tables need a staff or system scope of the store the call names")
	errBillingSystemOnly = errors.New("postgres: only the system scope writes this billing row (0045)")
)

// billingScope returns the transaction when its scope is a staff or system
// scope of tenant, the only scopes 0045's policies open the billing tables
// to, and whether it is the system's.
func billingScope(ctx context.Context, tenant shared.TenantID) (*gorm.DB, bool, error) {
	db, err := conn(ctx)
	if err != nil {
		return nil, false, err
	}
	s := txScope(ctx)
	if s.Store || tenant.IsZero() || s.TenantID != tenant || (s.UserID.IsZero() && !s.System) {
		return nil, false, errBillingScope
	}
	return db, s.System, nil
}

// billingSystem is billingScope for the writes 0045 gives the system alone.
// RLS would refuse them too, but as zero rows, which would read as a
// version conflict.
func billingSystem(ctx context.Context, tenant shared.TenantID) (*gorm.DB, error) {
	db, system, err := billingScope(ctx, tenant)
	if err != nil {
		return nil, err
	}
	if !system {
		return nil, errBillingSystemOnly
	}
	return db, nil
}

// BillingRepo implements appbilling.Repository on 0045's tables. What a
// staff scope may write is narrowed by the database: the policies, the
// column grants and subscriptions_staff_guard, whose refusals (42501)
// reach the caller as errors.
type BillingRepo struct{}

var _ appbilling.Repository = (*BillingRepo)(nil)

// NewBillingRepo returns the billing repository.
func NewBillingRepo() *BillingRepo { return &BillingRepo{} }

// Catalogue implements appbilling.Repository.
func (*BillingRepo) Catalogue(ctx context.Context) (*billing.Catalogue, error) {
	db, err := conn(ctx)
	if err != nil {
		return nil, err
	}
	var rows []models.BillingPlan
	if err := db.Table("billing_plans").Select(models.BillingPlanColumns).Order("key, cycle, version").Find(&rows).Error; err != nil {
		return nil, wrap("read the plan catalogue", err)
	}
	plans := make([]billing.PlanPrice, len(rows))
	for i, r := range rows {
		if plans[i], err = r.ToDomain(); err != nil {
			return nil, fmt.Errorf("stored plan %s %s: %w", r.Key, r.Cycle, err)
		}
	}
	return billing.NewCatalogue(plans)
}

// Subscription implements appbilling.Repository.
func (*BillingRepo) Subscription(ctx context.Context, tenant shared.TenantID) (*billing.Subscription, error) {
	db, _, err := billingScope(ctx, tenant)
	if err != nil {
		return nil, err
	}
	var rows []models.Subscription
	if err := db.Table("subscriptions").Select(models.SubscriptionColumns).Where("tenant_id = ?", tenant.String()).
		Limit(1).Find(&rows).Error; err != nil {
		return nil, wrap("read the subscription", err)
	}
	if len(rows) == 0 {
		return nil, appbilling.ErrSubscriptionNotFound
	}
	s, err := rows[0].ToDomain()
	if err != nil {
		return nil, fmt.Errorf("stored subscription %s is invalid: %s", rows[0].ID, err.Error())
	}
	return s, nil
}

// CreateSubscription implements appbilling.Repository.
func (*BillingRepo) CreateSubscription(ctx context.Context, s *billing.Subscription, next time.Time) error {
	db, _, err := billingScope(ctx, s.TenantID())
	if err != nil {
		return err
	}
	row := models.SubscriptionFromDomain(s, next)
	return wrap("insert the subscription", db.Create(&row).Error)
}

// SaveSubscription implements appbilling.Repository, with the optimistic
// lock on version. subscriptions_staff_guard keeps a later next action
// from a staff scope.
func (*BillingRepo) SaveSubscription(ctx context.Context, s *billing.Subscription, next time.Time) error {
	db, _, err := billingScope(ctx, s.TenantID())
	if err != nil {
		return err
	}
	res := db.Table("subscriptions").Where("tenant_id = ? AND id = ? AND version = ?", s.TenantID().String(), s.ID().String(), s.Version()).
		Updates(models.SubscriptionUpdate(s, next, s.Version()+1))
	ok, err := affected(res, "update the subscription")
	if err != nil {
		return err
	}
	if !ok {
		return fmt.Errorf("update subscription %s: %w", s.ID(), shared.ErrVersionConflict)
	}
	return nil
}

// ScheduleNext implements appbilling.Repository.
func (*BillingRepo) ScheduleNext(ctx context.Context, tenant shared.TenantID, next time.Time) error {
	db, _, err := billingScope(ctx, tenant)
	if err != nil {
		return err
	}
	var at any
	if !next.IsZero() {
		at = next.UTC()
	}
	res := db.Table("subscriptions").Where("tenant_id = ?", tenant.String()).
		Updates(map[string]any{"next_action_at": at, "updated_at": gorm.Expr("now()")})
	ok, err := affected(res, "schedule the next billing step")
	if err != nil {
		return err
	}
	if !ok {
		return appbilling.ErrSubscriptionNotFound
	}
	return nil
}

func loadInvoices(q *gorm.DB) ([]*billing.Invoice, error) {
	var rows []models.BillingInvoice
	if err := q.Select(models.BillingInvoiceColumns).Find(&rows).Error; err != nil {
		return nil, wrap("read the invoices", err)
	}
	out := make([]*billing.Invoice, len(rows))
	for i, r := range rows {
		inv, err := r.ToDomain()
		if err != nil {
			return nil, fmt.Errorf("stored invoice %s is invalid: %s", r.ID, err.Error())
		}
		out[i] = inv
	}
	return out, nil
}

// Ledger implements appbilling.Repository.
func (*BillingRepo) Ledger(ctx context.Context, s *billing.Subscription) ([]*billing.Invoice, error) {
	db, _, err := billingScope(ctx, s.TenantID())
	if err != nil {
		return nil, err
	}
	var since any
	if !s.PeriodStart().IsZero() {
		since = s.PeriodStart().String()
	}
	q := db.Table("billing_invoices").
		Where("tenant_id = ? AND subscription_id = ?", s.TenantID().String(), s.ID().String()).
		Where("state = 'open' OR (state = 'paid' AND (?::date IS NULL OR period_end > ?::date))", since, since).
		Order("issued_at, id")
	return loadInvoices(q)
}

// Invoice implements appbilling.Repository.
func (*BillingRepo) Invoice(ctx context.Context, tenant shared.TenantID, id shared.ID) (*billing.Invoice, error) {
	db, _, err := billingScope(ctx, tenant)
	if err != nil {
		return nil, err
	}
	got, err := loadInvoices(db.Table("billing_invoices").Where("tenant_id = ? AND id = ?", tenant.String(), id.String()))
	if err != nil {
		return nil, err
	}
	if len(got) == 0 {
		return nil, appbilling.ErrInvoiceNotFound
	}
	return got[0], nil
}

// InsertInvoice implements appbilling.Repository.
func (*BillingRepo) InsertInvoice(ctx context.Context, inv *billing.Invoice) error {
	db, _, err := billingScope(ctx, inv.TenantID())
	if err != nil {
		return err
	}
	row := models.BillingInvoiceFromDomain(inv)
	return wrap("insert the invoice", db.Create(&row).Error)
}

// SaveInvoice implements appbilling.Repository.
func (*BillingRepo) SaveInvoice(ctx context.Context, inv *billing.Invoice) error {
	db, err := billingSystem(ctx, inv.TenantID())
	if err != nil {
		return err
	}
	res := db.Table("billing_invoices").Where("tenant_id = ? AND id = ? AND version = ?", inv.TenantID().String(), inv.ID().String(), inv.Version()).
		Updates(models.BillingInvoiceUpdate(inv, inv.Version()+1))
	ok, err := affected(res, "update the invoice")
	if err != nil {
		return err
	}
	if !ok {
		return fmt.Errorf("update invoice %s: %w", inv.ID(), shared.ErrVersionConflict)
	}
	return nil
}

// Invoices implements appbilling.Repository: a keyset page on (issued_at,
// id), newest first.
func (*BillingRepo) Invoices(ctx context.Context, tenant shared.TenantID, cursor string, limit int) ([]*billing.Invoice, string, error) {
	db, _, err := billingScope(ctx, tenant)
	if err != nil {
		return nil, "", err
	}
	after, ok, err := parseCursor(cursor)
	if err != nil {
		return nil, "", err
	}
	q := db.Table("billing_invoices").Where("tenant_id = ?", tenant.String())
	if ok {
		q = q.Where("(issued_at, id) < (?, ?::uuid)", after.time(), after.id)
	}
	q = q.Order("issued_at DESC, id DESC")
	if limit > 0 {
		q = q.Limit(limit + 1)
	}
	got, err := loadInvoices(q)
	if err != nil {
		return nil, "", err
	}
	if limit <= 0 || len(got) <= limit {
		return got, "", nil
	}
	got = got[:limit]
	last := got[limit-1]
	return got, positionOf(last.IssuedAt(), last.ID().String()).cursor(), nil
}

func loadPayments(q *gorm.DB) ([]*billing.Payment, error) {
	var rows []models.BillingPayment
	if err := q.Select(models.BillingPaymentColumns).Find(&rows).Error; err != nil {
		return nil, wrap("read the payments", err)
	}
	out := make([]*billing.Payment, len(rows))
	for i, r := range rows {
		p, err := r.ToDomain()
		if err != nil {
			return nil, fmt.Errorf("stored payment %s is invalid: %s", r.ID, err.Error())
		}
		out[i] = p
	}
	return out, nil
}

func onePayment(q *gorm.DB) (*billing.Payment, error) {
	got, err := loadPayments(q.Limit(1))
	if err != nil {
		return nil, err
	}
	if len(got) == 0 {
		return nil, appbilling.ErrPaymentNotFound
	}
	return got[0], nil
}

// Payment implements appbilling.Repository.
func (*BillingRepo) Payment(ctx context.Context, tenant shared.TenantID, id shared.ID) (*billing.Payment, error) {
	db, _, err := billingScope(ctx, tenant)
	if err != nil {
		return nil, err
	}
	return onePayment(db.Table("billing_payments").Where("tenant_id = ? AND id = ?", tenant.String(), id.String()))
}

// PaymentByAsaas implements appbilling.Repository.
func (*BillingRepo) PaymentByAsaas(ctx context.Context, tenant shared.TenantID, asaasID string) (*billing.Payment, error) {
	db, _, err := billingScope(ctx, tenant)
	if err != nil {
		return nil, err
	}
	if asaasID == "" {
		return nil, appbilling.ErrPaymentNotFound
	}
	return onePayment(db.Table("billing_payments").
		Where("tenant_id = ? AND (asaas_payment_id = ? OR asaas_installment_id = ?)", tenant.String(), asaasID, asaasID))
}

// InvoicePayments implements appbilling.Repository.
func (*BillingRepo) InvoicePayments(ctx context.Context, tenant shared.TenantID, invoice shared.ID) ([]*billing.Payment, error) {
	db, _, err := billingScope(ctx, tenant)
	if err != nil {
		return nil, err
	}
	return loadPayments(db.Table("billing_payments").Where("tenant_id = ? AND invoice_id = ?", tenant.String(), invoice.String()).
		Order("created_at, id"))
}

// InsertPayment implements appbilling.Repository.
func (*BillingRepo) InsertPayment(ctx context.Context, p *billing.Payment) error {
	db, _, err := billingScope(ctx, p.TenantID())
	if err != nil {
		return err
	}
	row := models.BillingPaymentFromDomain(p)
	return wrap("insert the payment", db.Create(&row).Error)
}

// SavePayment implements appbilling.Repository.
func (*BillingRepo) SavePayment(ctx context.Context, p *billing.Payment) error {
	db, err := billingSystem(ctx, p.TenantID())
	if err != nil {
		return err
	}
	res := db.Table("billing_payments").Where("tenant_id = ? AND id = ? AND version = ?", p.TenantID().String(), p.ID().String(), p.Version()).
		Updates(models.BillingPaymentUpdate(p, p.Version()+1))
	ok, err := affected(res, "update the payment")
	if err != nil {
		return err
	}
	if !ok {
		return fmt.Errorf("update payment %s: %w", p.ID(), shared.ErrVersionConflict)
	}
	return nil
}

// unsettledStates are the payments the worker still settles with Asaas.
var unsettledStates = []string{string(billing.PaymentCreating), string(billing.PaymentPending), string(billing.PaymentRefundDue)}

// Unsettled implements appbilling.Repository.
func (*BillingRepo) Unsettled(ctx context.Context, tenant shared.TenantID, before time.Time, limit int) ([]*billing.Payment, error) {
	db, _, err := billingScope(ctx, tenant)
	if err != nil {
		return nil, err
	}
	q := db.Table("billing_payments").Where("tenant_id = ? AND state IN ? AND created_at < ?", tenant.String(), unsettledStates, before.UTC()).
		Order("created_at, id")
	if limit > 0 {
		q = q.Limit(limit)
	}
	return loadPayments(q)
}

// StoreCreatedAt implements appbilling.Repository: the store's own row of
// tenants, which RLS shows to its staff and system scopes.
func (*BillingRepo) StoreCreatedAt(ctx context.Context, tenant shared.TenantID) (time.Time, error) {
	db, _, err := billingScope(ctx, tenant)
	if err != nil {
		return time.Time{}, err
	}
	var rows []time.Time
	if err := db.Table("tenants").Where("id = ?", tenant.String()).Limit(1).Pluck("created_at", &rows).Error; err != nil {
		return time.Time{}, wrap("read when the store was made", err)
	}
	if len(rows) == 0 {
		return time.Time{}, notFound("read when the store was made")
	}
	return rows[0].UTC(), nil
}

// RecordNotice implements appbilling.Repository.
func (*BillingRepo) RecordNotice(ctx context.Context, tenant shared.TenantID, id shared.ID, kind appbilling.NoticeKind, day shared.CivilDate) (bool, error) {
	db, err := billingSystem(ctx, tenant)
	if err != nil {
		return false, err
	}
	res := db.Table("billing_notices").Clauses(clause.OnConflict{DoNothing: true}).Create(map[string]any{
		"tenant_id": tenant.String(), "id": id.String(), "kind": string(kind), "notice_date": day.String(),
	})
	return affected(res, "record the notice")
}

// NoticeSent implements appbilling.Repository.
func (*BillingRepo) NoticeSent(ctx context.Context, tenant shared.TenantID, kind appbilling.NoticeKind, day shared.CivilDate) (bool, error) {
	db, err := billingSystem(ctx, tenant)
	if err != nil {
		return false, err
	}
	var n int64
	err = db.Table("billing_notices").Where("tenant_id = ? AND kind = ? AND notice_date = ?", tenant.String(), string(kind), day.String()).
		Count(&n).Error
	if err != nil {
		return false, wrap("read the notice", err)
	}
	return n > 0, nil
}

// BillingInbox implements appbilling.Inbox on billing_events (0045), in the
// store's system scope: staff read none of it. Only asaas_billing_event
// (0046) writes an event; closing one drops its body.
type BillingInbox struct{}

var _ appbilling.Inbox = (*BillingInbox)(nil)

// NewBillingInbox returns the billing webhook inbox.
func NewBillingInbox() *BillingInbox { return &BillingInbox{} }

// Pending implements appbilling.Inbox.
func (*BillingInbox) Pending(ctx context.Context, tenant shared.TenantID, now time.Time, limit int) ([]appbilling.InboxEvent, error) {
	db, err := billingSystem(ctx, tenant)
	if err != nil {
		return nil, err
	}
	q := db.Table("billing_events").Select(models.BillingEventColumns).
		Where("tenant_id = ? AND "+openEvent+" AND (next_attempt_at IS NULL OR next_attempt_at <= ?)", tenant.String(), now.UTC()).
		Order("received_at, id")
	if limit > 0 {
		q = q.Limit(limit)
	}
	var rows []models.BillingEvent
	if err := q.Find(&rows).Error; err != nil {
		return nil, wrap("read the pending billing events", err)
	}
	out := make([]appbilling.InboxEvent, len(rows))
	for i, r := range rows {
		if out[i], err = r.ToDomain(); err != nil {
			return nil, err
		}
	}
	return out, nil
}

func (*BillingInbox) update(ctx context.Context, tenant shared.TenantID, id shared.ID, doing string, cols map[string]any) error {
	db, err := billingSystem(ctx, tenant)
	if err != nil {
		return err
	}
	cols["updated_at"] = gorm.Expr("now()")
	res := db.Table("billing_events").Where("tenant_id = ? AND id = ? AND "+openEvent, tenant.String(), id.String()).Updates(cols)
	ok, err := affected(res, doing)
	if err != nil {
		return err
	}
	if !ok {
		return notFound(doing)
	}
	return nil
}

// Processed implements appbilling.Inbox.
func (b *BillingInbox) Processed(ctx context.Context, tenant shared.TenantID, id shared.ID, at time.Time) error {
	return b.update(ctx, tenant, id, "close the billing event", map[string]any{
		"processed_at": at.UTC(), "body": nil, "attempts": gorm.Expr("attempts + 1"), "last_error": nil, "next_attempt_at": nil,
	})
}

// Failed implements appbilling.Inbox.
func (b *BillingInbox) Failed(ctx context.Context, tenant shared.TenantID, id shared.ID, reason string, next time.Time) error {
	return b.update(ctx, tenant, id, "count the failed try", map[string]any{
		"attempts": gorm.Expr("attempts + 1"), "last_error": lastError(reason), "next_attempt_at": next.UTC(),
	})
}

// Postpone implements appbilling.Inbox.
func (b *BillingInbox) Postpone(ctx context.Context, tenant shared.TenantID, id shared.ID, next time.Time) error {
	return b.update(ctx, tenant, id, "postpone the billing event", map[string]any{"next_attempt_at": next.UTC()})
}

// GaveUp implements appbilling.Inbox.
func (b *BillingInbox) GaveUp(ctx context.Context, tenant shared.TenantID, id shared.ID, reason string, at time.Time) error {
	return b.update(ctx, tenant, id, "give up the billing event", map[string]any{
		"attempts": gorm.Expr("attempts + 1"), "last_error": lastError(reason), "failed_at": at.UTC(), "body": nil,
		"next_attempt_at": nil,
	})
}
