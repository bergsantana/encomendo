package postgres

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5/pgconn"

	appshared "github.com/bergsantana/encomendo/backend/internal/app/shared"
	appshipping "github.com/bergsantana/encomendo/backend/internal/app/shipping"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
	"github.com/bergsantana/encomendo/backend/internal/domain/shipping"
)

// errWebhookScope is what the inbox returns when its context already holds a
// scope: the webhook runs before any store is known, and the function answers
// in an empty scope only (0030).
var errWebhookScope = errors.New("postgres: the Melhor Envio webhook inbox runs in an empty scope")

// maxProviderOrderID is the longest Melhor Envio order id a label can hold
// (shipments.provider_order_id's check).
const maxProviderOrderID = 100

// ShippingWebhooks implements appshipping.WebhookInbox over
// melhor_envio_webhook_event (0030), which encomendo_webhook_fn owns: it
// finds the label by its Melhor Envio order id in any store and stores the
// event in that store, once per shipment, kind and time. Each call opens its
// own transaction in the empty scope.
type ShippingWebhooks struct{ tx appshared.TxManager }

var _ appshipping.WebhookInbox = (*ShippingWebhooks)(nil)

// NewShippingWebhooks returns the webhook's inbox over tx.
func NewShippingWebhooks(tx appshared.TxManager) *ShippingWebhooks { return &ShippingWebhooks{tx: tx} }

// Store implements appshipping.WebhookInbox. An id that is empty or longer
// than a label's can hold is no label of ours: unknown, with no query. Input
// the function refuses (22023: an event a day ahead) and one Postgres cannot
// take (any other data exception) match shared.ErrInvalid.
func (w *ShippingWebhooks) Store(ctx context.Context, e shipping.WebhookEvent) (appshipping.WebhookOutcome, error) {
	if appshared.ScopeFrom(ctx) != (appshared.Scope{}) {
		return "", errWebhookScope
	}
	if id := e.ProviderOrderID; id == "" || len(id) > maxProviderOrderID {
		return appshipping.WebhookUnknown, nil
	}
	var code *string
	if c := e.Event.Code; c != "" {
		code = &c
	}
	var out string
	err := w.tx.WithinTx(empty(ctx), func(ctx context.Context) error {
		db, err := conn(ctx)
		if err != nil {
			return err
		}
		return db.Raw(`SELECT melhor_envio_webhook_event(?, ?, ?, ?)`,
			e.ProviderOrderID, string(e.Event.Kind), e.Event.At.UTC().Truncate(time.Microsecond), code).Row().Scan(&out)
	})
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && strings.HasPrefix(pgErr.Code, "22") {
		return "", fmt.Errorf("store the tracking event: %w", shared.ErrInvalid)
	}
	if err != nil {
		return "", wrap("store the tracking event", err)
	}
	switch o := appshipping.WebhookOutcome(out); o {
	case appshipping.WebhookStored, appshipping.WebhookDuplicate, appshipping.WebhookUnknown:
		return o, nil
	default:
		return "", fmt.Errorf("postgres: melhor_envio_webhook_event answered %q", out)
	}
}
