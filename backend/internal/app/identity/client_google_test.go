package identity_test

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"

	appidentity "github.com/bergsantana/encomendo/backend/internal/app/identity"
	"github.com/bergsantana/encomendo/backend/internal/domain/identity"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

func googleClaims(t *testing.T, sub, email string) identity.GoogleClaims {
	t.Helper()
	e, err := identity.ParseEmail(email)
	if err != nil {
		t.Fatal(err)
	}
	return identity.GoogleClaims{Sub: sub, Email: e, EmailVerified: true}
}

// googleInput asks for a nonce, registers an ID token that carries it and
// says claims, and returns the sign-in input.
func (c *clientHarness) googleInput(t *testing.T, claims identity.GoogleClaims) appidentity.GoogleInput {
	t.Helper()
	nonce, err := c.client.GoogleNonce(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	token := "id-token." + nonce
	c.google.Add(token, nonce, claims)
	return appidentity.GoogleInput{IDToken: token, Nonce: nonce}
}

func (c *clientHarness) withGoogle(t *testing.T, claims identity.GoogleClaims) (appidentity.ClientSession, error) {
	t.Helper()
	return c.client.LoginWithGoogle(context.Background(), c.googleInput(t, claims))
}

func (c *clientHarness) googleSubOf(t *testing.T, account shared.ClientAccountID) string {
	t.Helper()
	for _, i := range c.accounts.AllIdentities() {
		if i.Account() == account && i.Kind() == identity.ByGoogle {
			return i.GoogleSub()
		}
	}
	return ""
}

func TestLoginWithGoogle_NewAccountGetsBothIdentities(t *testing.T) {
	t.Parallel()
	c := newClientHarness(t)

	s, err := c.withGoogle(t, googleClaims(t, "1001", "cliente@gmail.com"))
	if err != nil {
		t.Fatal(err)
	}

	if !s.Account.Google || len(s.Account.Emails) != 1 || s.Account.Emails[0] != "cliente@gmail.com" {
		t.Errorf("account = %+v; want the Google and the email identity", s.Account)
	}
	if got := c.googleSubOf(t, s.Account.ID); got != "1001" {
		t.Errorf("Google sub = %q", got)
	}
	if fam, _ := c.store.Family(c.refreshOf(t, s).Family); fam.Audience() != shared.AudienceClient {
		t.Errorf("family = %+v", fam)
	}
	again, err := c.withGoogle(t, googleClaims(t, "1001", "cliente@gmail.com"))
	if err != nil || again.Account.ID != s.Account.ID {
		t.Errorf("signing in again: %+v, %v", again.Account, err)
	}
	if byCode := c.signInByCode(t, "cliente@gmail.com"); byCode.Account.ID != s.Account.ID {
		t.Error("the email code opened another account")
	}
	if len(c.accounts.Accounts()) != 1 {
		t.Errorf("accounts = %+v", c.accounts.Accounts())
	}
}

// TestLoginWithGoogle_ARaceStillMakesOneAccount: a code sign-in that
// creates the email's account while a Google sign-in is creating its own
// makes the Google one fail on the email's key, roll back and run again,
// and then link to the account that won.
func TestLoginWithGoogle_ARaceStillMakesOneAccount(t *testing.T) {
	t.Parallel()
	c := newClientHarness(t)
	in := c.googleInput(t, googleClaims(t, "7007", "hana@gmail.com"))
	code := c.requestCode(t, "hana@gmail.com")
	var byCode appidentity.ClientSession
	c.accounts.OnCall("Insert", func() {
		c.accounts.OnCall("Insert", nil)
		var err error
		if byCode, err = c.verify("hana@gmail.com", code, ipA, ""); err != nil {
			t.Errorf("the code sign-in in the race: %v", err)
		}
	})

	s, err := c.client.LoginWithGoogle(context.Background(), in)
	if err != nil {
		t.Fatal(err)
	}

	if s.Account.ID != byCode.Account.ID || !s.Account.Google || len(c.accounts.Accounts()) != 1 {
		t.Errorf("account %+v, accounts %+v; want the one the code made, linked", s.Account, c.accounts.Accounts())
	}
}

func TestLoginWithGoogle_LinksTrustedEmailOnly(t *testing.T) {
	t.Parallel()

	for name, tc := range map[string]struct {
		email, hd string
		links     bool
	}{
		"gmail":                    {"ana@gmail.com", "", true},
		"workspace domain":         {"bia@empresa.com.br", "empresa.com.br", true},
		"another domain's hd":      {"caio@empresa.com.br", "outra.com.br", false},
		"no hd on another address": {"dora@outlook.com", "", false},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			c := newClientHarness(t)
			byCode := c.signInByCode(t, tc.email)
			claims := googleClaims(t, "2002", tc.email)
			claims.HostedDomain = tc.hd

			s, err := c.withGoogle(t, claims)

			linked := c.googleSubOf(t, byCode.Account.ID) == "2002"
			if tc.links && (err != nil || s.Account.ID != byCode.Account.ID || !s.Account.Google || !linked) {
				t.Errorf("trusted email: %+v, %v; want the email's account, linked", s.Account, err)
			}
			if !tc.links && (!errors.As(err, new(appidentity.GoogleNeedsEmailCodeError)) || linked) {
				t.Errorf("untrusted email: %v, linked %v; want a code first and no link", err, linked)
			}
			if len(c.accounts.Accounts()) != 1 {
				t.Errorf("accounts = %+v", c.accounts.Accounts())
			}
		})
	}
}

// needsCode signs in with Google on an untrusted email that has an account
// and returns the answer and the code that was sent with it.
func (c *clientHarness) needsCode(t *testing.T, sub, email string) (appidentity.GoogleNeedsEmailCodeError, identity.LoginCode) {
	t.Helper()
	before := len(c.codeMail.Sent())
	_, err := c.withGoogle(t, googleClaims(t, sub, email))
	var need appidentity.GoogleNeedsEmailCodeError
	if !errors.As(err, &need) || !errors.Is(err, shared.ErrConflict) {
		t.Fatalf("err = %v, want GoogleNeedsEmailCodeError", err)
	}
	sent := c.codeMail.Sent()
	if len(sent) != before+1 || !sent[len(sent)-1].To.Equal(need.Email) || need.Email.String() != email {
		t.Fatalf("answer %+v, sent %+v: want a code sent to %s", need, sent, email)
	}
	return need, sent[len(sent)-1].Code
}

// TestLoginWithGoogle_UntrustedNewEmailNeedsCodeToo: an untrusted email with
// no account gets no account from Google alone. Otherwise whoever holds a
// Google account on an address they no longer control (an old work or ISP
// mailbox) could sign up first and own the real owner's account; and the
// answer would tell which emails have one (security review of 7.6).
func TestLoginWithGoogle_UntrustedNewEmailNeedsCodeToo(t *testing.T) {
	t.Parallel()
	c := newClientHarness(t)

	need, code := c.needsCode(t, "8008", "nova@outlook.com")

	if len(c.accounts.Accounts()) != 0 || len(c.tokens.Issued()) != 0 {
		t.Fatalf("accounts %+v: Google alone made an account on an untrusted email", c.accounts.Accounts())
	}
	s, err := c.verify("nova@outlook.com", code, ipA, need.Link.Reveal())
	if err != nil {
		t.Fatal(err)
	}
	if !s.Account.Google || len(s.Account.Emails) != 1 || c.googleSubOf(t, s.Account.ID) != "8008" {
		t.Errorf("account = %+v; want the email identity, proved, and Google", s.Account)
	}
	if again, err := c.withGoogle(t, googleClaims(t, "8008", "nova@outlook.com")); err != nil || again.Account.ID != s.Account.ID {
		t.Errorf("Google after the code: %+v, %v", again.Account, err)
	}
}

func TestLoginWithGoogle_UntrustedEmailNeedsCode(t *testing.T) {
	t.Parallel()
	c := newClientHarness(t)
	owner := c.signInByCode(t, "caio@outlook.com")
	families := len(c.store.LiveTokens(c.clock.Now()))

	need, code := c.needsCode(t, "3003", "caio@outlook.com")

	if c.googleSubOf(t, owner.Account.ID) != "" || len(c.store.LiveTokens(c.clock.Now())) != families {
		t.Fatal("the answer linked or signed in before the code")
	}
	if strings.Contains(need.Error()+fmt.Sprintf("%v %+v %#v", need, need, need), need.Link.Reveal()) {
		t.Error("the answer printed its googleLink")
	}
	if need.Link.Reveal() == "3003" || len(need.Link.Reveal()) > 128 {
		t.Error("the googleLink must be an opaque server token, never the Google sub")
	}
	if _, err := c.verify("caio@outlook.com", otherCode(code), ipA, need.Link.Reveal()); !errors.As(err, new(identity.WrongCodeError)) {
		t.Errorf("a wrong code with the link: %v", err)
	}
	s, err := c.verify("caio@outlook.com", code, ipA, need.Link.Reveal())
	if err != nil {
		t.Fatalf("the code with the link: %v", err)
	}
	if s.Account.ID != owner.Account.ID || !s.Account.Google || c.googleSubOf(t, owner.Account.ID) != "3003" {
		t.Errorf("account = %+v; want the email's account, now with Google", s.Account)
	}
	if byGoogle, err := c.withGoogle(t, googleClaims(t, "3003", "caio@outlook.com")); err != nil || byGoogle.Account.ID != owner.Account.ID {
		t.Errorf("Google after linking: %+v, %v", byGoogle.Account, err)
	}
}

func TestVerifyEmailCode_GoogleLinkMisuseLinksNothing(t *testing.T) {
	t.Parallel()

	t.Run("another email", func(t *testing.T) {
		t.Parallel()
		c := newClientHarness(t)
		c.signInByCode(t, "caio@outlook.com")
		need, _ := c.needsCode(t, "3003", "caio@outlook.com")
		dora := c.signInByCode(t, "dora@outlook.com")
		code := c.requestCode(t, "dora@outlook.com")

		_, err := c.verify("dora@outlook.com", code, ipA, need.Link.Reveal())
		if !errors.Is(err, identity.ErrGoogleTokenInvalid) || c.googleSubOf(t, dora.Account.ID) != "" {
			t.Errorf("err = %v; want google_invalid and no link", err)
		}
		if _, err := c.verify("dora@outlook.com", code, ipA, ""); err != nil {
			t.Errorf("the code itself stays unused: %v", err)
		}
	})

	t.Run("expired", func(t *testing.T) {
		t.Parallel()
		c := newClientHarness(t)
		owner := c.signInByCode(t, "caio@outlook.com")
		need, _ := c.needsCode(t, "3003", "caio@outlook.com")
		c.clock.Advance(appidentity.GoogleLinkLifetime)
		code := c.requestCode(t, "caio@outlook.com")

		_, err := c.verify("caio@outlook.com", code, ipA, need.Link.Reveal())
		if !errors.Is(err, identity.ErrGoogleTokenInvalid) || c.googleSubOf(t, owner.Account.ID) != "" {
			t.Errorf("err = %v; want google_invalid and no link", err)
		}
	})

	t.Run("reused", func(t *testing.T) {
		t.Parallel()
		c := newClientHarness(t)
		c.signInByCode(t, "caio@outlook.com")
		need, code := c.needsCode(t, "3003", "caio@outlook.com")
		if _, err := c.verify("caio@outlook.com", code, ipA, need.Link.Reveal()); err != nil {
			t.Fatal(err)
		}
		_, err := c.verify("caio@outlook.com", c.requestCode(t, "caio@outlook.com"), ipA, need.Link.Reveal())
		if !errors.Is(err, identity.ErrGoogleTokenInvalid) {
			t.Errorf("a used link: %v, want google_invalid", err)
		}
	})

	t.Run("unknown", func(t *testing.T) {
		t.Parallel()
		c := newClientHarness(t)
		_, err := c.verify("caio@outlook.com", c.requestCode(t, "caio@outlook.com"), ipA, shared.Secret{3}.Reveal())
		if !errors.Is(err, identity.ErrGoogleTokenInvalid) || len(c.accounts.Accounts()) != 0 {
			t.Errorf("an unknown link: %v; want google_invalid and no account", err)
		}
	})
}

func TestLoginWithGoogle_NonceSingleUse(t *testing.T) {
	t.Parallel()
	c := newClientHarness(t)
	in := c.googleInput(t, googleClaims(t, "4004", "eva@gmail.com"))
	if _, err := c.client.LoginWithGoogle(context.Background(), in); err != nil {
		t.Fatal(err)
	}
	calls := c.google.Calls()

	if _, err := c.client.LoginWithGoogle(context.Background(), in); !errors.Is(err, identity.ErrGoogleTokenInvalid) {
		t.Errorf("the nonce again: %v, want google_invalid", err)
	}
	unknown := appidentity.GoogleInput{IDToken: in.IDToken, Nonce: shared.Secret{5}.Reveal()}
	if _, err := c.client.LoginWithGoogle(context.Background(), unknown); !errors.Is(err, identity.ErrGoogleTokenInvalid) {
		t.Errorf("an unknown nonce: %v", err)
	}
	if c.google.Calls() != calls {
		t.Error("a used or unknown nonce reached the token check")
	}

	expired := c.googleInput(t, googleClaims(t, "4004", "eva@gmail.com"))
	c.clock.Advance(appidentity.GoogleNonceLifetime)
	if _, err := c.client.LoginWithGoogle(context.Background(), expired); !errors.Is(err, identity.ErrGoogleTokenInvalid) {
		t.Errorf("an expired nonce: %v", err)
	}

	// A token carrying another nonce is refused, and the nonce is still
	// used up.
	mismatch := c.googleInput(t, googleClaims(t, "4004", "eva@gmail.com"))
	other := c.googleInput(t, googleClaims(t, "4004", "eva@gmail.com"))
	swapped := appidentity.GoogleInput{IDToken: other.IDToken, Nonce: mismatch.Nonce}
	if _, err := c.client.LoginWithGoogle(context.Background(), swapped); !errors.Is(err, identity.ErrGoogleTokenInvalid) {
		t.Errorf("a token of another nonce: %v", err)
	}
	if _, err := c.client.LoginWithGoogle(context.Background(), mismatch); !errors.Is(err, identity.ErrGoogleTokenInvalid) {
		t.Errorf("the nonce after a refused token: %v, want it used up", err)
	}
	for _, bad := range []appidentity.GoogleInput{{Nonce: other.Nonce}, {IDToken: other.IDToken, Nonce: "nope"}} {
		if _, err := c.client.LoginWithGoogle(context.Background(), bad); !errors.Is(err, identity.ErrGoogleTokenInvalid) {
			t.Errorf("malformed %+v: %v", bad, err)
		}
	}
}

func TestLoginWithGoogle_UnverifiedEmailRefused(t *testing.T) {
	t.Parallel()
	c := newClientHarness(t)
	unverified := googleClaims(t, "5005", "fabio@gmail.com")
	unverified.EmailVerified = false

	if _, err := c.withGoogle(t, unverified); !errors.Is(err, identity.ErrGoogleEmailUnverified) {
		t.Errorf("unverified: %v, want google_email_unverified", err)
	}
	if _, err := c.withGoogle(t, googleClaims(t, "5005", "fábio@gmail.com")); !errors.Is(err, identity.ErrGoogleTokenInvalid) {
		t.Errorf("a non-ASCII email: %v, want google_invalid", err)
	}
	if _, err := c.withGoogle(t, googleClaims(t, "", "fabio@gmail.com")); !errors.Is(err, identity.ErrGoogleTokenInvalid) {
		t.Errorf("no sub: %v, want google_invalid", err)
	}
	if len(c.accounts.Accounts()) != 0 || len(c.tokens.Issued()) != 0 {
		t.Error("a refused Google token signed someone in")
	}
}

func TestLoginWithGoogle_FailuresAreNeverRefusals(t *testing.T) {
	t.Parallel()

	for name, breakIt := range map[string]func(c *clientHarness){
		"verifier":  func(c *clientHarness) { c.google.Fail(errBoom) },
		"one-time":  func(c *clientHarness) { c.oneTime.Fail(errBoom) },
		"by sub":    func(c *clientHarness) { c.accounts.Fail("ByGoogleSub", errBoom) },
		"by email":  func(c *clientHarness) { c.accounts.Fail("ByEmail", errBoom) },
		"family":    func(c *clientHarness) { c.store.Fail("CreateClientFamily", errBoom) },
		"secrets":   func(c *clientHarness) { c.secrets.Fail(errBoom) },
		"identity":  func(c *clientHarness) { c.accounts.Fail("AddIdentity", errBoom) },
		"code mail": func(c *clientHarness) { c.codes.Fail("Insert", errBoom) },
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			c := newClientHarness(t)
			// A Gmail address reaches the accounts; an untrusted one
			// reaches the code path.
			email := "gil@gmail.com"
			if name == "code mail" {
				email = "gil@outlook.com"
			}
			c.signInByCode(t, email)
			in := c.googleInput(t, googleClaims(t, "6006", email))
			breakIt(c)
			_, err := c.client.LoginWithGoogle(context.Background(), in)
			if !errors.Is(err, errBoom) || errors.Is(err, shared.ErrInvalid) || errors.Is(err, shared.ErrConflict) {
				t.Errorf("err = %v, want the failure", err)
			}
		})
	}
}

func TestGoogleNonce_StoredOnlyAsAHash(t *testing.T) {
	t.Parallel()
	c := newClientHarness(t)

	a, err := c.client.GoogleNonce(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	b, _ := c.client.GoogleNonce(context.Background())
	if a == b || len(a) == 0 || len(a) > 128 || c.oneTime.Len() != 2 {
		t.Errorf("nonces %q, %q; %d stored", a, b, c.oneTime.Len())
	}
	c.oneTime.Fail(errBoom)
	if _, err := c.client.GoogleNonce(context.Background()); !errors.Is(err, errBoom) {
		t.Errorf("store failure: %v", err)
	}
}
