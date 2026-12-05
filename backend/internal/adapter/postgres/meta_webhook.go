package postgres

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5/pgconn"

	appleads "github.com/bergsantana/encomendo/backend/internal/app/leads"
	appshared "github.com/bergsantana/encomendo/backend/internal/app/shared"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// errMetaWebhookScope is what the inbox returns when its context already
// holds a scope: the webhook runs before any store is known, and the
// function answers in an empty scope only (0037).
var errMetaWebhookScope = errors.New("postgres: the Meta webhook inbox runs in an empty scope")

// MetaWebhooks implements appleads.WebhookInbox over meta_webhook_event
// (0037), which encomendo_meta_fn owns: it finds the store whose connected
// Page the change names and stores the event there, once per store and
// leadgen id. Each call opens its own transaction in the empty scope.
type MetaWebhooks struct{ tx appshared.TxManager }

var _ appleads.WebhookInbox = (*MetaWebhooks)(nil)

// NewMetaWebhooks returns the webhook's inbox over tx.
func NewMetaWebhooks(tx appshared.TxManager) *MetaWebhooks { return &MetaWebhooks{tx: tx} }

// Store implements appleads.WebhookInbox. Input the function refuses (22023:
// an id of another shape, a time a day ahead) matches shared.ErrInvalid.
func (w *MetaWebhooks) Store(ctx context.Context, c appleads.Change) (appleads.WebhookOutcome, error) {
	if appshared.ScopeFrom(ctx) != (appshared.Scope{}) {
		return "", errMetaWebhookScope
	}
	var at *time.Time
	if !c.CreatedAt.IsZero() {
		t := c.CreatedAt.UTC().Truncate(time.Microsecond)
		at = &t
	}
	var out string
	err := w.tx.WithinTx(empty(ctx), func(ctx context.Context) error {
		db, err := conn(ctx)
		if err != nil {
			return err
		}
		return db.Raw(`SELECT meta_webhook_event(?, ?, ?, ?, ?)`, c.PageID, c.LeadgenID, nilIfEmpty(c.FormID),
			nilIfEmpty(c.MetaAdID), at).Row().Scan(&out)
	})
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && strings.HasPrefix(pgErr.Code, "22") {
		return "", fmt.Errorf("store the leadgen change: %w", shared.ErrInvalid)
	}
	if err != nil {
		return "", wrap("store the leadgen change", err)
	}
	switch o := appleads.WebhookOutcome(out); o {
	case appleads.WebhookStored, appleads.WebhookDuplicate, appleads.WebhookUnknown:
		return o, nil
	default:
		return "", fmt.Errorf("postgres: meta_webhook_event answered %q", out)
	}
}

func nilIfEmpty(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}

// LeadEvents implements appleads.Events on meta_events (0037), in the
// store's system or staff scope.
type LeadEvents struct{}

var _ appleads.Events = (*LeadEvents)(nil)

// NewLeadEvents returns the worker's side of the inbox.
func NewLeadEvents() *LeadEvents { return &LeadEvents{} }

// Pending implements appleads.Events: oldest first, leadgen events only
// (the WhatsApp events are WhatsAppEvents').
func (*LeadEvents) Pending(ctx context.Context, limit int) ([]appleads.Event, error) {
	db, tenant, err := metaScope(ctx)
	if err != nil {
		return nil, err
	}
	var rows []struct {
		ID         string    `gorm:"column:id"`
		LeadgenID  string    `gorm:"column:leadgen_id"`
		FormID     *string   `gorm:"column:form_id"`
		MetaAdID   *string   `gorm:"column:meta_ad_id"`
		ReceivedAt time.Time `gorm:"column:received_at"`
	}
	err = db.Table("meta_events").Select("id, leadgen_id, form_id, meta_ad_id, received_at").
		Where("tenant_id = ? AND state = 'pending' AND kind = 'leadgen'", tenant.String()).Order("received_at, id").Limit(limit).Find(&rows).Error
	if err != nil {
		return nil, wrap("read the pending lead events", err)
	}
	out := make([]appleads.Event, 0, len(rows))
	for _, r := range rows {
		id, err := shared.ParseID(r.ID)
		if err != nil {
			return nil, fmt.Errorf("stored lead event id: %w", err)
		}
		out = append(out, appleads.Event{
			ID: id, LeadgenID: r.LeadgenID, FormID: textOf(r.FormID), MetaAdID: textOf(r.MetaAdID), ReceivedAt: r.ReceivedAt,
		})
	}
	return out, nil
}

// Done implements appleads.Events: only a pending event is marked.
func (*LeadEvents) Done(ctx context.Context, id shared.ID, outcome appleads.EventOutcome, now time.Time) error {
	db, tenant, err := metaScope(ctx)
	if err != nil {
		return err
	}
	if outcome != appleads.EventApplied && outcome != appleads.EventFailed {
		return fmt.Errorf("mark a lead event %q: %w", outcome, shared.ErrInvalid)
	}
	err = db.Table("meta_events").Where("tenant_id = ? AND id = ? AND state = 'pending' AND kind = 'leadgen'", tenant.String(), id.String()).
		Updates(map[string]any{"state": string(outcome), "done_at": now.UTC()}).Error
	return wrap("mark the lead event", err)
}

// textOf is the value of a nullable text column, "" for null.
func textOf(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}
