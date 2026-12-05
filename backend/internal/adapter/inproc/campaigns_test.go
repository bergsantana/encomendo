package inproc

import (
	"context"
	"errors"
	"testing"
	"time"

	appads "github.com/bergsantana/encomendo/backend/internal/app/ads"
	appcampaigns "github.com/bergsantana/encomendo/backend/internal/app/campaigns"
	appcatalog "github.com/bergsantana/encomendo/backend/internal/app/catalog"
	apporder "github.com/bergsantana/encomendo/backend/internal/app/order"
	"github.com/bergsantana/encomendo/backend/internal/domain/ads"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
	"github.com/bergsantana/encomendo/backend/internal/domain/tenancy"
)

type campaignsAccessStub struct {
	a   appads.Access
	err error
}

func (s campaignsAccessStub) AccessIn(context.Context, shared.TenantID, shared.UserID) (appads.Access, error) {
	return s.a, s.err
}

func TestCampaignsAccess_OnlyTheOwnerOfAnActiveStore(t *testing.T) {
	t.Parallel()
	owner := appads.Access{Role: shared.RoleOwner, StoreActive: true, UserActive: true, Member: true}
	admin := owner
	admin.Role = shared.RoleAdmin
	for name, c := range map[string]struct {
		a    appads.Access
		want bool
	}{"owner": {owner, true}, "admin": {admin, false}, "suspended": {appads.Access{Role: shared.RoleOwner}, false}} {
		if got, err := NewCampaignsAccess(campaignsAccessStub{a: c.a}).MayConnect(t.Context(), shared.TenantID{1}, shared.UserID{2}); err != nil || got != c.want {
			t.Errorf("%s: %v, %v", name, got, err)
		}
	}
	boom := errors.New("boom")
	if _, err := NewCampaignsAccess(campaignsAccessStub{err: boom}).MayConnect(t.Context(), shared.TenantID{1}, shared.UserID{2}); !errors.Is(err, boom) {
		t.Errorf("a failing read = %v", err)
	}
}

func TestCampaignsStore_Facts(t *testing.T) {
	t.Parallel()
	zone := tenancy.TimeZone("America/Sao_Paulo")
	f, err := NewCampaignsStore(adsDefaultsStub{zone: zone}, adsPortalStub{}).Facts(t.Context())
	if err != nil || f.Slug != "alta-rpm" || !f.Published || f.Location.String() != "America/Sao_Paulo" {
		t.Errorf("facts = %+v, %v", f, err)
	}
	f, err = NewCampaignsStore(adsDefaultsStub{zone: zone}, nil).Facts(t.Context())
	if err != nil || f.Published {
		t.Errorf("no portal (the worker) = %+v, %v", f, err)
	}
}

type campaignsCatalogStub struct{}

func (campaignsCatalogStub) AdTargets(_ context.Context, items []shared.ItemID, _ []shared.KitID) ([]appcatalog.AdTarget, error) {
	return []appcatalog.AdTarget{{ID: shared.ID(items[0]), Name: "Banco", Published: true, Archived: true}}, nil
}

func TestCampaignsCatalog_PublishedAndArchivedOnly(t *testing.T) {
	t.Parallel()
	item := shared.ID{1}
	got, err := NewCampaignsCatalog(campaignsCatalogStub{}).Targets(t.Context(), []ads.Target{{Kind: ads.TargetItem, ID: item}})
	if err != nil || got[item] != (appcampaigns.TargetFacts{Published: true, Archived: true}) {
		t.Errorf("targets = %+v, %v", got, err)
	}
}

type orderNewsStub struct{ got appcampaigns.OrderConsent }

func (s *orderNewsStub) OpenFromOrder(_ context.Context, in appcampaigns.OrderConsent) error {
	s.got = in
	return nil
}

func TestOrderNews_PassesTheOrderAndTheWhatsApp(t *testing.T) {
	t.Parallel()
	stub := &orderNewsStub{}
	at := time.Date(2026, 12, 4, 12, 0, 0, 0, time.UTC)
	in := apporder.NewsConsent{Order: shared.OrderID{3}, Number: 231, Phone: "5592999990000", At: at}
	if err := NewOrderNews(stub).OpenFromOrder(t.Context(), in); err != nil {
		t.Fatal(err)
	}
	if stub.got != (appcampaigns.OrderConsent{Order: in.Order, Number: 231, Phone: in.Phone, At: at}) {
		t.Errorf("passed = %+v", stub.got)
	}
}
