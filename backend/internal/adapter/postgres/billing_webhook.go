package postgres

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/jackc/pgx/v5/pgconn"

	appbilling "github.com/bergsantana/encomendo/backend/internal/app/billing"
	appshared "github.com/bergsantana/encomendo/backend/internal/app/shared"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// BillingWebhooks is the parent account's webhook inbox (ADR 0049 section
// 10) over asaas_billing_event (0046), which encomendo_webhook_fn owns and
// which answers only in an empty scope: the webhook runs before any store
// is known and never holds one's scope. The function finds the store by
// the event's Asaas customer and checks that the event names an object
// Encomendo made for that store, so the handler reads no row itself. Each
// call opens its own transaction in the empty scope, whatever scope ctx
// carries.
type BillingWebhooks struct{ tx appshared.TxManager }

// NewBillingWebhooks returns the inbox over tx.
func NewBillingWebhooks(tx appshared.TxManager) *BillingWebhooks { return &BillingWebhooks{tx: tx} }

// Store stores the delivery once, in the inbox of the store whose Asaas
// customer it names, and says what became of it. A body or event the
// function refuses as bad input (22023, such as a body over the inbox's 256
// KB) and one Postgres cannot take as jsonb (any other class 22 error)
// match shared.ErrInvalid.
func (b *BillingWebhooks) Store(ctx context.Context, d appbilling.WebhookDelivery) (appbilling.WebhookOutcome, error) {
	var out string
	err := b.tx.WithinTx(empty(ctx), func(ctx context.Context) error {
		db, err := conn(ctx)
		if err != nil {
			return err
		}
		var customer *string
		if d.CustomerID != "" {
			customer = &d.CustomerID
		}
		return db.Raw(`SELECT asaas_billing_event(?, ?, ?, ?::jsonb)`,
			customer, d.EventID, d.EventType, string(d.Body)).Row().Scan(&out)
	})
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && strings.HasPrefix(pgErr.Code, "22") {
		return "", fmt.Errorf("store the billing webhook event: %w", shared.ErrInvalid)
	}
	if err != nil {
		return "", wrap("store the billing webhook event", err)
	}
	switch o := appbilling.WebhookOutcome(out); o {
	case appbilling.WebhookStored, appbilling.WebhookDuplicate, appbilling.WebhookUnknown:
		return o, nil
	default:
		return "", fmt.Errorf("postgres: asaas_billing_event answered %q", out)
	}
}
