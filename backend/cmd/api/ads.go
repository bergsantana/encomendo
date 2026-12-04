package main

import (
	"fmt"
	"log/slog"
	"strings"

	"github.com/bergsantana/encomendo/backend/internal/adapter/http/handler"
	"github.com/bergsantana/encomendo/backend/internal/adapter/inproc"
	"github.com/bergsantana/encomendo/backend/internal/adapter/meta"
	"github.com/bergsantana/encomendo/backend/internal/adapter/postgres"
	"github.com/bergsantana/encomendo/backend/internal/adapter/redis"
	"github.com/bergsantana/encomendo/backend/internal/adapter/secretbox"
	appads "github.com/bergsantana/encomendo/backend/internal/app/ads"
	appaudit "github.com/bergsantana/encomendo/backend/internal/app/audit"
	appidentity "github.com/bergsantana/encomendo/backend/internal/app/identity"
	"github.com/bergsantana/encomendo/backend/internal/platform/config"
)

// buildAds wires the ads context (ADR 0043) only when META_ENABLED is on, and
// returns nil otherwise, so no ads handler is built and every ads route
// answers 404. The store's Meta token is sealed with its own key ring
// (META_TOKEN_KEYS) and bound to the store; Meta is reached with Encomendo's
// own app id and secret.
func buildAds(cfg config.Meta, log *slog.Logger, base basePorts, w wiring, users appidentity.Users) (*appads.Service, error) {
	if !cfg.Enabled {
		return nil, nil
	}
	client, err := meta.New(meta.Options{
		GraphBaseURL: cfg.GraphBaseURL, DialogBaseURL: cfg.DialogBaseURL, APIVersion: cfg.APIVersion, AppID: cfg.AppID,
		AppSecret: cfg.AppSecret, LoginConfigID: cfg.LoginConfigID, RedirectURL: cfg.RedirectURL, Log: log,
	})
	if err != nil {
		return nil, fmt.Errorf("meta client: %w", err)
	}
	vault, err := secretbox.New(cfg.TokenKeys.Keys(), cfg.TokenKeys.CurrentID())
	if err != nil {
		return nil, fmt.Errorf("meta token keys: %w", err)
	}
	directory := inproc.NewTenancyUsers(appidentity.NewDirectory(users))
	return appads.NewService(appads.Deps{
		Connector: client, Vault: vault, Connections: postgres.NewMetaConnections(), OAuth: redis.NewMetaOAuthStates(w.cache),
		Access:  inproc.NewAdsAccess(postgres.NewTenants(), postgres.NewMembers(), directory),
		Secrets: base.secrets, Tx: base.tx, Clock: base.clock,
	})
}

// buildAdsHandlersIf builds Configurações › Anúncios and the login's callback
// when the ads context is wired (META_ENABLED on), and nils otherwise. The
// binding cookie takes its development name only when ADMIN_ORIGIN is plain
// http, as the Melhor Envio one does.
func buildAdsHandlersIf(cfg config.Config, log *slog.Logger, svc *appads.Service) (*handler.Ads, *handler.MetaCallback, error) {
	if svc == nil {
		return nil, nil, nil
	}
	cookie := handler.NewMetaOAuthCookie(strings.HasPrefix(cfg.Origins.Admin, "http://"))
	ads, err := handler.NewAds(handler.AdsDeps{UseCases: svc, Cookie: cookie, Log: log})
	if err != nil {
		return nil, nil, err
	}
	callback, err := handler.NewMetaCallback(handler.MetaCallbackDeps{UseCases: svc, Cookie: cookie, AdminOrigin: cfg.Origins.Admin, Log: log})
	return ads, callback, err
}

// buildAuditAndAds builds Atividade da loja and, with META_ENABLED on, the ads
// context: the two contexts buildServices makes last, apart so it stays
// short.
func buildAuditAndAds(cfg config.Config, log *slog.Logger, base basePorts, w wiring, c auditContexts) (*appaudit.Service, *appads.Service, error) {
	audit, err := buildAudit(cfg, base, c)
	if err != nil {
		return nil, nil, err
	}
	ads, err := buildAds(cfg.Meta, log, base, w, c.users)
	if err != nil {
		return nil, nil, err
	}
	return audit, ads, nil
}
