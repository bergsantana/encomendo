package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"

	"github.com/bergsantana/encomendo/backend/internal/adapter/http/handler"
	"github.com/bergsantana/encomendo/backend/internal/adapter/http/ratelimit"
	"github.com/bergsantana/encomendo/backend/internal/adapter/inproc"
	"github.com/bergsantana/encomendo/backend/internal/adapter/melhorenvio"
	"github.com/bergsantana/encomendo/backend/internal/adapter/postgres"
	"github.com/bergsantana/encomendo/backend/internal/adapter/redis"
	"github.com/bergsantana/encomendo/backend/internal/adapter/secretbox"
	appidentity "github.com/bergsantana/encomendo/backend/internal/app/identity"
	appshared "github.com/bergsantana/encomendo/backend/internal/app/shared"
	appshipping "github.com/bergsantana/encomendo/backend/internal/app/shipping"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
	"github.com/bergsantana/encomendo/backend/internal/platform/config"
)

// shippingSide is the shipping context and what its handlers need besides it
// (ADR 0038).
type shippingSide struct {
	service *appshipping.Service
	// names gives the name of a staff member for "Conectado por".
	names handler.ActorNames
}

// buildShipping wires the shipping context. It is built before the order
// service, which asks it through inproc.OrderShipping: app/order depends on
// app/shipping, never the reverse (a label posted or delivered reaches the
// order as the outbox event shipping.shipment_posted or
// shipping.shipment_delivered, handled by cmd/worker; ADR 0041).
//
// With MELHOR_ENVIO_ENABLED off there is no provider and no token key: the
// Tabela de frete and typed tracking codes work, every call that needs Melhor
// Envio is 404, and the vault is one that refuses. Otherwise the tokens are
// sealed with the configured key ring and Melhor Envio is reached with the
// app's own client id and secret.
func buildShipping(cfg config.Shipping, log *slog.Logger, base basePorts, w wiring, d shippingDeps) (shippingSide, error) {
	var (
		provider appshipping.Provider // stays a nil interface when Melhor Envio is off
		vault    appshipping.Vault    = offVault{}
	)
	if cfg.Enabled {
		p, err := melhorenvio.New(melhorenvio.Options{
			BaseURL: cfg.BaseURL, AuthorizeBaseURL: cfg.AuthorizeBaseURL, ClientID: cfg.ClientID, ClientSecret: cfg.ClientSecret,
			RedirectURL: cfg.RedirectURL, Contact: cfg.Contact, Log: log,
		})
		if err != nil {
			return shippingSide{}, fmt.Errorf("melhor envio client: %w", err)
		}
		provider = p
		if vault, err = secretbox.New(cfg.TokenKeys.Keys(), cfg.TokenKeys.CurrentID()); err != nil {
			return shippingSide{}, fmt.Errorf("shipping token keys: %w", err)
		}
	}
	budget, err := redis.NewProviderBudget(d.limiter)
	if err != nil {
		return shippingSide{}, err
	}
	directory := inproc.NewTenancyUsers(appidentity.NewDirectory(d.users))
	svc, err := appshipping.NewService(appshipping.Deps{
		Provider: provider, Vault: vault, Settings: postgres.NewShippingSettings(), Connections: postgres.NewShippingConnections(),
		Shipments: postgres.NewShippingShipments(base.ids), Events: postgres.NewShippingEvents(base.ids),
		StoreSource: postgres.NewShippingStoreSource(), StoreRules: postgres.NewShippingStoreRules(), Freights: postgres.NewShippingFreights(),
		ClientReads: postgres.NewShippingClientReads(), OAuth: redis.NewOAuthStates(w.cache), Budget: budget,
		Access:  inproc.NewShippingAccess(postgres.NewTenants(), postgres.NewMembers(), directory),
		Secrets: base.secrets, Tx: base.tx, Clock: base.clock, IDs: base.ids, Publisher: postgres.NewOutbox(), Cache: base.cache,
	})
	if err != nil {
		return shippingSide{}, err
	}
	return shippingSide{service: svc, names: actorNames{names: inproc.NewAuditNames(directory), tx: base.tx}}, nil
}

// shippingDeps are what buildShipping reads that basePorts does not hold.
type shippingDeps struct {
	limiter *redis.RateLimiter
	users   appidentity.Users
}

// offVault is the vault of a server with Melhor Envio off, where no token is
// ever sealed or opened: a call is a wiring bug and fails.
type offVault struct{}

var errVaultOff = errors.New("shipping: Melhor Envio is off, there is no token key")

func (offVault) Seal([]byte, []byte) ([]byte, string, error) { return nil, "", errVaultOff }

func (offVault) Open([]byte, string, []byte) ([]byte, error) { return nil, errVaultOff }

// actorNames gives staff names to the shipping handlers, in a transaction of
// the request's own scope: the names come from the accounts, like the audit
// log's (inproc.AuditNames).
type actorNames struct {
	names *inproc.AuditNames
	tx    appshared.TxManager
}

// Names implements handler.ActorNames.
func (a actorNames) Names(ctx context.Context, ids []shared.UserID) (map[shared.UserID]string, error) {
	var out map[shared.UserID]string
	err := a.tx.WithinTx(ctx, func(ctx context.Context) error {
		var err error
		out, err = a.names.Members(ctx, ids)
		return err
	})
	return out, err
}

// buildShippingHandler builds the admin's shipping handlers, always: the
// settings, the table and the typed codes need no Melhor Envio. The OAuth
// binding cookie takes its development name only when ADMIN_ORIGIN is plain
// http (code design section 11, L3).
func buildShippingHandler(cfg config.Config, log *slog.Logger, side shippingSide) (*handler.Shipping, error) {
	return handler.NewShipping(handler.ShippingDeps{
		UseCases: side.service, Names: side.names, Cookie: handler.NewOAuthCookie(strings.HasPrefix(cfg.Origins.Admin, "http://")), Log: log,
	})
}

// buildMelhorEnvioIf builds the OAuth callback and the webhook only when
// MELHOR_ENVIO_ENABLED is on, and returns nils otherwise, so their routes are
// not registered (404). The webhook stores each event through 0030's webhook
// function in an empty scope (postgres.ShippingWebhooks); cmd/worker applies
// them, after confirming each with Melhor Envio. Its limit counts with the
// API's own limiter, keyed by pseudonyms.
func buildMelhorEnvioIf(cfg config.Config, log *slog.Logger, db *postgres.DB, svc services) (*handler.MelhorEnvioCallback, *handler.MelhorEnvioWebhook, error) {
	if !cfg.Shipping.Enabled {
		return nil, nil, nil
	}
	callback, err := handler.NewMelhorEnvioCallback(handler.MelhorEnvioCallbackDeps{
		UseCases: svc.shipping, Cookie: handler.NewOAuthCookie(strings.HasPrefix(cfg.Origins.Admin, "http://")),
		AdminOrigin: cfg.Origins.Admin, Log: log,
	})
	if err != nil {
		return nil, nil, err
	}
	secret := cfg.Shipping.ClientSecret
	webhook, err := handler.NewMelhorEnvioWebhook(handler.MelhorEnvioWebhookDeps{
		Inbox: postgres.NewShippingWebhooks(postgres.NewTxManager(db)),
		Verify: func(body []byte, signature string) bool {
			return melhorenvio.VerifySignature(secret, body, signature)
		},
		Parse:   melhorenvio.ParseWebhook,
		Ignored: func(err error) bool { return errors.Is(err, melhorenvio.ErrIgnoredEvent) },
		Limiter: svc.limiter, ClientIP: ratelimit.NewClientIP(cfg.TrustedProxies),
		Pseudonyms: svc.pseudonyms, Log: log,
	})
	return callback, webhook, err
}
