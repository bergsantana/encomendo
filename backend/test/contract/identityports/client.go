package identityports

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	appidentity "github.com/bergsantana/encomendo/backend/internal/app/identity"
	appshared "github.com/bergsantana/encomendo/backend/internal/app/shared"
	"github.com/bergsantana/encomendo/backend/internal/domain/identity"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// ClientHarness is a ClientAccounts and a LoginCodes port with the
// TxManager they run in (ADR 0033). Each harness starts with no row the
// suite could collide with; for Postgres, NewEmail uses a fresh suffix.
type ClientHarness struct {
	Accounts appidentity.ClientAccounts
	Codes    appidentity.LoginCodes
	Tx       appshared.TxManager
	// NewEmail returns an ASCII address no identity or code uses yet, in
	// lower case.
	NewEmail func(t *testing.T) string
	NewID    func() shared.ID
	// Now is a recent time at the store's precision.
	Now time.Time
}

// Two client IP pseudonyms, in the form ratelimit.Pseudonyms.IP gives them
// and client_login_attempts checks: 64 hex digits.
const (
	ipA = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	ipB = "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"
)

func (h ClientHarness) email(t *testing.T) identity.Email {
	t.Helper()
	e, err := identity.ParseEmail(h.NewEmail(t))
	if err != nil {
		t.Fatal(err)
	}
	return e
}

// account stores a new account with an email identity and returns both.
func (h ClientHarness) account(t *testing.T) (*identity.ClientAccount, identity.Email) {
	t.Helper()
	a, err := identity.NewClientAccount(shared.ClientAccountID(h.NewID()), "")
	if err != nil {
		t.Fatal(err)
	}
	email := h.email(t)
	byEmail, err := identity.NewEmailIdentity(a.ID(), email)
	if err != nil {
		t.Fatal(err)
	}
	in(t, h.Tx, func(ctx context.Context) error {
		if err := h.Accounts.Insert(ctx, a); err != nil {
			return err
		}
		return h.Accounts.AddIdentity(ctx, byEmail)
	})
	return a, email
}

// storeScope is a store page scope, which 0021's fence keeps out of the
// client tables.
func storeScope(h ClientHarness) context.Context {
	return appshared.WithScope(context.Background(), appshared.Scope{TenantID: shared.TenantID(h.NewID()), Store: true})
}

// RunClientAccountsContract checks the ClientAccounts port: accounts by id,
// email in any case and Google sub; one identity per email or sub;
// optimistic renames; the store page fence; and refusal outside a
// transaction.
func RunClientAccountsContract(t *testing.T, newHarness func(t *testing.T) ClientHarness) {
	t.Run("an account reads back by id, email in any case and Google sub", func(t *testing.T) { accountsReadBack(t, newHarness(t)) })
	t.Run("an email or a sub belongs to one identity", func(t *testing.T) { accountsUnique(t, newHarness(t)) })
	t.Run("renames are optimistic", func(t *testing.T) { accountsUpdate(t, newHarness(t)) })
	t.Run("unknown accounts are not found", func(t *testing.T) { accountsNotFound(t, newHarness(t)) })
	t.Run("a store page scope sees and writes nothing", func(t *testing.T) { accountsFenced(t, newHarness(t)) })
	t.Run("needs a transaction", func(t *testing.T) { accountsNeedTx(t, newHarness(t)) })
	t.Run("an account deletes itself, in its own scope", func(t *testing.T) { accountsDelete(t, newHarness(t)) })
	t.Run("an account deletes only itself and its own codes", func(t *testing.T) { accountsDeleteOnlyItsOwn(t, newHarness(t)) })
}

// clientScope is the client area's scope of account: no store, no user.
func clientScope(account shared.ClientAccountID) context.Context {
	return appshared.WithScope(context.Background(), appshared.Scope{ClientAccountID: account})
}

// accountsDelete: Delete removes the account and its identities in the
// account's own scope, leaves another account alone, and finds nothing the
// second time (ADR 0034).
func accountsDelete(t *testing.T, h ClientHarness) {
	a, email := h.account(t)
	b, other := h.account(t)
	if err := h.Tx.WithinTx(clientScope(a.ID()), func(ctx context.Context) error { return h.Accounts.Delete(ctx, a.ID()) }); err != nil {
		t.Fatalf("delete in its own scope: %v", err)
	}
	in(t, h.Tx, func(ctx context.Context) error {
		if _, err := h.Accounts.ByID(ctx, a.ID()); !errors.Is(err, shared.ErrNotFound) {
			t.Errorf("ByID of the deleted account: %v, want ErrNotFound", err)
		}
		if _, err := h.Accounts.ByEmail(ctx, email); !errors.Is(err, shared.ErrNotFound) {
			t.Errorf("ByEmail of the deleted account: %v, want ErrNotFound", err)
		}
		if got, err := h.Accounts.ByEmail(ctx, other); err != nil || got.ID() != b.ID() {
			t.Errorf("the other account: %v (err %v), want it kept", got, err)
		}
		return nil
	})
	err := h.Tx.WithinTx(clientScope(a.ID()), func(ctx context.Context) error { return h.Accounts.Delete(ctx, a.ID()) })
	if !errors.Is(err, shared.ErrNotFound) {
		t.Errorf("deleting again: %v, want ErrNotFound", err)
	}
}

// accountsDeleteOnlyItsOwn: an account's scope never deletes another
// account, and deleting an account takes its login codes and no other's.
func accountsDeleteOnlyItsOwn(t *testing.T, h ClientHarness) {
	a, mine := h.account(t)
	b, other := h.account(t)
	h.code(t, mine, h.Now) // stored by the helper
	h.code(t, other, h.Now)
	err := h.Tx.WithinTx(clientScope(a.ID()), func(ctx context.Context) error { return h.Accounts.Delete(ctx, b.ID()) })
	if !errors.Is(err, shared.ErrForbidden) {
		t.Errorf("deleting another account from a's scope: %v, want ErrForbidden", err)
	}
	if err := h.Tx.WithinTx(clientScope(a.ID()), func(ctx context.Context) error { return h.Accounts.Delete(ctx, a.ID()) }); err != nil {
		t.Fatal(err)
	}
	in(t, h.Tx, func(ctx context.Context) error {
		if _, err := h.Accounts.ByID(ctx, b.ID()); err != nil {
			t.Errorf("the other account after a's deletion: %v, want it kept", err)
		}
		if _, err := h.Codes.LockNewest(ctx, mine); !errors.Is(err, shared.ErrNotFound) {
			t.Errorf("the deleted account's code: %v, want ErrNotFound", err)
		}
		if _, err := h.Codes.LockNewest(ctx, other); err != nil {
			t.Errorf("the other account's code: %v, want it kept", err)
		}
		return nil
	})
}

func accountsReadBack(t *testing.T, h ClientHarness) {
	a, email := h.account(t)
	byGoogle, _ := identity.NewGoogleIdentity(a.ID(), "sub-"+h.NewID().String())
	second := h.email(t)
	bySecond, _ := identity.NewEmailIdentity(a.ID(), second)
	in(t, h.Tx, func(ctx context.Context) error {
		if err := h.Accounts.AddIdentity(ctx, byGoogle); err != nil {
			return err
		}
		return h.Accounts.AddIdentity(ctx, bySecond)
	})
	upper, _ := identity.ParseEmail(strings.ToUpper(email.String()))
	in(t, h.Tx, func(ctx context.Context) error {
		for name, read := range map[string]func() (*identity.ClientAccount, error){
			"id":    func() (*identity.ClientAccount, error) { return h.Accounts.ByID(ctx, a.ID()) },
			"email": func() (*identity.ClientAccount, error) { return h.Accounts.ByEmail(ctx, upper) },
			"sub":   func() (*identity.ClientAccount, error) { return h.Accounts.ByGoogleSub(ctx, byGoogle.GoogleSub()) },
		} {
			if got, err := read(); err != nil || got.ID() != a.ID() || got.Version() != 1 || got.Name() != "" {
				t.Errorf("by %s = %+v, %v", name, got, err)
			}
		}
		ids, err := h.Accounts.Identities(ctx, a.ID())
		wantEmails := []string{email.Key(), second.Key()}
		slices.Sort(wantEmails)
		if err != nil || len(ids) != 3 || ids[0].Email().Key() != wantEmails[0] || ids[1].Email().Key() != wantEmails[1] ||
			ids[2].Kind() != identity.ByGoogle || ids[2].GoogleSub() != byGoogle.GoogleSub() {
			t.Errorf("Identities = %+v, %v; want the emails by key, then Google", ids, err)
		}
		return nil
	})
}

func accountsUnique(t *testing.T, h ClientHarness) {
	a, email := h.account(t)
	b, _ := h.account(t)
	sub := "sub-" + h.NewID().String()
	byGoogle, _ := identity.NewGoogleIdentity(a.ID(), sub)
	in(t, h.Tx, func(ctx context.Context) error { return h.Accounts.AddIdentity(ctx, byGoogle) })
	upper, _ := identity.ParseEmail(strings.ToUpper(email.String()))
	sameEmail, _ := identity.NewEmailIdentity(b.ID(), upper)
	sameSub, _ := identity.NewGoogleIdentity(b.ID(), sub)
	for name, i := range map[string]identity.ClientIdentity{"email in another case": sameEmail, "sub": sameSub} {
		err := h.Tx.WithinTx(context.Background(), func(ctx context.Context) error { return h.Accounts.AddIdentity(ctx, i) })
		if !errors.Is(err, shared.ErrConflict) {
			t.Errorf("a taken %s: %v, want ErrConflict", name, err)
		}
	}
	orphan, _ := identity.NewEmailIdentity(shared.ClientAccountID(h.NewID()), h.email(t))
	if err := h.Tx.WithinTx(context.Background(), func(ctx context.Context) error { return h.Accounts.AddIdentity(ctx, orphan) }); err == nil {
		t.Error("an identity of no account was stored")
	}
}

func accountsUpdate(t *testing.T, h ClientHarness) {
	a, _ := h.account(t)
	if err := a.Rename("Bruno"); err != nil {
		t.Fatal(err)
	}
	in(t, h.Tx, func(ctx context.Context) error { return h.Accounts.Update(ctx, a) })
	in(t, h.Tx, func(ctx context.Context) error {
		got, err := h.Accounts.ByID(ctx, a.ID())
		if err != nil || got.Name() != "Bruno" || got.Version() != 2 {
			t.Errorf("after the rename = %+v, %v", got, err)
		}
		if err := h.Accounts.Update(ctx, a); !errors.Is(err, shared.ErrVersionConflict) {
			t.Errorf("a stale rename: %v, want ErrVersionConflict", err)
		}
		if err := got.Rename(""); err != nil {
			return err
		}
		return h.Accounts.Update(ctx, got)
	})
	in(t, h.Tx, func(ctx context.Context) error {
		if got, err := h.Accounts.ByID(ctx, a.ID()); err != nil || got.Name() != "" || got.Version() != 3 {
			t.Errorf("after clearing = %+v, %v", got, err)
		}
		return nil
	})
}

func accountsNotFound(t *testing.T, h ClientHarness) {
	in(t, h.Tx, func(ctx context.Context) error {
		if _, err := h.Accounts.ByID(ctx, shared.ClientAccountID(h.NewID())); !errors.Is(err, shared.ErrNotFound) {
			t.Errorf("ByID: %v", err)
		}
		if _, err := h.Accounts.ByEmail(ctx, h.email(t)); !errors.Is(err, shared.ErrNotFound) {
			t.Errorf("ByEmail: %v", err)
		}
		if _, err := h.Accounts.ByGoogleSub(ctx, "nobody"); !errors.Is(err, shared.ErrNotFound) {
			t.Errorf("ByGoogleSub: %v", err)
		}
		if ids, err := h.Accounts.Identities(ctx, shared.ClientAccountID(h.NewID())); err != nil || ids == nil || len(ids) != 0 {
			t.Errorf("Identities = %v, %v; want an empty list", ids, err)
		}
		return nil
	})
}

func accountsFenced(t *testing.T, h ClientHarness) {
	a, email := h.account(t)
	err := h.Tx.WithinTx(storeScope(h), func(ctx context.Context) error {
		if _, err := h.Accounts.ByID(ctx, a.ID()); !errors.Is(err, shared.ErrNotFound) {
			t.Errorf("ByID in a store scope: %v", err)
		}
		if _, err := h.Accounts.ByEmail(ctx, email); !errors.Is(err, shared.ErrNotFound) {
			t.Errorf("ByEmail in a store scope: %v", err)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	fresh, _ := identity.NewClientAccount(shared.ClientAccountID(h.NewID()), "")
	err = h.Tx.WithinTx(storeScope(h), func(ctx context.Context) error { return h.Accounts.Insert(ctx, fresh) })
	if err == nil {
		t.Error("a store scope inserted a client account")
	}
}

func accountsNeedTx(t *testing.T, h ClientHarness) {
	if _, err := h.Accounts.ByID(context.Background(), shared.ClientAccountID(h.NewID())); !errors.Is(err, appshared.ErrNoTransaction) {
		t.Errorf("outside a transaction: %v", err)
	}
}

// RunLoginCodesContract checks the LoginCodes port: the newest code of an
// email in any case, conditional counting and use, the two budgets, the
// store page fence, and refusal outside a transaction.
func RunLoginCodesContract(t *testing.T, newHarness func(t *testing.T) ClientHarness) {
	t.Run("the newest code of an email, in any case", func(t *testing.T) { codesNewest(t, newHarness(t)) })
	t.Run("wrong tries count up to the limit", func(t *testing.T) { codesWrong(t, newHarness(t)) })
	t.Run("using a code is conditional", func(t *testing.T) { codesUse(t, newHarness(t)) })
	t.Run("the budgets count per IP and per email", func(t *testing.T) { codesBudgets(t, newHarness(t)) })
	t.Run("a store page scope sees and writes nothing", func(t *testing.T) { codesFenced(t, newHarness(t)) })
	t.Run("needs a transaction", func(t *testing.T) { codesNeedTx(t, newHarness(t)) })
}

func (h ClientHarness) code(t *testing.T, email identity.Email, created time.Time) identity.ClientLoginCode {
	t.Helper()
	var hash identity.CodeHash
	id := h.NewID()
	copy(hash[:], id[:])
	copy(hash[16:], h.NewID().String())
	c, err := identity.NewClientLoginCode(identity.LoginCodeID(h.NewID()), email, hash, created)
	if err != nil {
		t.Fatal(err)
	}
	in(t, h.Tx, func(ctx context.Context) error { return h.Codes.Insert(ctx, c) })
	return c
}

func codesNewest(t *testing.T, h ClientHarness) {
	email := h.email(t)
	h.code(t, email, h.Now)
	newer := h.code(t, email, h.Now.Add(time.Second))
	h.code(t, h.email(t), h.Now.Add(time.Minute)) // another email's
	upper, _ := identity.ParseEmail(strings.ToUpper(email.String()))
	in(t, h.Tx, func(ctx context.Context) error {
		got, err := h.Codes.LockNewest(ctx, upper)
		if err != nil || got.ID != newer.ID || got.Hash != newer.Hash || !got.ExpiresAt.Equal(newer.ExpiresAt) || got.Attempts != 0 || !got.UsedAt.IsZero() {
			t.Errorf("LockNewest = %+v, %v; want %+v", got, err, newer)
		}
		if _, err := h.Codes.LockNewest(ctx, h.email(t)); !errors.Is(err, shared.ErrNotFound) {
			t.Errorf("an email with no code: %v", err)
		}
		return nil
	})
}

func codesWrong(t *testing.T, h ClientHarness) {
	email := h.email(t)
	c := h.code(t, email, h.Now)
	in(t, h.Tx, func(ctx context.Context) error {
		for i := range identity.MaxLoginAttempts + 1 {
			want := i < identity.MaxLoginAttempts
			if ok, err := h.Codes.AddWrongAttempt(ctx, c.ID, ipA, h.Now); err != nil || ok != want {
				t.Errorf("wrong try #%d = %v, %v; want %v", i+1, ok, err, want)
			}
		}
		got, err := h.Codes.LockNewest(ctx, email)
		if err != nil || got.Attempts != identity.MaxLoginAttempts {
			t.Errorf("after the tries: %+v, %v", got, err)
		}
		if ok, err := h.Codes.MarkUsed(ctx, c.ID, h.Now); err != nil || ok {
			t.Errorf("using a code with five wrong tries = %v, %v; want false", ok, err)
		}
		return nil
	})
}

func codesUse(t *testing.T, h ClientHarness) {
	email := h.email(t)
	c := h.code(t, email, h.Now)
	expired := h.code(t, h.email(t), h.Now.Add(-identity.LoginCodeLifetime))
	in(t, h.Tx, func(ctx context.Context) error {
		for i, want := range []bool{true, false} {
			if ok, err := h.Codes.MarkUsed(ctx, c.ID, h.Now); err != nil || ok != want {
				t.Errorf("MarkUsed #%d = %v, %v; want %v", i+1, ok, err, want)
			}
		}
		if got, err := h.Codes.LockNewest(ctx, email); err != nil || !got.UsedAt.Equal(h.Now) {
			t.Errorf("after use: %+v, %v", got, err)
		}
		if ok, err := h.Codes.MarkUsed(ctx, expired.ID, h.Now); err != nil || ok {
			t.Errorf("using an expired code = %v, %v; want false", ok, err)
		}
		return nil
	})
}

func codesBudgets(t *testing.T, h ClientHarness) {
	email, other := h.email(t), h.email(t)
	first, second, theirs := h.code(t, email, h.Now), h.code(t, email, h.Now), h.code(t, other, h.Now)
	in(t, h.Tx, func(ctx context.Context) error {
		for _, try := range []struct {
			code identity.LoginCodeID
			ip   string
			at   time.Time
		}{
			{first.ID, ipA, h.Now.Add(-25 * time.Hour)}, // out of the window
			{first.ID, ipA, h.Now}, {second.ID, ipA, h.Now}, {second.ID, ipB, h.Now}, {theirs.ID, ipA, h.Now},
		} {
			if ok, err := h.Codes.AddWrongAttempt(ctx, try.code, try.ip, try.at); err != nil || !ok {
				t.Fatalf("AddWrongAttempt = %v, %v", ok, err)
			}
		}
		upper, _ := identity.ParseEmail(strings.ToUpper(email.String()))
		fromIP, total, err := h.Codes.WrongAttemptsSince(ctx, upper, ipA, h.Now.Add(-identity.LoginBudgetWindow))
		if err != nil || fromIP != 2 || total != 3 {
			t.Errorf("WrongAttemptsSince = %d from ip-a, %d in all, %v; want 2, 3", fromIP, total, err)
		}
		return nil
	})
}

func codesFenced(t *testing.T, h ClientHarness) {
	email := h.email(t)
	c := h.code(t, email, h.Now)
	err := h.Tx.WithinTx(storeScope(h), func(ctx context.Context) error {
		if _, err := h.Codes.LockNewest(ctx, email); !errors.Is(err, shared.ErrNotFound) {
			t.Errorf("LockNewest in a store scope: %v", err)
		}
		if ok, _ := h.Codes.MarkUsed(ctx, c.ID, h.Now); ok {
			t.Error("a store scope used a code")
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	in(t, h.Tx, func(ctx context.Context) error {
		if got, err := h.Codes.LockNewest(ctx, email); err != nil || !got.UsedAt.IsZero() {
			t.Errorf("after the store scope: %+v, %v", got, err)
		}
		return nil
	})
}

func codesNeedTx(t *testing.T, h ClientHarness) {
	if _, err := h.Codes.LockNewest(context.Background(), h.email(t)); !errors.Is(err, appshared.ErrNoTransaction) {
		t.Errorf("outside a transaction: %v", err)
	}
}

// OneTimeHarness is a OneTimeTokens port and a way to let time pass for it.
type OneTimeHarness struct {
	Tokens appidentity.OneTimeTokens
	// Wait lets d pass for the store's expiry (a fake clock, or
	// miniredis's FastForward).
	Wait func(t *testing.T, d time.Duration)
	// NewID returns a fresh UUIDv7.
	NewID func() shared.ID
}

func (h OneTimeHarness) hash() shared.SecretHash {
	var s shared.Secret
	id := h.NewID()
	copy(s[:], id[:])
	return s.Hash()
}

// RunOneTimeTokensContract checks the OneTimeTokens port: a value is taken
// once, under its own purpose, until it expires.
func RunOneTimeTokensContract(t *testing.T, newHarness func(t *testing.T) OneTimeHarness) {
	t.Run("a value is taken once", func(t *testing.T) { oneTimeOnce(t, newHarness(t)) })
	t.Run("a value expires", func(t *testing.T) { oneTimeExpires(t, newHarness(t)) })
	t.Run("purposes are apart", func(t *testing.T) { oneTimePurposes(t, newHarness(t)) })
}

func oneTimeOnce(t *testing.T, h OneTimeHarness) {
	ctx, key := context.Background(), h.hash()
	if err := h.Tokens.Put(ctx, appidentity.PurposeGoogleLink, key, "sub\x00a@ex.com", time.Minute); err != nil {
		t.Fatal(err)
	}
	if v, err := h.Tokens.Take(ctx, appidentity.PurposeGoogleLink, key); err != nil || v != "sub\x00a@ex.com" {
		t.Errorf("Take = %q, %v", v, err)
	}
	if _, err := h.Tokens.Take(ctx, appidentity.PurposeGoogleLink, key); !errors.Is(err, shared.ErrNotFound) {
		t.Errorf("a second Take: %v, want ErrNotFound", err)
	}
	if _, err := h.Tokens.Take(ctx, appidentity.PurposeGoogleLink, h.hash()); !errors.Is(err, shared.ErrNotFound) {
		t.Errorf("an unknown key: %v, want ErrNotFound", err)
	}
}

func oneTimeExpires(t *testing.T, h OneTimeHarness) {
	ctx, key := context.Background(), h.hash()
	if err := h.Tokens.Put(ctx, appidentity.PurposeGoogleNonce, key, "1", time.Minute); err != nil {
		t.Fatal(err)
	}
	h.Wait(t, time.Minute)
	if _, err := h.Tokens.Take(ctx, appidentity.PurposeGoogleNonce, key); !errors.Is(err, shared.ErrNotFound) {
		t.Errorf("an expired value: %v, want ErrNotFound", err)
	}
}

func oneTimePurposes(t *testing.T, h OneTimeHarness) {
	ctx, key := context.Background(), h.hash()
	if err := h.Tokens.Put(ctx, appidentity.PurposeGoogleNonce, key, "1", time.Minute); err != nil {
		t.Fatal(err)
	}
	if _, err := h.Tokens.Take(ctx, appidentity.PurposeGoogleLink, key); !errors.Is(err, shared.ErrNotFound) {
		t.Errorf("a nonce taken as a googleLink: %v, want ErrNotFound", err)
	}
	if _, err := h.Tokens.Take(ctx, appidentity.PurposeGoogleNonce, key); err != nil {
		t.Errorf("the nonce under its own purpose: %v", err)
	}
}
