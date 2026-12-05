package identity_test

import (
	"context"
	"errors"
	"testing"

	appidentity "github.com/bergsantana/encomendo/backend/internal/app/identity"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
	"github.com/bergsantana/encomendo/backend/internal/domain/tenancy"
)

// The unpaid-store rules of ADR 0049 section 8, the ADR 0022 amendment: an
// unpaid store stays selectable on login, refresh and switch, marked, so
// its Dono lands in it and can pay; a suspended one still never is.
// Invitations to an unpaid store are refused.

func unpaidIn(st appidentity.TenantSummary) appidentity.TenantSummary {
	st.Unpaid = true
	return st
}

func TestLogin_SelectsAnUnpaidStore(t *testing.T) {
	t.Parallel()

	t.Run("the only store", func(t *testing.T) {
		t.Parallel()
		h := newHarness(t)
		user := h.signUp(t, "ana@ex.com", "segredo-forte").Session.User.ID
		st := unpaidIn(h.store1("devendo"))
		h.members.Add(user, appidentity.Membership{Tenant: st, Role: shared.RoleOwner})

		res, err := h.svc.Login(context.Background(), appidentity.LoginInput{Email: "ana@ex.com", Password: "segredo-forte"})
		if err != nil {
			t.Fatal(err)
		}
		if res.Session.Tenant.ID != st.ID || !res.Session.Tenant.Unpaid || h.lastClaims(t).Principal.TenantID() != st.ID {
			t.Errorf("selected %+v; want the unpaid store, marked", res.Session.Tenant)
		}
		if len(res.Session.Memberships) != 1 || !res.Session.Memberships[0].Tenant.Unpaid {
			t.Errorf("memberships = %+v; the picker must mark the unpaid store", res.Session.Memberships)
		}
	})
	t.Run("a hint for it", func(t *testing.T) {
		t.Parallel()
		h := newHarness(t)
		user := h.signUp(t, "ana@ex.com", "segredo-forte").Session.User.ID
		owed, open := unpaidIn(h.store1("devendo")), h.store1("aberta")
		h.members.Add(user, appidentity.Membership{Tenant: owed, Role: shared.RoleOwner})
		h.members.Add(user, appidentity.Membership{Tenant: open, Role: shared.RoleOwner})

		res, err := h.svc.Login(context.Background(), appidentity.LoginInput{Email: "ana@ex.com", Password: "segredo-forte", TenantID: owed.ID})
		if err != nil {
			t.Fatal(err)
		}
		if res.Session.Tenant.ID != owed.ID {
			t.Errorf("selected %+v from a hint for an unpaid store, want it", res.Session.Tenant)
		}
	})
}

func TestRefresh_KeepsAStoreUnpaidMeanwhile(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	login, st := h.session(t)
	h.members.MarkUnpaid(st.ID)

	res, err := h.refresh(login.RefreshToken)
	if err != nil {
		t.Fatal(err)
	}
	if res.Session.Tenant.ID != st.ID || !res.Session.Tenant.Unpaid || h.lastClaims(t).Principal.TenantID() != st.ID {
		t.Errorf("the refreshed session is in %+v; want the unpaid store kept, marked", res.Session.Tenant)
	}
}

// Switching into an unpaid store works; the per-request check then lets
// only its Dono reach Configurações › Plano.
func TestSwitchTenant_EntersAnUnpaidStore(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	login, _ := h.session(t)
	owed := unpaidIn(h.store1("devendo"))
	h.members.Add(login.Session.User.ID, appidentity.Membership{Tenant: owed, Role: shared.RoleStaff})

	res, err := h.svc.SwitchTenant(context.Background(), appidentity.SwitchTenantInput{RefreshToken: login.RefreshToken, TenantID: owed.ID})
	if err != nil {
		t.Fatalf("switch into an unpaid store: %v", err)
	}
	if res.Session.Tenant.ID != owed.ID || !res.Session.Tenant.Unpaid || h.lastClaims(t).Principal.TenantID() != owed.ID {
		t.Errorf("switched to %+v; want the unpaid store, marked", res.Session.Tenant)
	}
}

func TestInvitation_RefusesAnUnpaidStore(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	token, st := h.invite(t, "novo@ex.com", shared.RoleStaff)
	// The invitation's store became unpaid after it was sent.
	h.invites.MarkUnpaid(st.ID)

	if _, err := h.svc.PreviewInvitation(context.Background(), token); !errors.Is(err, tenancy.ErrTenantUnpaid) {
		t.Errorf("preview = %v, want ErrTenantUnpaid", err)
	}
	if _, err := h.accept(token, "Bia", "segredo-forte"); !errors.Is(err, tenancy.ErrTenantUnpaid) {
		t.Errorf("accept = %v, want ErrTenantUnpaid", err)
	}
	if joins := h.invites.Joins(); len(joins) != 0 {
		t.Errorf("joined %v an unpaid store", joins)
	}
}
