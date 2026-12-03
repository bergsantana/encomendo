package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/bergsantana/encomendo/backend/internal/adapter/postgres"
	appcharge "github.com/bergsantana/encomendo/backend/internal/app/charge"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// The Asaas jobs' timing and bounds (ADR 0039 sections 1, 5 and 13).
const (
	// ReadBackEvery is how often the read-back of lost webhooks and the
	// expiry of staff Cobranças run.
	ReadBackEvery = 15 * time.Minute
	// ReadBackAge is how long an attempt stays pending before the worker
	// reads it back from Asaas (ADR 0039 section 13, check 2).
	ReadBackAge = 15 * time.Minute
	// ReadBackBatch and ExpireBatch bound one store's run, so a busy store
	// never starves the others; the rest wait for the next run.
	ReadBackBatch = 50
	ExpireBatch   = 50
)

// paymentStoreList is the platform role's lists of the stores with Asaas
// work (adapter/postgres.PlatformStores).
type paymentStoreList interface {
	WithDueChargeEvents(ctx context.Context, now time.Time) ([]shared.TenantID, error)
	WithPaymentAccount(ctx context.Context) ([]postgres.PaymentStore, error)
}

// inboxProcessor processes one store's webhook inbox
// (appcharge.InboxProcessor).
type inboxProcessor interface {
	Process(ctx context.Context, tenant shared.TenantID) (appcharge.InboxRun, error)
}

// chargeJobs are the charge context's system use cases the periodic jobs
// run (appcharge.ForSystem).
type chargeJobs interface {
	ApplyPayment(ctx context.Context, tenant shared.TenantID, providerPaymentID string) (appcharge.ApplyResult, error)
	RefreshStore(ctx context.Context, tenant shared.TenantID) error
	Unsettled(ctx context.Context, tenant shared.TenantID, olderThan time.Time, limit int) ([]string, error)
	ExpireCharges(ctx context.Context, tenant shared.TenantID, limit int) (int, error)
}

// paymentJobs is the worker's Asaas side, built only when ASAAS_ENABLED is
// on (ADR 0039 section 12). Every job runs per store, as that store's
// system principal, and one store failing or panicking stops no other:
//   - inboxRound, beside the outbox relay: each store's webhook events;
//   - readBackRound, every ReadBackEvery: for each approved account, the
//     payments still pending after ReadBackAge are read back, in case a
//     webhook was lost or Asaas paused the queue, and the staff Cobranças
//     past their 3 days are closed;
//   - refresh, in the daily round: each due store's account state is read
//     with its own key, which also keeps the key alive (Asaas disables a
//     key unused for 3 months; ADR 0039 section 1).
//
// Each is safe to repeat: the use cases it calls are idempotent. The logs
// name stores, event ids, provider payment ids and outcomes, never a key,
// a token or a body.
type paymentJobs struct {
	stores  paymentStoreList
	inbox   inboxProcessor
	charges chargeJobs
	clock   interface{ Now() time.Time }
	log     *slog.Logger
}

// guard runs fn for tenant in its system scope, logging a panic by its
// type only (its value could hold a payment's data) and an error by what.
func (p *paymentJobs) guard(ctx context.Context, what string, tenant shared.TenantID, fn func(ctx context.Context) error) {
	defer func() {
		if r := recover(); r != nil {
			p.log.Error(what+" panicked", "tenant", tenant.String(), "panic", fmt.Sprintf("%T", r))
		}
	}()
	sctx, ok := systemContext(ctx, p.log, tenant)
	if !ok {
		return
	}
	err := fn(sctx)
	switch {
	case err == nil, errors.Is(err, context.Canceled):
	default:
		p.log.Error(what, "tenant", tenant.String(), "err", err)
	}
}

// inboxRound processes the webhook inbox of every store with events due.
func (p *paymentJobs) inboxRound(ctx context.Context) {
	stores, err := p.stores.WithDueChargeEvents(ctx, p.clock.Now())
	if err != nil {
		p.log.Error("list the stores with webhook events due", "err", err)
		return
	}
	for _, tenant := range stores {
		if ctx.Err() != nil {
			return
		}
		p.guard(ctx, "asaas inbox", tenant, func(ctx context.Context) error {
			run, err := p.inbox.Process(ctx, tenant)
			for _, e := range run.Errors {
				p.log.Error("asaas webhook event", "tenant", tenant.String(), "event", e.Event.String(), "type", e.Type, "err", e.Err)
			}
			if run.Processed+run.Ignored+run.Retried+run.GaveUp > 0 {
				p.log.Info("asaas inbox", "tenant", tenant.String(), "processed", run.Processed, "ignored", run.Ignored,
					"retried", run.Retried, "gave_up", run.GaveUp)
			}
			return err
		})
	}
}

// readBackRound reads back each approved store's stale attempts and closes
// its expired Cobranças.
func (p *paymentJobs) readBackRound(ctx context.Context) {
	stores, err := p.stores.WithPaymentAccount(ctx)
	if err != nil {
		p.log.Error("list the stores with a payment account", "err", err)
		return
	}
	for _, s := range stores {
		if ctx.Err() != nil {
			return
		}
		if !s.Approved {
			continue // no charge is made on an account Asaas has not approved
		}
		p.guard(ctx, "asaas read-back", s.Tenant, func(ctx context.Context) error { return p.readBack(ctx, s.Tenant) })
		p.guard(ctx, "expire charges", s.Tenant, func(ctx context.Context) error {
			n, err := p.charges.ExpireCharges(ctx, s.Tenant, ExpireBatch)
			if n > 0 {
				p.log.Info("expire charges", "tenant", s.Tenant.String(), "expired", n)
			}
			return err
		})
	}
}

// readBack applies each payment still pending after ReadBackAge. One
// payment failing is logged and the others still run.
func (p *paymentJobs) readBack(ctx context.Context, tenant shared.TenantID) error {
	ids, err := p.charges.Unsettled(ctx, tenant, p.clock.Now().Add(-ReadBackAge), ReadBackBatch)
	if err != nil {
		return err
	}
	for _, id := range ids {
		if err := ctx.Err(); err != nil {
			return err
		}
		res, err := p.charges.ApplyPayment(ctx, tenant, id)
		switch {
		case err != nil:
			p.log.Error("asaas read-back", "tenant", tenant.String(), "payment", id, "err", err)
		case res.Outcome != appcharge.OutcomeUnchanged && res.Outcome != appcharge.OutcomeIgnored:
			p.log.Info("asaas read-back", "tenant", tenant.String(), "payment", id, "outcome", string(res.Outcome))
		}
	}
	return nil
}

// refresh reads the account state of each of tenants that has an account:
// the stores the daily round checked, so each account is read once a day.
func (p *paymentJobs) refresh(ctx context.Context, tenants []shared.TenantID) {
	if len(tenants) == 0 {
		return
	}
	stores, err := p.stores.WithPaymentAccount(ctx)
	if err != nil {
		p.log.Error("list the stores with a payment account", "err", err)
		return
	}
	has := make(map[shared.TenantID]bool, len(stores))
	for _, s := range stores {
		has[s.Tenant] = true
	}
	for _, tenant := range tenants {
		if ctx.Err() != nil {
			return
		}
		if !has[tenant] {
			continue
		}
		p.guard(ctx, "asaas account refresh", tenant, func(ctx context.Context) error {
			return p.charges.RefreshStore(ctx, tenant)
		})
	}
}
