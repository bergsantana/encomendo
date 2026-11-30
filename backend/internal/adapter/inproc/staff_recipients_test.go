package inproc_test

import (
	"context"
	"errors"
	"testing"

	"github.com/bergsantana/encomendo/backend/internal/adapter/inproc"
	apptenancy "github.com/bergsantana/encomendo/backend/internal/app/tenancy"
	"github.com/bergsantana/encomendo/backend/internal/domain/identity"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

type tenancyNotices struct {
	aud apptenancy.Audience
	err error
}

func (n tenancyNotices) StoreOrderAudience(context.Context) (apptenancy.Audience, error) {
	return n.aud, n.err
}

func TestStaffRecipients_MapsTheAudienceAndPassesErrorsThrough(t *testing.T) {
	t.Parallel()
	email, err := identity.ParseEmail("dona@alta.com")
	if err != nil {
		t.Fatal(err)
	}
	user := shared.UserID{1}
	port := inproc.NewStaffRecipients(tenancyNotices{aud: apptenancy.Audience{
		StoreName: "Alta RPM", Recipients: []apptenancy.Recipient{{User: user, Name: "Dona", Email: email}},
	}})
	got, err := port.StoreOrderAudience(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if got.StoreName != "Alta RPM" || len(got.Recipients) != 1 ||
		got.Recipients[0].User != user || got.Recipients[0].Name != "Dona" || got.Recipients[0].Email != email {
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
