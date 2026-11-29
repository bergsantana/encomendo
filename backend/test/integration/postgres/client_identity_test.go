//go:build integration

package postgres_test

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/bergsantana/encomendo/backend/internal/adapter/postgres"
	"github.com/bergsantana/encomendo/backend/internal/adapter/system"
	appshared "github.com/bergsantana/encomendo/backend/internal/app/shared"
	"github.com/bergsantana/encomendo/backend/internal/domain/identity"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
	"github.com/bergsantana/encomendo/backend/test/contract/identityports"
	"github.com/bergsantana/encomendo/backend/test/integration/pgtest"
)

// The client sign-in repositories of ADR 0033 against Postgres: the same
// contract suites the fakes pass, then what only two transactions in
// flight can show.

func clientHarness(t *testing.T) identityports.ClientHarness {
	return identityports.ClientHarness{
		Accounts: postgres.NewClientAccounts(system.NewIDs()), Codes: postgres.NewLoginCodes(),
		Tx:       postgres.NewTxManager(openApp(t)),
		NewEmail: func(*testing.T) string { return "c-" + suffix() + "@teste.encomendo.com.br" },
		NewID:    pgtest.NewID, Now: storeNow(),
	}
}

func clientRefreshHarness(t *testing.T) identityports.ClientRefreshHarness {
	s := env.Seeder(t)
	return identityports.ClientRefreshHarness{
		RefreshHarness:   refreshHarness(t),
		NewClientAccount: func(*testing.T) shared.ClientAccountID { return s.ClientAccount() },
	}
}

func TestClientAccounts_Contract(t *testing.T) {
	identityports.RunClientAccountsContract(t, clientHarness)
}

func TestLoginCodes_Contract(t *testing.T) { identityports.RunLoginCodesContract(t, clientHarness) }

func TestClientRefresh_Contract(t *testing.T) {
	identityports.RunClientRefreshContract(t, clientRefreshHarness)
}

// ipPseudonym is a client IP pseudonym in the form client_login_attempts
// checks.
func ipPseudonym(name string) string {
	sum := sha256.Sum256([]byte(name))
	return fmt.Sprintf("%x", sum)
}

func storedCode(t *testing.T, h identityports.ClientHarness, email identity.Email) identity.ClientLoginCode {
	t.Helper()
	var hash identity.CodeHash
	id := h.NewID()
	copy(hash[:], id[:])
	c, err := identity.NewClientLoginCode(identity.LoginCodeID(h.NewID()), email, hash, h.Now)
	if err != nil {
		t.Fatal(err)
	}
	if err := h.Tx.WithinTx(context.Background(), func(ctx context.Context) error { return h.Codes.Insert(ctx, c) }); err != nil {
		t.Fatal(err)
	}
	return c
}

func newClientEmail(t *testing.T, h identityports.ClientHarness) identity.Email {
	t.Helper()
	e, err := identity.ParseClientEmail(h.NewEmail(t))
	if err != nil {
		t.Fatal(err)
	}
	return e
}

// TestLoginCodes_LockNewestWaitsForTheFirst: the second verification of an
// email waits on the advisory lock until the first commits, and then reads
// the wrong try the first counted, so two verifications never read the
// budgets at once (security review of 7.6). The lock is the email's, in any
// case, not the code row's: a code inserted meanwhile changes nothing.
func TestLoginCodes_LockNewestWaitsForTheFirst(t *testing.T) {
	t.Parallel()
	h := clientHarness(t)
	s := env.Seeder(t)
	email := newClientEmail(t, h)
	code := storedCode(t, h, email)
	upper, err := identity.ParseClientEmail(strings.ToUpper(email.String()))
	if err != nil {
		t.Fatal(err)
	}

	locked := make(chan struct{})
	second := make(chan identity.ClientLoginCode, 1)
	secondErr := make(chan error, 1)
	go func() {
		<-locked
		var got identity.ClientLoginCode
		err := h.Tx.WithinTx(context.Background(), func(ctx context.Context) error {
			var err error
			got, err = h.Codes.LockNewest(ctx, upper) // waits for the first transaction
			return err
		})
		secondErr <- err
		second <- got
	}()

	err = h.Tx.WithinTx(context.Background(), func(ctx context.Context) error {
		if _, err := h.Codes.LockNewest(ctx, email); err != nil {
			return err
		}
		close(locked)
		waitForLockWaiter(t, s, "pg_advisory_xact_lock")
		ok, err := h.Codes.AddWrongAttempt(ctx, code.ID, ipPseudonym("a"), h.Now)
		if err != nil || !ok {
			t.Errorf("AddWrongAttempt = %v, %v", ok, err)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := <-secondErr; err != nil {
		t.Fatalf("the second LockNewest: %v", err)
	}
	if got := <-second; got.ID != code.ID || got.Attempts != 1 {
		t.Errorf("the second read %+v; want the code with the first's wrong try counted", got)
	}
}

// TestLoginCodes_LockIsPerEmail: another email's verification does not
// wait.
func TestLoginCodes_LockIsPerEmail(t *testing.T) {
	t.Parallel()
	h := clientHarness(t)
	email, other := newClientEmail(t, h), newClientEmail(t, h)
	storedCode(t, h, other)
	err := h.Tx.WithinTx(context.Background(), func(ctx context.Context) error {
		if _, err := h.Codes.LockNewest(ctx, email); !errors.Is(err, shared.ErrNotFound) {
			t.Errorf("LockNewest of an email with no code: %v", err)
		}
		done := make(chan error, 1)
		go func() {
			done <- h.Tx.WithinTx(context.Background(), func(ctx context.Context) error {
				_, err := h.Codes.LockNewest(ctx, other)
				return err
			})
		}()
		select {
		case err := <-done:
			return err
		case <-time.After(3 * time.Second):
			t.Error("another email's LockNewest waited for this one's lock")
			return nil
		}
	})
	if err != nil {
		t.Fatal(err)
	}
}

// TestLoginCodes_AttemptsNeverPassFive: the sixth wrong try records no
// attempt row either, so the budgets never count a try the code refused.
func TestLoginCodes_AttemptsNeverPassFive(t *testing.T) {
	t.Parallel()
	h := clientHarness(t)
	email := newClientEmail(t, h)
	code := storedCode(t, h, email)
	ip := ipPseudonym("b")
	err := h.Tx.WithinTx(context.Background(), func(ctx context.Context) error {
		for range identity.MaxLoginAttempts + 2 {
			if _, err := h.Codes.AddWrongAttempt(ctx, code.ID, ip, h.Now); err != nil {
				return err
			}
		}
		fromIP, total, err := h.Codes.WrongAttemptsSince(ctx, email, ip, h.Now.Add(-time.Hour))
		if err != nil || fromIP != identity.MaxLoginAttempts || total != identity.MaxLoginAttempts {
			t.Errorf("attempts = %d from the IP, %d in all, %v; want %d each", fromIP, total, err, identity.MaxLoginAttempts)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

// TestLoginCodes_LockNewestRefusesANonASCIIEmail: its lock key would not
// fold as citext does, so only an ASCII email may be locked.
func TestLoginCodes_LockNewestRefusesANonASCIIEmail(t *testing.T) {
	t.Parallel()
	h := clientHarness(t)
	email, err := identity.ParseEmail("josé-" + suffix() + "@teste.encomendo.com.br")
	if err != nil {
		t.Fatal(err)
	}
	err = h.Tx.WithinTx(context.Background(), func(ctx context.Context) error {
		_, err := h.Codes.LockNewest(ctx, email)
		return err
	})
	if err == nil || errors.Is(err, shared.ErrNotFound) || errors.Is(err, shared.ErrInvalid) {
		t.Errorf("LockNewest of a non-ASCII email: %v; want a server error", err)
	}
}

// TestClientRepositories_WorkInEveryScopeButTheStore: the client tables are
// global, and 0021's fence shuts out only the store page scope; the client
// principal's own scope ("Seu nome"), a staff scope, a user or a tenant
// alone, and the worker all read and write them.
func TestClientRepositories_WorkInEveryScopeButTheStore(t *testing.T) {
	t.Parallel()
	h := clientHarness(t)
	s := env.Seeder(t)
	user := s.User()
	tenant := s.Tenant(user)
	for name, scope := range map[string]appshared.Scope{
		"zero":          {},
		"client":        {ClientAccountID: shared.ClientAccountID(h.NewID())},
		"staff":         {TenantID: tenant, UserID: user},
		"user alone":    {UserID: user},
		"tenant alone":  {TenantID: tenant},
		"system worker": {TenantID: tenant, System: true},
	} {
		t.Run(name, func(t *testing.T) {
			email := newClientEmail(t, h)
			a, err := identity.NewClientAccount(shared.ClientAccountID(h.NewID()), "")
			if err != nil {
				t.Fatal(err)
			}
			byEmail, _ := identity.NewEmailIdentity(a.ID(), email)
			code, _ := identity.NewClientLoginCode(identity.LoginCodeID(h.NewID()), email, identity.CodeHash{1}, h.Now)
			err = h.Tx.WithinTx(appshared.WithScope(context.Background(), scope), func(ctx context.Context) error {
				if err := h.Accounts.Insert(ctx, a); err != nil {
					return err
				}
				if err := h.Accounts.AddIdentity(ctx, byEmail); err != nil {
					return err
				}
				if got, err := h.Accounts.ByEmail(ctx, email); err != nil || got.ID() != a.ID() {
					t.Errorf("ByEmail = %v, %v", got, err)
				}
				if err := h.Codes.Insert(ctx, code); err != nil {
					return err
				}
				if ok, err := h.Codes.AddWrongAttempt(ctx, code.ID, ipPseudonym("c"), h.Now); err != nil || !ok {
					t.Errorf("AddWrongAttempt = %v, %v", ok, err)
				}
				_, err := h.Codes.LockNewest(ctx, email)
				return err
			})
			if err != nil {
				t.Errorf("scope %+v: %v", scope, err)
			}
		})
	}
}
