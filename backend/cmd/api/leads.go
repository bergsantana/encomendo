package main

import (
	"log/slog"

	apihttp "github.com/bergsantana/encomendo/backend/internal/adapter/http"
	"github.com/bergsantana/encomendo/backend/internal/adapter/http/handler"
	"github.com/bergsantana/encomendo/backend/internal/adapter/http/ratelimit"
	"github.com/bergsantana/encomendo/backend/internal/adapter/inproc"
	"github.com/bergsantana/encomendo/backend/internal/adapter/meta"
	"github.com/bergsantana/encomendo/backend/internal/adapter/notify"
	"github.com/bergsantana/encomendo/backend/internal/adapter/postgres"
	appcustomer "github.com/bergsantana/encomendo/backend/internal/app/customer"
	appidentity "github.com/bergsantana/encomendo/backend/internal/app/identity"
	appleads "github.com/bergsantana/encomendo/backend/internal/app/leads"
	apporder "github.com/bergsantana/encomendo/backend/internal/app/order"
	apptenancy "github.com/bergsantana/encomendo/backend/internal/app/tenancy"
	"github.com/bergsantana/encomendo/backend/internal/platform/config"
)

// leadsContexts are what the leads context reads through inproc ports: the
// customer with the same WhatsApp, the store's name and zone, and staff
// names (ADR 0043, phase 3).
type leadsContexts struct {
	users     *postgres.Users
	tenancy   *apptenancy.Service
	customers *appcustomer.Service
	// news is the campaigns context's side of Interessados, nil without it.
	news appleads.News
}

// buildLeads wires "Interessados" and the privacy notice only when
// META_ENABLED is on, and returns nil otherwise: no leads handler is built,
// their routes answer 404 (Hoje's count answers no entry), and "Criar
// pedido" refuses a leadId. The API reads no Meta token here: the worker
// reads the leads back from Meta.
func buildLeads(cfg config.Config, base basePorts, c leadsContexts) (*appleads.Service, error) {
	if !cfg.Meta.Enabled {
		return nil, nil
	}
	directory := inproc.NewTenancyUsers(appidentity.NewDirectory(c.users))
	return appleads.NewService(appleads.Deps{
		Leads: postgres.NewLeads(base.ids), Plan: billingPlan(), Refs: postgres.NewLeadRefs(), Customers: inproc.NewLeadCustomers(c.customers),
		Names: inproc.NewAuditNames(directory), WhatsApp: notify.NewWhatsAppLinks(), Store: inproc.NewLeadStore(c.tenancy),
		Privacy: postgres.NewStorePrivacy(), Publisher: postgres.NewOutbox(), Cache: base.cache, Tx: base.tx,
		Clock: base.clock, IDs: base.ids, News: c.news,
	})
}

// buildCustomersAndLeads builds the customer context and, with
// META_ENABLED on, Interessados over it: the order context reads both.
func buildCustomersAndLeads(cfg config.Config, base basePorts, users *postgres.Users, tenancy *apptenancy.Service, news appleads.News) (*appcustomer.Service, *appleads.Service, error) {
	customers := appcustomer.NewService(postgres.NewCustomers(base.docs), base.tx, base.ids)
	leads, err := buildLeads(cfg, base, leadsContexts{users: users, tenancy: tenancy, customers: customers, news: news})
	return customers, leads, err
}

// buildMetaHandlersIf builds onto h, with META_ENABLED on, Configurações ›
// Anúncios and the login's callback, Interessados, the store page's privacy
// notice and Meta's webhook; with it off it leaves them nil.
func buildMetaHandlersIf(cfg config.Config, log *slog.Logger, db *postgres.DB, svc services, h *apihttp.Handlers) error {
	var err error
	if h.Ads, h.MetaCallback, err = buildAdsHandlersIf(cfg, log, svc.ads); err != nil {
		return err
	}
	if h.Leads, h.StorePrivacy, err = buildLeadsHandlersIf(log, svc.leads); err != nil {
		return err
	}
	if h.Campaigns, err = buildCampaignsHandlerIf(cfg, log, svc.campaigns); err != nil {
		return err
	}
	h.MetaWebhook, err = buildMetaWebhookIf(cfg, log, db, svc)
	return err
}

// orderLeads is "Criar pedido"'s port to the leads context, nil with
// META_ENABLED off: an interface holding a nil pointer would not be nil.
func orderLeads(svc *appleads.Service) apporder.Leads {
	if svc == nil {
		return nil
	}
	return inproc.NewOrderLeads(svc)
}

// buildLeadsHandlersIf builds Interessados and the store page's privacy
// notice when the leads context is wired, and nils otherwise.
func buildLeadsHandlersIf(log *slog.Logger, svc *appleads.Service) (*handler.Leads, *handler.StorePrivacy, error) {
	if svc == nil {
		return nil, nil, nil
	}
	leads, err := handler.NewLeads(svc, log)
	if err != nil {
		return nil, nil, err
	}
	privacy, err := handler.NewStorePrivacy(svc, log)
	return leads, privacy, err
}

// buildMetaWebhookIf builds Meta's webhook with META_ENABLED on, and nil
// otherwise, so its route is not registered. The signature is checked with
// the app secret and the inbox runs in an empty scope (0037).
func buildMetaWebhookIf(cfg config.Config, log *slog.Logger, db *postgres.DB, svc services) (*handler.MetaWebhook, error) {
	if !cfg.Meta.Enabled {
		return nil, nil
	}
	secret := cfg.Meta.AppSecret.Value()
	d := handler.MetaWebhookDeps{
		Inbox:  postgres.NewMetaWebhooks(postgres.NewTxManager(db)),
		Verify: func(body []byte, signature string) bool { return meta.VerifySignature(body, signature, secret) },
		Parse:  meta.ParseWebhook, VerifyToken: cfg.Meta.WebhookVerifyToken.Value(), Limiter: svc.limiter,
		ClientIP: ratelimit.NewClientIP(cfg.TrustedProxies), Pseudonyms: svc.pseudonyms, Log: log,
	}
	// WhatsApp events are stored whenever Meta is on, campaigns served or
	// not: a "Parar" sent while META_WHATSAPP_CONFIG_ID is empty must still
	// close its aceite before campaigns come back. Only a store that
	// connected its account receives any (ADR 0043, phase 5).
	d.WhatsAppInbox, d.ParseWhatsApp = postgres.NewWhatsAppWebhooks(postgres.NewTxManager(db)), meta.ParseWhatsAppWebhook
	return handler.NewMetaWebhook(d)
}
