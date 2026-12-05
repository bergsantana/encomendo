//go:build integration

package postgres_test

import (
	"context"
	"testing"

	"github.com/bergsantana/encomendo/backend/internal/adapter/inproc"
	"github.com/bergsantana/encomendo/backend/internal/adapter/postgres"
	"github.com/bergsantana/encomendo/backend/internal/adapter/system"
	appbilling "github.com/bergsantana/encomendo/backend/internal/app/billing"
	appidentity "github.com/bergsantana/encomendo/backend/internal/app/identity"
	apptenancy "github.com/bergsantana/encomendo/backend/internal/app/tenancy"
	"github.com/bergsantana/encomendo/backend/internal/domain/billing"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// billingMailbox records the e-mails to the Dono.
type billingMailbox struct{ sent []appbilling.Notice }

func (m *billingMailbox) SendBillingNotice(_ context.Context, n appbilling.Notice) error {
	m.sent = append(m.sent, n)
	return nil
}

// TestBillingNotices_TheDonosOnce runs the e-mails to the Dono as
// cmd/worker wires them, on Postgres in the store's system scope: tenancy
// finds the store's owner (and no admin), the e-mail goes out once, and
// billing_notices keeps it, so a replay sends nothing (ADR 0049 section 11).
func TestBillingNotices_TheDonosOnce(t *testing.T) {
	t.Parallel()
	w := newStoreWorld(t)
	admin := w.seed.User()
	w.seed.Member(w.tenant, admin, shared.RoleAdmin)
	tenancy, err := apptenancy.NewNotices(apptenancy.Deps{
		Tenants: postgres.NewTenants(), Notices: postgres.NewMembers(), Members: postgres.NewMembers(),
		Users: inproc.NewTenancyUsers(appidentity.NewDirectory(postgres.NewUsers())), Tx: w.tx,
	})
	if err != nil {
		t.Fatal(err)
	}
	box := &billingMailbox{}
	n, err := appbilling.NewNotices(appbilling.NoticeDeps{
		Repo: postgres.NewBillingRepo(), Audience: inproc.NewOwnerRecipients(tenancy), Mail: box, Tx: w.tx,
		Clock: system.NewClock(), IDs: system.NewIDs(), AdminOrigin: "https://painel.encomendo.test",
	})
	if err != nil {
		t.Fatal(err)
	}
	var owner string
	if err := w.seed.DB().QueryRowContext(t.Context(), `SELECT email FROM users WHERE id = $1`, w.user.String()).Scan(&owner); err != nil {
		t.Fatal(err)
	}
	ends, err := shared.ParseCivilDate("2027-03-24")
	if err != nil {
		t.Fatal(err)
	}
	ctx := systemContext(t, w.tenant)
	for range 2 {
		if err := n.TrialStarted(ctx, billing.TrialStarted{EndsOn: ends}); err != nil {
			t.Fatal(err)
		}
	}
	if len(box.sent) != 1 || box.sent[0].To.String() != owner {
		t.Fatalf("sent %+v, want one e-mail to the owner %s", box.sent, owner)
	}
	var kept int
	if err := w.seed.DB().QueryRowContext(t.Context(), `SELECT count(*) FROM billing_notices
		WHERE tenant_id = $1 AND kind = 'trial_started' AND notice_date = '2027-03-24'`, w.tenant.String()).Scan(&kept); err != nil || kept != 1 {
		t.Errorf("billing_notices rows = %d, %v; want 1", kept, err)
	}
}
