package inproc_test

import (
	"context"
	"errors"
	"testing"

	"github.com/bergsantana/encomendo/backend/internal/adapter/inproc"
	apptenancy "github.com/bergsantana/encomendo/backend/internal/app/tenancy"
	"github.com/bergsantana/encomendo/backend/internal/domain/identity"
)

type tenancyNotices struct {
	aud apptenancy.Audience
	err error
}

func (n tenancyNotices) StoreOrderAudience(context.Context) (apptenancy.Audience, error) {
	return n.aud, n.err
}

func (n tenancyNotices) NewLeadAudience(context.Context) (apptenancy.Audience, error) {
	return n.aud, n.err
}

func (n tenancyNotices) OwnerAudience(context.Context) (apptenancy.Audience, error) {
	return n.aud, n.err
}

func TestOwnerRecipients_MapsTheAudienceAndPassesErrorsThrough(t *testing.T) {
	t.Parallel()
	email, err := identity.ParseEmail("dona@alta.com")
	if err != nil {
		t.Fatal(err)
	}
	got, err := inproc.NewOwnerRecipients(tenancyNotices{aud: apptenancy.Audience{
		StoreName: "Alta RPM", Recipients: []apptenancy.Recipient{{Email: email}},
	}}).OwnerAudience(context.Background())
	if err != nil || got.StoreName != "Alta RPM" || len(got.Recipients) != 1 || got.Recipients[0] != email {
		t.Errorf("audience = %+v, %v", got, err)
	}
	boom := errors.New("boom")
	if _, err := inproc.NewOwnerRecipients(tenancyNotices{err: boom}).OwnerAudience(context.Background()); !errors.Is(err, boom) {
		t.Errorf("err = %v, want the tenancy error", err)
	}
}

func TestLeadRecipients_MapsTheAudienceAndPassesErrorsThrough(t *testing.T) {
	t.Parallel()
	email, err := identity.ParseEmail("dona@alta.com")
	if err != nil {
		t.Fatal(err)
	}
	got, err := inproc.NewLeadRecipients(tenancyNotices{aud: apptenancy.Audience{
		StoreName: "Alta RPM", Recipients: []apptenancy.Recipient{{Email: email}},
	}}).NewLeadAudience(context.Background())
	if err != nil || got.StoreName != "Alta RPM" || len(got.Recipients) != 1 || got.Recipients[0] != email {
		t.Errorf("audience = %+v, %v", got, err)
	}
	boom := errors.New("boom")
	if _, err := inproc.NewLeadRecipients(tenancyNotices{err: boom}).NewLeadAudience(context.Background()); !errors.Is(err, boom) {
		t.Errorf("err = %v, want the tenancy error", err)
	}
}

func TestStaffRecipients_MapsTheAudienceAndPassesErrorsThrough(t *testing.T) {
	t.Parallel()
	email, err := identity.ParseEmail("dona@alta.com")
	if err != nil {
		t.Fatal(err)
	}
	port := inproc.NewStaffRecipients(tenancyNotices{aud: apptenancy.Audience{
		StoreName: "Alta RPM", Recipients: []apptenancy.Recipient{{Email: email}},
	}})
	got, err := port.StoreOrderAudience(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if got.StoreName != "Alta RPM" || len(got.Recipients) != 1 ||
		got.Recipients[0].Email != email {
		t.Errorf("audience = %+v", got)
	}

	empty, err := inproc.NewStaffRecipients(tenancyNotices{aud: apptenancy.Audience{StoreName: "Alta RPM"}}).StoreOrderAudience(context.Background())
	if err != nil || empty.StoreName != "Alta RPM" || len(empty.Recipients) != 0 {
		t.Errorf("no recipients: %+v, %v", empty, err)
	}

	boom := errors.New("boom")
	if _, err := inproc.NewStaffRecipients(tenancyNotices{err: boom}).StoreOrderAudience(context.Background()); !errors.Is(err, boom) {
		t.Errorf("err = %v, want the tenancy error", err)
	}
}
