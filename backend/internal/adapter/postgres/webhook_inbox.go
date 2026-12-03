package postgres

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/jackc/pgx/v5/pgconn"

	appcharge "github.com/bergsantana/encomendo/backend/internal/app/charge"
	appshared "github.com/bergsantana/encomendo/backend/internal/app/shared"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// AsaasWebhooks is the Asaas webhook's inbox (adapter/http/handler's
// WebhookInbox) over the webhook functions of migration 0029,
// asaas_webhook_account and asaas_webhook_event, which encomendo_webhook_fn
// owns and which answer only in an empty scope: the webhook runs before any
// store is known and never holds one's scope (ADR 0039, decided during the
// build). Each call opens its own transaction in the empty scope, whatever
// scope ctx carries.
type AsaasWebhooks struct{ tx appshared.TxManager }

// NewAsaasWebhooks returns the webhook's inbox over tx.
func NewAsaasWebhooks(tx appshared.TxManager) *AsaasWebhooks { return &AsaasWebhooks{tx: tx} }

// empty is ctx in the empty scope. A transaction already in ctx keeps its
// own scope, and WithinTx refuses to join it from another.
func empty(ctx context.Context) context.Context {
	return appshared.WithScope(ctx, appshared.Scope{})
}

// TokenHash returns the SHA-256 of the webhook token of the store whose
// URL carries ref, and false when no store's does.
func (a *AsaasWebhooks) TokenHash(ctx context.Context, ref string) ([32]byte, bool, error) {
	var out [32]byte
	found := false
	err := a.tx.WithinTx(empty(ctx), func(ctx context.Context) error {
		db, err := conn(ctx)
		if err != nil {
			return err
		}
		var rows []struct {
			Hash []byte `gorm:"column:webhook_token_hash"`
		}
		if err := db.Raw(`SELECT webhook_token_hash FROM asaas_webhook_account(?)`, ref).Scan(&rows).Error; err != nil {
			return wrap("look up the webhook reference", err)
		}
		if len(rows) == 0 {
			return nil
		}
		if len(rows[0].Hash) != len(out) {
			return errors.New("postgres: a stored webhook token hash is not 32 bytes")
		}
		copy(out[:], rows[0].Hash)
		found = true
		return nil
	})
	return out, found, err
}

// Store stores the event in the inbox of the store ref names when the
// token's hash is that store's, and says what became of it. A body or event
// the function refuses as bad input (22023, such as a body over the inbox's
// 256 KB) and one Postgres cannot take as jsonb (any other data exception,
// class 22, such as a NUL character) match shared.ErrInvalid.
func (a *AsaasWebhooks) Store(ctx context.Context, d appcharge.WebhookDelivery) (appcharge.WebhookOutcome, error) {
	var out string
	err := a.tx.WithinTx(empty(ctx), func(ctx context.Context) error {
		db, err := conn(ctx)
		if err != nil {
			return err
		}
		return db.Raw(`SELECT asaas_webhook_event(?, ?, ?, ?, ?::jsonb)`,
			d.Ref, d.Token.Reveal(), d.Event.ID, d.Event.Type, string(d.Body)).Row().Scan(&out)
	})
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && strings.HasPrefix(pgErr.Code, "22") {
		return "", fmt.Errorf("store the webhook event: %w", shared.ErrInvalid)
	}
	if err != nil {
		return "", wrap("store the webhook event", err)
	}
	switch o := appcharge.WebhookOutcome(out); o {
	case appcharge.WebhookStored, appcharge.WebhookDuplicate, appcharge.WebhookRefused:
		return o, nil
	default:
		return "", fmt.Errorf("postgres: asaas_webhook_event answered %q", out)
	}
}
