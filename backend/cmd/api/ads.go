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
	"github.com/bergsantana/encomendo/backend/internal/adapter/storage"
	appads "github.com/bergsantana/encomendo/backend/internal/app/ads"
	appaudit "github.com/bergsantana/encomendo/backend/internal/app/audit"
	appcatalog "github.com/bergsantana/encomendo/backend/internal/app/catalog"
	appidentity "github.com/bergsantana/encomendo/backend/internal/app/identity"
	apportal "github.com/bergsantana/encomendo/backend/internal/app/portal"
	appshipping "github.com/bergsantana/encomendo/backend/internal/app/shipping"
	apptenancy "github.com/bergsantana/encomendo/backend/internal/app/tenancy"
	"github.com/bergsantana/encomendo/backend/internal/platform/config"
)

// adsContexts are what the ads context reads through inproc ports: the
// account directory for "Criado por", the store's defaults, catalog, page
// and Endereço de envio, and the photo storage (ADR 0043, phase 2).
type adsContexts struct {
	users    *postgres.Users
	tenancy  *apptenancy.Service
	catalog  *appcatalog.Service
	portal   *apportal.Service
	shipping *appshipping.Service
	photos   *storage.S3
}

// buildAds wires the ads context (ADR 0043) only when META_ENABLED is on, and
// returns nil otherwise, so no ads handler is built and every ads route
// answers 404. The store's Meta token is sealed with its own key ring
// (META_TOKEN_KEYS) and bound to the store; Meta is reached with Encomendo's
// own app id and secret. One Graph client serves every Meta port.
func buildAds(cfg config.Config, log *slog.Logger, base basePorts, w wiring, c adsContexts) (*appads.Service, error) {
	if !cfg.Meta.Enabled {
		return nil, nil
	}
	client, vault, err := metaClient(cfg.Meta, log)
	if err != nil {
		return nil, err
	}
	directory := inproc.NewTenancyUsers(appidentity.NewDirectory(c.users))
	return appads.NewService(appads.Deps{
		Connector: client, Publisher: client, Reporter: client, Locator: client, Leads: client,
		Plan: billingPlan(), Vault: vault, Connections: postgres.NewMetaConnections(), Settings: postgres.NewAdsSettings(),
		OAuth:  redis.NewMetaOAuthStates(w.cache),
		Access: inproc.NewAdsAccess(postgres.NewTenants(), postgres.NewMembers(), directory),
		Ads:    postgres.NewAds(), Catalog: inproc.NewAdsCatalog(c.catalog),
		Store: inproc.NewAdsStore(c.portal, c.tenancy, c.shipping), Photos: storage.NewAdPhotos(c.photos),
		Names: inproc.NewAuditNames(directory), Idempotency: postgres.NewIdempotency(), Cache: base.cache,
		Secrets: base.secrets, IDs: base.ids, Tx: base.tx, Clock: base.clock, StoreTemplate: cfg.Origins.StoreTemplate,
	})
}

// metaClient builds the Graph client and the token vault of cfg.
func metaClient(cfg config.Meta, log *slog.Logger) (*meta.Client, *secretbox.Box, error) {
	client, err := meta.New(meta.Options{
		GraphBaseURL: cfg.GraphBaseURL, DialogBaseURL: cfg.DialogBaseURL, APIVersion: cfg.APIVersion, AppID: cfg.AppID,
		AppSecret: cfg.AppSecret, LoginConfigID: cfg.LoginConfigID, RedirectURL: cfg.RedirectURL, Log: log,
	})
	if err != nil {
		return nil, nil, fmt.Errorf("meta client: %w", err)
	}
	vault, err := secretbox.New(cfg.TokenKeys.Keys(), cfg.TokenKeys.CurrentID())
	if err != nil {
		return nil, nil, fmt.Errorf("meta token keys: %w", err)
	}
	return client, vault, nil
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
	ads, err := buildAds(cfg, log, base, w, adsContexts{
		users: c.users, tenancy: c.tenancy, catalog: c.catalog, portal: c.portal, shipping: c.shipping, photos: c.photos,
	})
	if err != nil {
		return nil, nil, err
	}
	return audit, ads, nil
}
