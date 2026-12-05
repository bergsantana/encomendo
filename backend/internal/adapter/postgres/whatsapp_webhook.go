package postgres

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5/pgconn"

	appcampaigns "github.com/bergsantana/encomendo/backend/internal/app/campaigns"
	appshared "github.com/bergsantana/encomendo/backend/internal/app/shared"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// WhatsAppWebhooks implements appcampaigns.WebhookInbox over
// meta_whatsapp_event (0039), which encomendo_meta_fn owns: it finds the
// store whose connected WhatsApp account the change names and stores the
// event there, once per store, kind and key. Each call opens its own
// transaction in the empty scope.
type WhatsAppWebhooks struct{ tx appshared.TxManager }

var _ appcampaigns.WebhookInbox = (*WhatsAppWebhooks)(nil)

// NewWhatsAppWebhooks returns the webhook's WhatsApp inbox over tx.
func NewWhatsAppWebhooks(tx appshared.TxManager) *WhatsAppWebhooks { return &WhatsAppWebhooks{tx: tx} }

// Store implements appcampaigns.WebhookInbox. Input the function refuses
// (22023: an id of another shape, an unknown kind, a stop without its
// sender, a time a day ahead) matches shared.ErrInvalid.
func (w *WhatsAppWebhooks) Store(ctx context.Context, c appcampaigns.Change) (appcampaigns.WebhookOutcome, error) {
	if appshared.ScopeFrom(ctx) != (appshared.Scope{}) {
		return "", errMetaWebhookScope
	}
	var at *time.Time
	if !c.OccurredAt.IsZero() {
		t := c.OccurredAt.UTC().Truncate(time.Microsecond)
		at = &t
	}
	var code *int
	if c.ErrorCode != 0 {
		code = &c.ErrorCode
	}
	var out string
	err := w.tx.WithinTx(empty(ctx), func(ctx context.Context) error {
		db, err := conn(ctx)
		if err != nil {
			return err
		}
		return db.Raw(`SELECT meta_whatsapp_event(?, ?, ?, ?, ?, ?, ?, ?)`, c.WABAID, string(c.Kind), c.RefID,
			nilIfEmpty(c.Status), code, nilIfEmpty(c.Reason), nilIfEmpty(c.From), at).Row().Scan(&out)
	})
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && strings.HasPrefix(pgErr.Code, "22") {
		return "", fmt.Errorf("store the WhatsApp change: %w", shared.ErrInvalid)
	}
	if err != nil {
		return "", wrap("store the WhatsApp change", err)
	}
	switch o := appcampaigns.WebhookOutcome(out); o {
	case appcampaigns.WebhookStored, appcampaigns.WebhookDuplicate, appcampaigns.WebhookUnknown:
		return o, nil
	default:
		return "", fmt.Errorf("postgres: meta_whatsapp_event answered %q", out)
	}
}

// WhatsAppEvents implements appcampaigns.Events on meta_events' WhatsApp
// kinds (0039), in the store's system or staff scope.
type WhatsAppEvents struct{}

var _ appcampaigns.Events = (*WhatsAppEvents)(nil)

// NewWhatsAppEvents returns the worker's side of the WhatsApp inbox.
func NewWhatsAppEvents() *WhatsAppEvents { return &WhatsAppEvents{} }

// Pending implements appcampaigns.Events: oldest first.
func (*WhatsAppEvents) Pending(ctx context.Context, limit int) ([]appcampaigns.Event, error) {
	db, tenant, err := metaScope(ctx)
	if err != nil {
		return nil, err
	}
	var rows []struct {
		ID         string     `gorm:"column:id"`
		Kind       string     `gorm:"column:kind"`
		RefID      string     `gorm:"column:ref_id"`
		Status     *string    `gorm:"column:status"`
		ErrorCode  *int       `gorm:"column:error_code"`
		Reason     *string    `gorm:"column:reason"`
		FromPhone  *string    `gorm:"column:from_phone"`
		OccurredAt *time.Time `gorm:"column:occurred_at"`
		ReceivedAt time.Time  `gorm:"column:received_at"`
	}
	err = db.Table("meta_events").
		Select("id, kind, ref_id, status, error_code, reason, from_phone, occurred_at, received_at").
		Where("tenant_id = ? AND state = 'pending' AND kind <> 'leadgen'", tenant.String()).
		Order("received_at, id").Limit(limit).Find(&rows).Error
	if err != nil {
		return nil, wrap("read the pending WhatsApp events", err)
	}
	out := make([]appcampaigns.Event, 0, len(rows))
	for _, r := range rows {
		id, err := shared.ParseID(r.ID)
		if err != nil {
			return nil, fmt.Errorf("stored WhatsApp event id: %w", err)
		}
		c := appcampaigns.Change{
			Kind: appcampaigns.EventKind(r.Kind), RefID: r.RefID, Status: deref(r.Status), Reason: deref(r.Reason),
			From: deref(r.FromPhone),
		}
		if r.ErrorCode != nil {
			c.ErrorCode = *r.ErrorCode
		}
		if r.OccurredAt != nil {
			c.OccurredAt = r.OccurredAt.UTC()
		}
		out = append(out, appcampaigns.Event{ID: id, Change: c, ReceivedAt: r.ReceivedAt})
	}
	return out, nil
}

// Done implements appcampaigns.Events: only a pending WhatsApp event is
// marked, and a stop's number is erased with it.
func (*WhatsAppEvents) Done(ctx context.Context, id shared.ID, outcome appcampaigns.EventOutcome, now time.Time) error {
	db, tenant, err := metaScope(ctx)
	if err != nil {
		return err
	}
	if outcome != appcampaigns.EventApplied && outcome != appcampaigns.EventFailed {
		return fmt.Errorf("mark a WhatsApp event %q: %w", outcome, shared.ErrInvalid)
	}
	err = db.Table("meta_events").
		Where("tenant_id = ? AND id = ? AND state = 'pending' AND kind <> 'leadgen'", tenant.String(), id.String()).
		Updates(map[string]any{"state": string(outcome), "done_at": now.UTC(), "from_phone": nil}).Error
	return wrap("mark the WhatsApp event", err)
}
