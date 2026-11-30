package identity_test

import (
	"context"
	"errors"
	"slices"
	"testing"

	"github.com/bergsantana/encomendo/backend/internal/app/shared/authz"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

func TestDeleteClientAccount_EndsEverySessionAndRemovesTheAccount(t *testing.T) {
	t.Parallel()
	c := newClientHarness(t)
	phone := c.signInByCode(t, "cliente@ex.com")
	laptop := c.signInByCode(t, "cliente@ex.com")
	account := phone.Account.ID
	if laptop.Account.ID != account {
		t.Fatal("two sign-ins with one email made two accounts")
	}
	callerJTI := c.ids.NewID()
	if err := c.client.DeleteClientAccount(clientCtx(t, account), callerJTI); err != nil {
		t.Fatal(err)
	}
	if accts := c.accounts.Accounts(); len(accts) != 0 {
		t.Errorf("accounts left = %+v, want none", accts)
	}
	for _, s := range []struct {
		name string
		tok  string
	}{{"phone", phone.Refresh.Reveal()}, {"laptop", laptop.Refresh.Reveal()}} {
		tok := c.storedToken(t, s.tok)
		if f, ok := c.store.Family(tok.Family); !ok || !f.Revoked() {
			t.Errorf("the %s's family is still live", s.name)
		}
	}
	denied := c.deny.JTIs()
	if !slices.Contains(denied, callerJTI) || len(denied) < 3 {
		t.Errorf("denied jtis = %v, want both devices' recent tokens and the caller's own", denied)
	}
	for _, d := range c.deny.Denied() {
		if d.CtxErr != nil {
			t.Errorf("Deny ran on a cancelled context: %v", d.CtxErr)
		}
	}
	if err := c.client.DeleteClientAccount(clientCtx(t, account), shared.ID{}); !errors.Is(err, shared.ErrUnauthenticated) {
		t.Errorf("deleting again: err = %v, want ErrUnauthenticated", err)
	}
}

func TestDeleteClientAccount_OnlyTheClientItself(t *testing.T) {
	t.Parallel()
	c := newClientHarness(t)
	c.signInByCode(t, "cliente@ex.com")
	staff, err := shared.NewBackofficePrincipal(shared.UserID(c.ids.NewID()), shared.TenantID{}, "")
	if err != nil {
		t.Fatal(err)
	}
	for name, tc := range map[string]struct {
		ctx  context.Context
		want error
	}{
		"nobody": {context.Background(), shared.ErrUnauthenticated},
		"staff":  {authz.WithPrincipal(context.Background(), staff), shared.ErrForbidden},
	} {
		if err := c.client.DeleteClientAccount(tc.ctx, shared.ID{}); !errors.Is(err, tc.want) {
			t.Errorf("as %s: err = %v, want %v", name, err, tc.want)
		}
	}
	if len(c.accounts.Accounts()) != 1 || len(c.deny.Denied()) != 0 {
		t.Error("a refused call deleted an account or denied a token")
	}
}

func TestDeleteClientAccount_AFailureLeavesTheSessionsAlone(t *testing.T) {
	t.Parallel()
	c := newClientHarness(t)
	s := c.signInByCode(t, "cliente@ex.com")
	c.accounts.Fail("Delete", errors.New("store down"))
	if err := c.client.DeleteClientAccount(clientCtx(t, s.Account.ID), c.ids.NewID()); err == nil {
		t.Fatal("err = nil, want the store's failure")
	}
	tok := c.storedToken(t, s.Refresh.Reveal())
	if f, ok := c.store.Family(tok.Family); !ok || f.Revoked() {
		t.Error("the failed deletion revoked the session")
	}
	if len(c.accounts.Accounts()) != 1 || len(c.deny.Denied()) != 0 {
		t.Error("the failed deletion removed the account or denied a token")
	}
}
