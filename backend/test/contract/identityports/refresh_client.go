package identityports

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/bergsantana/encomendo/backend/internal/domain/identity"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// ClientRefreshHarness is a RefreshHarness that can also make client
// accounts, for the client families of ADR 0033.
type ClientRefreshHarness struct {
	RefreshHarness
	// NewClientAccount stores a client account and returns its id.
	NewClientAccount func(t *testing.T) shared.ClientAccountID
}

// clientLogin stores a client family with one storeless token.
func (h ClientRefreshHarness) clientLogin(t *testing.T) (identity.RefreshFamily, identity.RefreshToken) {
	t.Helper()
	fam, err := identity.NewClientRefreshFamily(identity.FamilyID(h.NewID()), h.NewClientAccount(t))
	if err != nil {
		t.Fatal(err)
	}
	tok := h.token(t, fam.ID, h.Now)
	tok.Tenant = shared.TenantID{}
	in(t, h.Tx, func(ctx context.Context) error {
		if err := h.Refresh.CreateClientFamily(ctx, fam); err != nil {
			return err
		}
		return h.Refresh.InsertRefreshToken(ctx, shared.AudienceClient, tok)
	})
	return fam, tok
}

// RunClientRefreshContract checks that the RefreshTokens port keeps the two
// audiences apart: each create takes only its own families, a token goes
// only into a family of its audience, and every lookup and change naming one
// audience finds and changes nothing of the other (security review of PR B).
func RunClientRefreshContract(t *testing.T, newHarness func(t *testing.T) ClientRefreshHarness) {
	t.Run("a client family reads back under its audience", func(t *testing.T) { clientRefreshReadBack(t, newHarness(t)) })
	t.Run("each create takes only its own audience", func(t *testing.T) { clientRefreshCreates(t, newHarness(t)) })
	t.Run("a client family needs an existing account", func(t *testing.T) { clientRefreshNeedsAccount(t, newHarness(t)) })
	t.Run("staff calls never touch a client family", func(t *testing.T) { clientRefreshApart(t, newHarness(t)) })
	t.Run("client calls never touch a staff family", func(t *testing.T) { staffRefreshApart(t, newHarness(t)) })
	t.Run("revoking an account's families touches no other", func(t *testing.T) { clientFamiliesRevoked(t, newHarness(t)) })
}

// clientFamiliesRevoked: RevokeClientFamilies revokes every family of the
// account and returns their access jtis, and leaves another account's and
// a staff family live (ADR 0034, "Excluir minha conta").
func clientFamiliesRevoked(t *testing.T, h ClientRefreshHarness) {
	mine, myTok := h.clientLogin(t)
	other, _ := h.clientLogin(t)
	staff, _ := h.login(t, h.account(t), h.Now)
	in(t, h.Tx, func(ctx context.Context) error {
		jtis, err := h.Refresh.RevokeClientFamilies(ctx, mine.ClientAccount, h.Now, h.Now.Add(-time.Hour))
		if err != nil {
			return err
		}
		if len(jtis) != 1 || jtis[0] != myTok.AccessJTI {
			t.Errorf("jtis = %v, want the account's token's %v", jtis, myTok.AccessJTI)
		}
		return nil
	})
	in(t, h.Tx, func(ctx context.Context) error {
		for name, f := range map[string]struct {
			aud     shared.Audience
			fam     identity.FamilyID
			revoked bool
		}{"the account's": {shared.AudienceClient, mine.ID, true}, "another account's": {shared.AudienceClient, other.ID, false},
			"a staff": {shared.AudienceBackoffice, staff.ID, false}} {
			got, err := h.Refresh.LockFamily(ctx, f.aud, f.fam)
			if err != nil || got.Revoked() != f.revoked {
				t.Errorf("%s family: revoked %v (err %v), want %v", name, got.Revoked(), err, f.revoked)
			}
		}
		return nil
	})
}

func clientRefreshReadBack(t *testing.T, h ClientRefreshHarness) {
	fam, tok := h.clientLogin(t)
	in(t, h.Tx, func(ctx context.Context) error {
		got, gotFam, err := h.Refresh.RefreshTokenByHash(ctx, shared.AudienceClient, tok.Hash)
		if err != nil || got.ID != tok.ID || !got.Tenant.IsZero() || gotFam.ID != fam.ID || gotFam.Audience() != shared.AudienceClient || gotFam.ClientAccount != fam.ClientAccount {
			t.Errorf("by hash = %+v, %+v, %v", got, gotFam, err)
		}
		if ok, err := h.Refresh.MarkRefreshTokenUsed(ctx, shared.AudienceClient, tok.ID, h.Now); err != nil || !ok {
			t.Errorf("MarkRefreshTokenUsed = %v, %v", ok, err)
		}
		jtis, err := h.Refresh.RevokeFamily(ctx, shared.AudienceClient, fam.ID, h.Now, h.Now.Add(-time.Hour))
		if err != nil || len(jtis) != 1 || jtis[0] != tok.AccessJTI {
			t.Errorf("RevokeFamily = %v, %v", jtis, err)
		}
		locked, err := h.Refresh.LockFamily(ctx, shared.AudienceClient, fam.ID)
		if err != nil || !locked.Revoked() {
			t.Errorf("LockFamily = %+v, %v", locked, err)
		}
		return nil
	})
}

func clientRefreshCreates(t *testing.T, h ClientRefreshHarness) {
	staff, _ := identity.NewRefreshFamily(identity.FamilyID(h.NewID()), h.account(t))
	client, _ := identity.NewClientRefreshFamily(identity.FamilyID(h.NewID()), h.NewClientAccount(t))
	for name, create := range map[string]func(ctx context.Context) error{
		"a staff family as a client one": func(ctx context.Context) error { return h.Refresh.CreateClientFamily(ctx, staff) },
		"a client family as a staff one": func(ctx context.Context) error { return h.Refresh.CreateFamily(ctx, client) },
	} {
		if err := h.Tx.WithinTx(context.Background(), create); err == nil {
			t.Errorf("%s was stored", name)
		}
	}
	fam, _ := h.clientLogin(t)
	stray := h.token(t, fam.ID, h.Now)
	stray.Tenant = shared.TenantID{}
	withStore := h.token(t, fam.ID, h.Now)
	for name, ins := range map[string]func(ctx context.Context) error{
		"a staff token in a client family": func(ctx context.Context) error {
			return h.Refresh.InsertRefreshToken(ctx, shared.AudienceBackoffice, stray)
		},
		"a client token that names a store": func(ctx context.Context) error {
			return h.Refresh.InsertRefreshToken(ctx, shared.AudienceClient, withStore)
		},
	} {
		if err := h.Tx.WithinTx(context.Background(), ins); err == nil {
			t.Errorf("%s was stored", name)
		}
	}
}

// clientRefreshNeedsAccount: a family names a stored account, as the
// foreign key of 0002_identity requires, so no login outlives its account
// or names one that never was.
func clientRefreshNeedsAccount(t *testing.T, h ClientRefreshHarness) {
	orphan, err := identity.NewClientRefreshFamily(identity.FamilyID(h.NewID()), shared.ClientAccountID(h.NewID()))
	if err != nil {
		t.Fatal(err)
	}
	err = h.Tx.WithinTx(context.Background(), func(ctx context.Context) error { return h.Refresh.CreateClientFamily(ctx, orphan) })
	if !errors.Is(err, shared.ErrInvalid) {
		t.Errorf("a family of no account: %v, want an error matching ErrInvalid", err)
	}
	in(t, h.Tx, func(ctx context.Context) error {
		if _, err := h.Refresh.LockFamily(ctx, shared.AudienceClient, orphan.ID); !errors.Is(err, shared.ErrNotFound) {
			t.Errorf("the refused family: %v, want ErrNotFound", err)
		}
		return nil
	})
}

// clientRefreshApart presents a client family's ids and hash to calls that
// name the staff audience, and checks nothing is found or changed.
func clientRefreshApart(t *testing.T, h ClientRefreshHarness) {
	fam, tok := h.clientLogin(t)
	succ := h.token(t, fam.ID, h.Now)
	succ.Tenant = shared.TenantID{}
	in(t, h.Tx, func(ctx context.Context) error { return h.Refresh.InsertRefreshToken(ctx, shared.AudienceClient, succ) })
	assertApart(t, h, shared.AudienceBackoffice, fam, tok, succ)
	in(t, h.Tx, func(ctx context.Context) error {
		got, err := h.Refresh.RefreshTokenByID(ctx, shared.AudienceClient, tok.ID)
		locked, lockErr := h.Refresh.LockFamily(ctx, shared.AudienceClient, fam.ID)
		if err != nil || lockErr != nil || !got.UsedAt.IsZero() || !got.SupersededAt.IsZero() || locked.Revoked() {
			t.Errorf("the client family changed: %+v, %+v (%v, %v)", got, locked, err, lockErr)
		}
		return nil
	})
}

func staffRefreshApart(t *testing.T, h ClientRefreshHarness) {
	fam, tok := h.login(t, h.account(t), h.Now)
	succ := h.token(t, fam.ID, h.Now)
	h.insert(t, succ)
	assertApart(t, h, shared.AudienceClient, fam, tok, succ)
	in(t, h.Tx, func(ctx context.Context) error {
		got, err := h.Refresh.RefreshTokenByID(ctx, shared.AudienceBackoffice, tok.ID)
		locked, lockErr := h.Refresh.LockFamily(ctx, shared.AudienceBackoffice, fam.ID)
		if err != nil || lockErr != nil || !got.UsedAt.IsZero() || !got.SupersededAt.IsZero() || locked.Revoked() {
			t.Errorf("the staff family changed: %+v, %+v (%v, %v)", got, locked, err, lockErr)
		}
		return nil
	})
}

// assertApart checks that calls naming aud see nothing of fam, a family of
// the other audience, with tokens tok and succ.
func assertApart(t *testing.T, h ClientRefreshHarness, aud shared.Audience, fam identity.RefreshFamily, tok, succ identity.RefreshToken) {
	t.Helper()
	in(t, h.Tx, func(ctx context.Context) error {
		if _, _, err := h.Refresh.RefreshTokenByHash(ctx, aud, tok.Hash); !errors.Is(err, shared.ErrNotFound) {
			t.Errorf("RefreshTokenByHash: %v, want ErrNotFound", err)
		}
		if _, err := h.Refresh.RefreshTokenByID(ctx, aud, tok.ID); !errors.Is(err, shared.ErrNotFound) {
			t.Errorf("RefreshTokenByID: %v, want ErrNotFound", err)
		}
		if _, err := h.Refresh.LockFamily(ctx, aud, fam.ID); !errors.Is(err, shared.ErrNotFound) {
			t.Errorf("LockFamily: %v, want ErrNotFound", err)
		}
		if ok, err := h.Refresh.MarkRefreshTokenUsed(ctx, aud, tok.ID, h.Now); ok || err != nil {
			t.Errorf("MarkRefreshTokenUsed = %v, %v; want false", ok, err)
		}
		if ok, err := h.Refresh.SupersedeRefreshToken(ctx, aud, succ.ID, h.Now); ok || err != nil {
			t.Errorf("SupersedeRefreshToken = %v, %v; want false", ok, err)
		}
		if err := h.Refresh.SetSuccessor(ctx, aud, tok.ID, succ.ID); err == nil {
			t.Error("SetSuccessor changed a token of the other audience")
		}
		if jtis, err := h.Refresh.RevokeFamily(ctx, aud, fam.ID, h.Now, h.Now.Add(-time.Hour)); err != nil || len(jtis) != 0 {
			t.Errorf("RevokeFamily = %v, %v; want nothing", jtis, err)
		}
		return nil
	})
}
