package postgres

import (
	"context"
	"encoding/json"
	"fmt"
	"sort"
	"time"

	"github.com/bergsantana/encomendo/backend/internal/app/relay"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// OutboxRelay implements relay.Store on outbox_events (0023, ADR 0034).
// RLS lets only a store's system scope read, mark and purge its events;
// each method also refuses any other scope itself, so a wrong caller fails
// loudly instead of reading nothing.
type OutboxRelay struct{}

// NewOutboxRelay returns the relay's store.
func NewOutboxRelay() *OutboxRelay { return &OutboxRelay{} }

var _ relay.Store = (*OutboxRelay)(nil)

// relayScope returns the transaction's store when the scope is a store's
// system scope, and an error matching shared.ErrForbidden otherwise.
func relayScope(ctx context.Context, method string) (shared.TenantID, error) {
	s := txScope(ctx)
	if !s.System || s.TenantID.IsZero() || s.Store || !s.UserID.IsZero() || !s.ClientAccountID.IsZero() {
		return shared.TenantID{}, fmt.Errorf("outbox %s outside a store's system scope: %w", method, shared.ErrForbidden)
	}
	return s.TenantID, nil
}

type outboxRow struct {
	ID       int64           `gorm:"column:id"`
	Name     string          `gorm:"column:name"`
	Payload  json.RawMessage `gorm:"column:payload"`
	Attempts int             `gorm:"column:attempts"`
}

// ClaimDue leases the store's due events, oldest first, skipping rows
// another worker holds (FOR UPDATE SKIP LOCKED), in one statement: their
// retry time moves to leaseUntil and their attempts grow by one.
func (*OutboxRelay) ClaimDue(ctx context.Context, now time.Time, limit int, leaseUntil time.Time) ([]relay.Event, error) {
	db, err := conn(ctx)
	if err != nil {
		return nil, err
	}
	tenant, err := relayScope(ctx, "claim")
	if err != nil {
		return nil, err
	}
	var rows []outboxRow
	err = db.Raw(`UPDATE outbox_events SET next_attempt_at = ?, attempts = attempts + 1
		WHERE tenant_id = ? AND id IN (
			SELECT id FROM outbox_events
			WHERE tenant_id = ? AND published_at IS NULL AND failed_at IS NULL
			  AND (next_attempt_at IS NULL OR next_attempt_at <= ?)
			ORDER BY id LIMIT ? FOR UPDATE SKIP LOCKED)
		RETURNING id, name, payload, attempts`, leaseUntil, tenant.String(), tenant.String(), now, limit).Scan(&rows).Error
	if err != nil {
		return nil, wrap("claim outbox events", err)
	}
	sort.Slice(rows, func(i, j int) bool { return rows[i].ID < rows[j].ID }) // RETURNING keeps no order
	out := make([]relay.Event, 0, len(rows))
	for _, r := range rows {
		out = append(out, relay.Event{ID: r.ID, Name: r.Name, Payload: r.Payload, Attempts: r.Attempts})
	}
	return out, nil
}

// mark updates the scope's event id; a row that is not the store's, or is
// gone, is shared.ErrNotFound.
func mark(ctx context.Context, method string, id int64, set map[string]any) error {
	db, err := conn(ctx)
	if err != nil {
		return err
	}
	tenant, err := relayScope(ctx, method)
	if err != nil {
		return err
	}
	res := db.Table("outbox_events").Where("tenant_id = ? AND id = ?", tenant.String(), id).Updates(set)
	ok, err := affected(res, method+" outbox event")
	if err != nil {
		return err
	}
	if !ok {
		return shared.ErrNotFound
	}
	return nil
}

// MarkPublished implements relay.Store.
func (*OutboxRelay) MarkPublished(ctx context.Context, id int64, at time.Time) error {
	return mark(ctx, "publish", id, map[string]any{"published_at": at})
}

// MarkRetry implements relay.Store.
func (*OutboxRelay) MarkRetry(ctx context.Context, id int64, attempts int, next time.Time, lastError string) error {
	return mark(ctx, "retry", id, map[string]any{"attempts": attempts, "next_attempt_at": next, "last_error": lastError})
}

// MarkFailed implements relay.Store.
func (*OutboxRelay) MarkFailed(ctx context.Context, id int64, attempts int, at time.Time, lastError string) error {
	return mark(ctx, "fail", id, map[string]any{"attempts": attempts, "failed_at": at, "last_error": lastError})
}

// Purge deletes the store's events published before before; the 0023
// policy deletes nothing published within the last 30 days anyway.
func (*OutboxRelay) Purge(ctx context.Context, before time.Time) (int64, error) {
	db, err := conn(ctx)
	if err != nil {
		return 0, err
	}
	tenant, err := relayScope(ctx, "purge")
	if err != nil {
		return 0, err
	}
	res := db.Exec(`DELETE FROM outbox_events WHERE tenant_id = ? AND published_at < ?`, tenant.String(), before)
	if res.Error != nil {
		return 0, wrap("purge outbox events", res.Error)
	}
	return res.RowsAffected, nil
}
