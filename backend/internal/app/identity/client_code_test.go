package identity_test

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	appidentity "github.com/bergsantana/encomendo/backend/internal/app/identity"
	appshared "github.com/bergsantana/encomendo/backend/internal/app/shared"
	"github.com/bergsantana/encomendo/backend/internal/domain/identity"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

func mustClientEmail(t *testing.T, s string) identity.Email {
	t.Helper()
	e, err := identity.ParseClientEmail(s)
	if err != nil {
		t.Fatal(err)
	}
	return e
}

func TestRequestEmailCode_UnknownEmailStillSends(t *testing.T) {
	t.Parallel()
	c := newClientHarness(t)
	known := c.signInByCode(t, "conhecida@ex.com")
	// Asking reads no account at all, so a known and an unknown email take
	// the same path and the same time (ADR 0033).
	for _, m := range []string{"ByEmail", "ByGoogleSub", "ByID", "Identities"} {
		c.accounts.Fail(m, errBoom)
	}
	scopes := len(c.tx.Scopes())

	for _, email := range []string{"Nova@Ex.com", "conhecida@ex.com"} {
		code := c.requestCode(t, email)
		sent := c.codeMail.Sent()
		if got := sent[len(sent)-1].To.String(); got != email {
			t.Errorf("sent to %q, want %q", got, email)
		}
		stored := newestCode(t, c, email)
		if stored.Hash != identity.HashLoginCode(loginKey, mustClientEmail(t, email), code) {
			t.Error("the stored code is not the HMAC of the emailed one under the login code key")
		}
		if !stored.ExpiresAt.Equal(c.clock.Now().Add(10*time.Minute)) || stored.Attempts != 0 || !stored.UsedAt.IsZero() {
			t.Errorf("stored code = %+v", stored)
		}
	}
	if accts := c.accounts.Accounts(); len(accts) != 1 || accts[0].ID != known.Account.ID {
		t.Errorf("accounts = %+v; asking for a code created one", accts)
	}
	for _, s := range c.tx.Scopes()[scopes:] {
		if s != (appshared.Scope{}) {
			t.Errorf("scope %+v; sign-in runs in the zero scope", s)
		}
	}
}

func newestCode(t *testing.T, c *clientHarness, email string) identity.ClientLoginCode {
	t.Helper()
	var newest identity.ClientLoginCode
	for _, code := range c.codes.Codes() {
		if code.Email.Equal(mustClientEmail(t, email)) && (newest.ID.IsZero() || shared.ID(code.ID).String() > shared.ID(newest.ID).String()) {
			newest = code
		}
	}
	if newest.ID.IsZero() {
		t.Fatalf("no code stored for %s", email)
	}
	return newest
}

func TestRequestEmailCode_RefusesBadEmailsAndReportsFailures(t *testing.T) {
	t.Parallel()
	c := newClientHarness(t)

	// The Kelvin sign folds into "k": a look-alike address would share a
	// code and an account with the real one (security review of PR B).
	for _, email := range []string{"", "nope", "cliente@examplK.com", "josé@ex.com"} {
		err := c.client.RequestEmailCode(context.Background(), appidentity.EmailCodeInput{Email: email})
		if got := fieldsOf(t, err); !slices.Equal(got, []string{"email"}) {
			t.Errorf("%q: fields %v", email, got)
		}
	}
	if len(c.codeMail.Sent()) != 0 || len(c.codes.Codes()) != 0 {
		t.Error("a bad email got a code")
	}

	c.codes.Fail("Insert", errBoom)
	if err := c.client.RequestEmailCode(context.Background(), appidentity.EmailCodeInput{Email: "a@ex.com"}); !errors.Is(err, errBoom) {
		t.Errorf("store failure: %v", err)
	}
	c.codes.Fail("Insert", nil)
	c.secrets.Fail(errBoom)
	if err := c.client.RequestEmailCode(context.Background(), appidentity.EmailCodeInput{Email: "a@ex.com"}); !errors.Is(err, errBoom) {
		t.Errorf("randomness failure: %v", err)
	}
	if len(c.codeMail.Sent()) != 0 {
		t.Error("a code that was never stored was sent")
	}
}

func TestVerifyEmailCode_CreatesAccountOnce(t *testing.T) {
	t.Parallel()
	c := newClientHarness(t)
	code := c.requestCode(t, "Cliente@Ex.com")

	s, err := c.verify("cliente@ex.com", code, ipA, "")
	if err != nil {
		t.Fatal(err)
	}

	if s.Account.ID.IsZero() || !slices.Equal(s.Account.Emails, []string{"cliente@ex.com"}) || s.Account.Google || s.Account.Name != "" || s.Account.Version != 1 {
		t.Errorf("account = %+v", s.Account)
	}
	claims := c.lastClaims(t)
	if claims.Principal.Audience() != shared.AudienceClient || claims.Principal.ClientAccountID() != s.Account.ID || claims.Principal.HasTenant() {
		t.Errorf("principal = %+v; want the client account, no store", claims.Principal)
	}
	if !s.AccessExpiresAt.Equal(start.Add(15*time.Minute)) || !s.RefreshExpiresAt.Equal(start.Add(30*24*time.Hour)) || s.AccessToken != "access."+claims.JTI.String() {
		t.Errorf("session times %v, %v", s.AccessExpiresAt, s.RefreshExpiresAt)
	}
	tok := c.refreshOf(t, s)
	fam, _ := c.store.Family(tok.Family)
	if fam.Audience() != shared.AudienceClient || fam.ClientAccount != s.Account.ID || !tok.Tenant.IsZero() || tok.AccessJTI != claims.JTI {
		t.Errorf("family %+v, token %+v", fam, tok)
	}

	if _, err := c.verify("cliente@ex.com", code, ipA, ""); !errors.Is(err, identity.ErrCodeExpired) {
		t.Errorf("the same code again: %v, want ErrCodeExpired", err)
	}
	again := c.signInByCode(t, "CLIENTE@ex.com")
	if again.Account.ID != s.Account.ID || len(c.accounts.Accounts()) != 1 || len(c.accounts.AllIdentities()) != 1 {
		t.Errorf("a second sign-in made another account: %+v", c.accounts.Accounts())
	}
}

func TestVerifyEmailCode_WrongCodeCountsAndLeft(t *testing.T) {
	t.Parallel()
	c := newClientHarness(t)
	code := c.requestCode(t, "cliente@ex.com")

	for want := 4; want >= 0; want-- {
		_, err := c.verify("cliente@ex.com", otherCode(code), ipA, "")
		if !errors.Is(err, shared.ErrInvalid) || wrongCodeLeft(t, err) != want {
			t.Errorf("wrong try: %v, want %d left", err, want)
		}
	}
	if got := newestCode(t, c, "cliente@ex.com").Attempts; got != 5 {
		t.Errorf("attempts = %d, want 5", got)
	}
	if _, err := c.verify("cliente@ex.com", code, ipA, ""); !errors.Is(err, identity.ErrCodeAttempts) {
		t.Errorf("the right code after five wrong ones: %v, want ErrCodeAttempts", err)
	}
	if _, err := c.verify("cliente@ex.com", otherCode(code), ipB, ""); !errors.Is(err, identity.ErrCodeAttempts) {
		t.Errorf("a sixth wrong try: %v, want ErrCodeAttempts", err)
	}
	if len(c.accounts.Accounts()) != 0 || len(c.tokens.Issued()) != 0 {
		t.Error("a refused code signed someone in")
	}
}

// spendWrong makes n wrong tries for email from ip, asking for a new code
// whenever the last one is used up, and returns the error of the last try.
func (c *clientHarness) spendWrong(t *testing.T, email, ip string, n int) error {
	t.Helper()
	var err error
	var code identity.LoginCode
	for i := range n {
		if i%identity.MaxLoginAttempts == 0 {
			code = c.requestCode(t, email)
		}
		_, err = c.verify(email, otherCode(code), ip, "")
	}
	return err
}

func TestVerifyEmailCode_BudgetAcrossCodes(t *testing.T) {
	t.Parallel()
	c := newClientHarness(t)

	// A new code buys no more guesses: ten wrong tries from one IP spend the
	// email's budget there for 24 hours (ADR 0033).
	if err := c.spendWrong(t, "cliente@ex.com", ipA, 6); wrongCodeLeft(t, err) != 4 {
		t.Errorf("the sixth wrong try left %d, want 4", wrongCodeLeft(t, err))
	}
	if err := c.spendWrong(t, "cliente@ex.com", ipA, 4); wrongCodeLeft(t, err) != 0 {
		t.Errorf("the tenth wrong try left %d, want 0", wrongCodeLeft(t, err))
	}
	code := c.requestCode(t, "cliente@ex.com")
	if _, err := c.verify("cliente@ex.com", code, ipA, ""); !errors.Is(err, identity.ErrCodeAttempts) {
		t.Errorf("a fresh right code from the same IP: %v, want ErrCodeAttempts", err)
	}
	if newestCode(t, c, "cliente@ex.com").Attempts != 0 {
		t.Error("a try refused by the budget was counted on the code")
	}

	c.clock.Advance(identity.LoginBudgetWindow)
	if _, err := c.verify("cliente@ex.com", c.requestCode(t, "cliente@ex.com"), ipA, ""); err != nil {
		t.Errorf("a day later: %v", err)
	}
}

func TestVerifyEmailCode_OneIPCannotLockOut(t *testing.T) {
	t.Parallel()
	c := newClientHarness(t)
	_ = c.spendWrong(t, "cliente@ex.com", ipA, identity.LoginBudgetPerIP)

	s, err := c.verify("cliente@ex.com", c.requestCode(t, "cliente@ex.com"), ipB, "")
	if err != nil {
		t.Fatalf("the owner from another IP: %v", err)
	}
	if s.Account.ID.IsZero() {
		t.Error("no account")
	}

	// The ceiling per email from any IP still holds: fifty in all.
	for i := range 4 {
		_ = c.spendWrong(t, "cliente@ex.com", fmt.Sprintf("%064d", i), identity.LoginBudgetPerIP)
	}
	if _, err := c.verify("cliente@ex.com", c.requestCode(t, "cliente@ex.com"), ipB, ""); !errors.Is(err, identity.ErrCodeAttempts) {
		t.Errorf("after fifty wrong tries: %v, want ErrCodeAttempts", err)
	}
}

func TestVerifyEmailCode_ExpiredNeverSentAndOnlyTheNewest(t *testing.T) {
	t.Parallel()
	c := newClientHarness(t)

	if _, err := c.verify("ninguem@ex.com", "123456", ipA, ""); !errors.Is(err, identity.ErrCodeExpired) {
		t.Errorf("never sent: %v, want ErrCodeExpired", err)
	}
	old := c.requestCode(t, "cliente@ex.com")
	newer := c.requestCode(t, "cliente@ex.com")
	if old != newer {
		if _, err := c.verify("cliente@ex.com", old, ipA, ""); !errors.As(err, new(identity.WrongCodeError)) {
			t.Errorf("an older code: %v, want a wrong code", err)
		}
	}
	c.clock.Advance(identity.LoginCodeLifetime)
	if _, err := c.verify("cliente@ex.com", newer, ipA, ""); !errors.Is(err, identity.ErrCodeExpired) {
		t.Errorf("expired: %v, want ErrCodeExpired", err)
	}
}

func TestVerifyEmailCode_BadInputSpendsNoAttempt(t *testing.T) {
	t.Parallel()
	c := newClientHarness(t)
	code := c.requestCode(t, "cliente@ex.com")
	verify := func(in appidentity.VerifyCodeInput) error {
		_, err := c.client.VerifyEmailCode(context.Background(), in)
		return err
	}

	err := verify(appidentity.VerifyCodeInput{Email: "cliente@examplK.com", Code: "12a456", ClientIP: ipA})
	if got := fieldsOf(t, err); !slices.Equal(got, []string{"email", "code"}) {
		t.Errorf("fields %v", got)
	}
	err = verify(appidentity.VerifyCodeInput{Email: "cliente@ex.com", Code: code.Reveal()})
	if err == nil || errors.Is(err, shared.ErrInvalid) {
		t.Errorf("no client IP: %v; want a server error, never a refusal", err)
	}
	// A raw address, or anything but a pseudonym, would fail every wrong
	// try's insert and roll its count back; so it fails a right code too.
	for _, ip := range []string{"203.0.113.7", strings.ToUpper(ipA), ipA[:63]} {
		err = verify(appidentity.VerifyCodeInput{Email: "cliente@ex.com", Code: code.Reveal(), ClientIP: ip})
		if err == nil || errors.Is(err, shared.ErrInvalid) {
			t.Errorf("client IP %q: %v; want a server error, never a sign-in or a refusal", ip, err)
		}
	}
	err = verify(appidentity.VerifyCodeInput{Email: "cliente@ex.com", Code: code.Reveal(), ClientIP: ipA, GoogleLink: "nope"})
	if !errors.Is(err, identity.ErrGoogleTokenInvalid) {
		t.Errorf("a malformed link: %v", err)
	}
	if newestCode(t, c, "cliente@ex.com").Attempts != 0 {
		t.Error("bad input spent an attempt")
	}
	if _, err := c.verify("cliente@ex.com", code, ipA, ""); err != nil {
		t.Errorf("the code after bad input: %v", err)
	}
}

func TestVerifyEmailCode_FailuresAreNeverRefusals(t *testing.T) {
	t.Parallel()

	for name, breakIt := range map[string]func(c *clientHarness){
		"code lock":     func(c *clientHarness) { c.codes.Fail("LockNewest", errBoom) },
		"budget":        func(c *clientHarness) { c.codes.Fail("WrongAttemptsSince", errBoom) },
		"use":           func(c *clientHarness) { c.codes.Fail("MarkUsed", errBoom) },
		"account":       func(c *clientHarness) { c.accounts.Fail("ByEmail", errBoom) },
		"insert":        func(c *clientHarness) { c.accounts.Fail("Insert", errBoom) },
		"identity":      func(c *clientHarness) { c.accounts.Fail("AddIdentity", errBoom) },
		"family":        func(c *clientHarness) { c.store.Fail("CreateClientFamily", errBoom) },
		"refresh token": func(c *clientHarness) { c.store.Fail("InsertRefreshToken", errBoom) },
		"token issuer":  func(c *clientHarness) { c.tokens.Fail(errBoom) },
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			c := newClientHarness(t)
			code := c.requestCode(t, "cliente@ex.com")
			breakIt(c)
			_, err := c.verify("cliente@ex.com", code, ipA, "")
			if !errors.Is(err, errBoom) || errors.Is(err, shared.ErrInvalid) {
				t.Errorf("err = %v, want the failure", err)
			}
		})
	}

	t.Run("counting a wrong try", func(t *testing.T) {
		t.Parallel()
		c := newClientHarness(t)
		code := c.requestCode(t, "cliente@ex.com")
		c.codes.Fail("AddWrongAttempt", errBoom)
		if _, err := c.verify("cliente@ex.com", otherCode(code), ipA, ""); !errors.Is(err, errBoom) {
			t.Errorf("err = %v, want the failure", err)
		}
	})

	t.Run("a failed sign-in leaves the code unused", func(t *testing.T) {
		t.Parallel()
		c := newClientHarness(t)
		code := c.requestCode(t, "cliente@ex.com")
		c.store.Fail("CreateClientFamily", errBoom)
		_, _ = c.verify("cliente@ex.com", code, ipA, "") // fails; the rollback is what is checked
		c.store.Fail("CreateClientFamily", nil)
		if _, err := c.verify("cliente@ex.com", code, ipA, ""); err != nil {
			t.Errorf("the code after a rolled-back sign-in: %v", err)
		}
		if len(c.accounts.Accounts()) != 1 {
			t.Errorf("accounts = %+v", c.accounts.Accounts())
		}
	})
}
