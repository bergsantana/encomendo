package main

import (
	"fmt"
	"log/slog"

	"github.com/bergsantana/encomendo/backend/internal/adapter/http/handler"
	"github.com/bergsantana/encomendo/backend/internal/adapter/inproc"
	"github.com/bergsantana/encomendo/backend/internal/adapter/meta"
	"github.com/bergsantana/encomendo/backend/internal/adapter/postgres"
	"github.com/bergsantana/encomendo/backend/internal/adapter/redis"
	appads "github.com/bergsantana/encomendo/backend/internal/app/ads"
	appcampaigns "github.com/bergsantana/encomendo/backend/internal/app/campaigns"
	appcatalog "github.com/bergsantana/encomendo/backend/internal/app/catalog"
	appcustomer "github.com/bergsantana/encomendo/backend/internal/app/customer"
	appidentity "github.com/bergsantana/encomendo/backend/internal/app/identity"
	appleads "github.com/bergsantana/encomendo/backend/internal/app/leads"
	apporder "github.com/bergsantana/encomendo/backend/internal/app/order"
	apportal "github.com/bergsantana/encomendo/backend/internal/app/portal"
	appstorefront "github.com/bergsantana/encomendo/backend/internal/app/storefront"
	apptenancy "github.com/bergsantana/encomendo/backend/internal/app/tenancy"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
	"github.com/bergsantana/encomendo/backend/internal/platform/config"
)

// campaignsContexts are what the campaigns context reads through inproc
// ports: the account directory for names and the member's access, the
// store's defaults, its page and the catalog (ADR 0043, phase 5).
type campaignsContexts struct {
	users   *postgres.Users
	tenancy *apptenancy.Service
	catalog *appcatalog.Service
	portal  *apportal.Service
}

// buildCampaigns wires Campanhas de WhatsApp with META_ENABLED on, and nil
// otherwise. Meta's WhatsApp is reached only with META_WHATSAPP_CONFIG_ID
// set too (CampaignsServed): without it the service still opens and closes
// the aceites the order and leads contexts ask for, while every campaigns
// route answers 404 and the store page never asks (ADR 0043, phase 5). The
// store's WhatsApp token is sealed with META_TOKEN_KEYS, bound to the store.
func buildCampaigns(cfg config.Config, log *slog.Logger, base basePorts, w wiring, c campaignsContexts) (*appcampaigns.Service, error) {
	if !cfg.Meta.Enabled {
		return nil, nil
	}
	client, vault, err := metaClient(cfg.Meta, log)
	if err != nil {
		return nil, err
	}
	conf, err := campaignsConfig(cfg)
	if err != nil {
		return nil, err
	}
	directory := inproc.NewTenancyUsers(appidentity.NewDirectory(c.users))
	d := appcampaigns.Deps{
		Config: conf, Plan: billingPlan(), StorePlan: billingPlan(), Vault: vault, States: redis.NewWhatsAppSignupStates(w.cache),
		Access:   inproc.NewCampaignsAccess(inproc.NewAdsAccess(postgres.NewTenants(), postgres.NewMembers(), directory)),
		Accounts: postgres.NewWhatsAppAccounts(), Consents: postgres.NewConsents(), Templates: postgres.NewMessageTemplates(),
		Campaigns: postgres.NewCampaigns(), Recipients: postgres.NewCampaignRecipients(base.ids),
		Audience: postgres.NewCampaignAudience(), Asking: postgres.NewNewsAsking(),
		Store: inproc.NewCampaignsStore(c.tenancy, c.portal), Catalog: inproc.NewCampaignsCatalog(c.catalog),
		People: postgres.NewCampaignPeople(), Names: inproc.NewAuditNames(directory), Idempotency: postgres.NewIdempotency(),
		Cache: base.cache, Secrets: base.secrets, IDs: base.ids, Tx: base.tx, Clock: base.clock,
	}
	if cfg.Meta.CampaignsServed() {
		d.WhatsApp = meta.NewWhatsApp(client)
	}
	return appcampaigns.NewService(d)
}

// metaSide is the customers and the Meta contexts the order and store
// contexts read: Interessados, the campaigns and the ads measuring.
type metaSide struct {
	customers *appcustomer.Service
	leads     *appleads.Service
	campaigns *appcampaigns.Service
	measuring *appads.Measuring
}

// buildMetaSide builds the campaigns context first, since Interessados open
// and close its aceites, then the customers and Interessados, and the ads
// measuring, built whatever META_ENABLED says (its sweep must run).
func buildMetaSide(cfg config.Config, log *slog.Logger, base basePorts, w wiring, c campaignsContexts) (metaSide, error) {
	campaigns, err := buildCampaigns(cfg, log, base, w, c)
	if err != nil {
		return metaSide{}, err
	}
	customers, leads, err := buildCustomersAndLeads(cfg, base, c.users, c.tenancy, leadsNews(campaigns))
	if err != nil {
		return metaSide{}, err
	}
	measuring, err := appads.NewMeasuring(appads.MeasuringDeps{
		Reads: postgres.NewMeasuringReads(), Queue: postgres.NewConversionQueue(), Plan: billingPlan(), Cache: base.cache,
		Tx: base.tx, Clock: base.clock,
	})
	if err != nil {
		return metaSide{}, err
	}
	return metaSide{customers: customers, leads: leads, campaigns: campaigns, measuring: measuring}, nil
}

// campaignsConfig is the campaigns context's share of the settings.
func campaignsConfig(cfg config.Config) (appcampaigns.Config, error) {
	rate, err := shared.NewMoney(cfg.Meta.WhatsAppRateCents, "BRL")
	if err != nil {
		return appcampaigns.Config{}, fmt.Errorf("WHATSAPP_MARKETING_RATE_CENTS: %w", err)
	}
	return appcampaigns.Config{
		AppID: cfg.Meta.AppID, ConfigID: cfg.Meta.WhatsAppConfigID, APIVersion: cfg.Meta.APIVersion,
		Coexistence: cfg.Meta.WhatsAppCoexistence, Rate: rate, StoreTemplate: cfg.Origins.StoreTemplate,
	}, nil
}

// The other contexts' ports onto campaigns, each nil (an untyped nil, so
// the service sees none) without the campaigns context.

func leadsNews(svc *appcampaigns.Service) appleads.News {
	if svc == nil {
		return nil
	}
	return svc
}

func orderNews(svc *appcampaigns.Service) apporder.News {
	if svc == nil {
		return nil
	}
	return inproc.NewOrderNews(svc)
}

func pageNews(svc *appcampaigns.Service) appstorefront.NewsAsking {
	if svc == nil {
		return nil
	}
	return svc
}

// buildCampaignsHandlerIf builds Campanhas de WhatsApp's handler only while
// campaigns are served, and nil otherwise, so their routes answer 404.
func buildCampaignsHandlerIf(cfg config.Config, log *slog.Logger, svc *appcampaigns.Service) (*handler.Campaigns, error) {
	if svc == nil || !cfg.Meta.CampaignsServed() {
		return nil, nil
	}
	return handler.NewCampaigns(svc, log)
}
