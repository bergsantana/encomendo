package identity_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	appidentity "github.com/bergsantana/encomendo/backend/internal/app/identity"
	"github.com/bergsantana/encomendo/backend/internal/app/identity/fake"
	appshared "github.com/bergsantana/encomendo/backend/internal/app/shared"
	"github.com/bergsantana/encomendo/backend/internal/app/shared/authz"
	"github.com/bergsantana/encomendo/backend/internal/domain/identity"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

var loginKey = []byte("the login code key, also 32 bytes or more")

// The client IP pseudonyms of the tests.
const (
	ipA = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	ipB = "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"
)

type clientHarness struct {
	*harness
	client   *appidentity.ClientService
	accounts *fake.ClientAccounts
	codes    *fake.LoginCodes
	google   *fake.GoogleVerifier
	codeMail *fake.LoginCodeMailer
	oneTime  *fake.OneTimeTokens
	limit    *fake.CodeSendLimiter
}

func newClientHarness(t *testing.T) *clientHarness {
	t.Helper()
	h := newHarness(t)
	c := &clientHarness{
		harness: h, accounts: fake.NewClientAccounts(), codes: fake.NewLoginCodes(),
		google: fake.NewGoogleVerifier(), codeMail: fake.NewLoginCodeMailer(), oneTime: fake.NewOneTimeTokens(h.clock),
		limit: fake.NewCodeSendLimiter(),
	}
	h.store.UseClientAccounts(c.accounts)
	c.accounts.UseLoginCodes(c.codes)
	svc, err := appidentity.NewClientService(h.deps(resetKey), c.clientDeps(loginKey))
	if err != nil {
		t.Fatal(err)
	}
	c.client = svc
	return c
}

func (c *clientHarness) clientDeps(key []byte) appidentity.ClientDeps {
	return appidentity.ClientDeps{
		Accounts: c.accounts, Codes: c.codes, Google: c.google, Mailer: c.codeMail, OneTime: c.oneTime, SendLimit: c.limit,
		LoginCodeKey: key,
	}
}

var _ appidentity.ClientUseCases = (*appidentity.ClientService)(nil)

// requestCode asks for a code for email and returns the one emailed.
func (c *clientHarness) requestCode(t *testing.T, email string) identity.LoginCode {
	t.Helper()
	before := len(c.codeMail.Sent())
	if err := c.client.RequestEmailCode(context.Background(), appidentity.EmailCodeInput{Email: email}); err != nil {
		t.Fatalf("RequestEmailCode(%s): %v", email, err)
	}
	sent := c.codeMail.Sent()
	if len(sent) != before+1 {
		t.Fatalf("%d emails sent, want one more", len(sent)-before)
	}
	return sent[len(sent)-1].Code
}

func (c *clientHarness) verify(email string, code identity.LoginCode, ip, link string) (appidentity.ClientSession, error) {
	return c.client.VerifyEmailCode(context.Background(), appidentity.VerifyCodeInput{
		Email: email, Code: code.Reveal(), ClientIP: ip, GoogleLink: link,
	})
}

// signInByCode signs email in with a new code from ipA.
func (c *clientHarness) signInByCode(t *testing.T, email string) appidentity.ClientSession {
	t.Helper()
	s, err := c.verify(email, c.requestCode(t, email), ipA, "")
	if err != nil {
		t.Fatalf("VerifyEmailCode(%s): %v", email, err)
	}
	return s
}

func otherCode(code identity.LoginCode) identity.LoginCode {
	if code == "000000" {
		return "000001"
	}
	return "000000"
}

func wrongCodeLeft(t *testing.T, err error) int {
	t.Helper()
	var wrong identity.WrongCodeError
	if !errors.As(err, &wrong) {
		t.Fatalf("err = %v, want a WrongCodeError", err)
	}
	return wrong.Left
}

func (c *clientHarness) refreshOf(t *testing.T, s appidentity.ClientSession) identity.RefreshToken {
	t.Helper()
	return c.storedToken(t, s.Refresh.Reveal())
}

func TestNewClientService_RefusesWeakKeysAndMissingPorts(t *testing.T) {
	t.Parallel()
	c := newClientHarness(t)

	for name, deps := range map[string]appidentity.ClientDeps{
		"no key":         c.clientDeps(nil),
		"short key":      c.clientDeps(make([]byte, appidentity.MinResetCodeKeyLength-1)),
		"the reset key":  c.clientDeps(resetKey),
		"no google":      {Accounts: c.accounts, Codes: c.codes, Mailer: c.codeMail, OneTime: c.oneTime, LoginCodeKey: loginKey},
		"no one-time":    {Accounts: c.accounts, Codes: c.codes, Google: c.google, Mailer: c.codeMail, LoginCodeKey: loginKey},
		"no accounts":    {Codes: c.codes, Google: c.google, Mailer: c.codeMail, OneTime: c.oneTime, LoginCodeKey: loginKey},
		"no code store":  {Accounts: c.accounts, Google: c.google, Mailer: c.codeMail, OneTime: c.oneTime, LoginCodeKey: loginKey},
		"no code mailer": {Accounts: c.accounts, Codes: c.codes, Google: c.google, OneTime: c.oneTime, LoginCodeKey: loginKey},
		"no send limit": {
			Accounts: c.accounts, Codes: c.codes, Google: c.google, Mailer: c.codeMail, OneTime: c.oneTime, LoginCodeKey: loginKey,
		},
	} {
		if svc, err := appidentity.NewClientService(c.deps(resetKey), deps); err == nil || svc != nil {
			t.Errorf("%s: %v, %v; want an error", name, svc, err)
		}
	}
	if _, err := appidentity.NewClientService(c.deps(nil), c.clientDeps(loginKey)); err == nil {
		t.Error("a weak reset key passed through NewClientService")
	}
}

func TestClientSession_NeverPrintsItsTokens(t *testing.T) {
	t.Parallel()
	c := newClientHarness(t)
	s := c.signInByCode(t, "cliente@ex.com")

	asJSON, err := json.Marshal(s)
	if err != nil {
		t.Fatal(err)
	}
	for _, out := range []string{fmt.Sprint(s), fmt.Sprintf("%v %+v %#v %s", s, s, s, s), string(asJSON)} {
		if strings.Contains(out, s.Refresh.Reveal()) || strings.Contains(out, s.AccessToken) {
			t.Errorf("printed a token: %s", out)
		}
	}
}

// ---- RefreshClient and LogoutClient ----

func TestRefreshClient_RotatesWithinTheClientFamily(t *testing.T) {
	t.Parallel()
	c := newClientHarness(t)
	login := c.signInByCode(t, "cliente@ex.com")
	c.clock.Advance(14 * time.Minute)

	s, err := c.client.RefreshClient(context.Background(), appidentity.RefreshInput{RefreshToken: login.Refresh.Reveal()})
	if err != nil {
		t.Fatal(err)
	}

	old, next := c.refreshOf(t, login), c.refreshOf(t, s)
	if next.Family != old.Family || old.ReplacedBy != next.ID || !next.Tenant.IsZero() {
		t.Errorf("old %+v, next %+v: want a storeless successor in the same family", old, next)
	}
	if s.Account.ID != login.Account.ID || s.Account.Emails[0] != "cliente@ex.com" {
		t.Errorf("account = %+v", s.Account)
	}
	claims := c.lastClaims(t)
	if claims.Principal.Audience() != shared.AudienceClient || claims.Principal.ClientAccountID() != login.Account.ID || claims.JTI != next.AccessJTI {
		t.Errorf("claims = %+v", claims)
	}
}

func TestRefreshClient_ReuseRevokesFamily(t *testing.T) {
	t.Parallel()
	c := newClientHarness(t)
	login := c.signInByCode(t, "cliente@ex.com")
	refresh := func(s appidentity.ClientSession) error {
		_, err := c.client.RefreshClient(context.Background(), appidentity.RefreshInput{RefreshToken: s.Refresh.Reveal()})
		return err
	}
	next, err := c.client.RefreshClient(context.Background(), appidentity.RefreshInput{RefreshToken: login.Refresh.Reveal()})
	if err != nil {
		t.Fatal(err)
	}
	c.clock.Advance(3 * time.Minute) // past the retry window

	if err := refresh(login); !errors.Is(err, shared.ErrUnauthenticated) {
		t.Fatalf("reuse: %v, want ErrUnauthenticated", err)
	}
	fam, _ := c.store.Family(c.refreshOf(t, login).Family)
	if !fam.Revoked() || fam.Audience() != shared.AudienceClient {
		t.Errorf("family = %+v; want the client family revoked", fam)
	}
	if jtis := c.deny.JTIs(); !slices.Contains(jtis, c.refreshOf(t, next).AccessJTI) {
		t.Errorf("denied %v; want the successor's access token", jtis)
	}
	if err := refresh(next); !errors.Is(err, shared.ErrUnauthenticated) {
		t.Errorf("successor after the reuse: %v, want ErrUnauthenticated", err)
	}
}

func TestRefreshClient_RefusesBadTokens(t *testing.T) {
	t.Parallel()
	c := newClientHarness(t)
	login := c.signInByCode(t, "cliente@ex.com")

	for name, token := range map[string]string{"empty": "", "malformed": "nope", "unknown": shared.Secret{7}.Reveal()} {
		if _, err := c.client.RefreshClient(context.Background(), appidentity.RefreshInput{RefreshToken: token}); !errors.Is(err, shared.ErrUnauthenticated) {
			t.Errorf("%s: %v", name, err)
		}
	}
	c.clock.Advance(identity.RefreshTokenLifetime)
	if _, err := c.client.RefreshClient(context.Background(), appidentity.RefreshInput{RefreshToken: login.Refresh.Reveal()}); !errors.Is(err, shared.ErrUnauthenticated) {
		t.Errorf("expired: %v", err)
	}
}

// writes are the RefreshTokens methods that change a row.
var writes = []string{
	"CreateFamily", "CreateClientFamily", "InsertRefreshToken", "MarkRefreshTokenUsed",
	"SupersedeRefreshToken", "SetSuccessor", "RevokeFamily", "RevokeUserFamilies",
}

func writesIn(calls []string) []string {
	var out []string
	for _, m := range calls {
		if slices.Contains(writes, m) {
			out = append(out, m)
		}
	}
	return out
}

// audienceModes runs a test against the fake as the real adapter behaves,
// and as an adapter that forgot its audience condition would, so the use
// cases' own Audience() checks are what keeps the families apart (security
// review of PR B).
var audienceModes = map[string]func(*clientHarness){
	"adapter checks the audience": func(*clientHarness) {},
	"adapter ignores the audience": func(c *clientHarness) {
		c.store.IgnoreAudience()
	},
}

func TestRefreshClient_StaffTokenRefused(t *testing.T) {
	t.Parallel()
	for mode, setUp := range audienceModes {
		t.Run(mode, func(t *testing.T) {
			t.Parallel()
			c := newClientHarness(t)
			staff, _ := c.session(t)
			setUp(c)
			before := len(c.store.Calls())

			_, err := c.client.RefreshClient(context.Background(), appidentity.RefreshInput{RefreshToken: staff.RefreshToken})
			if !errors.Is(err, shared.ErrUnauthenticated) {
				t.Errorf("RefreshClient(staff token): %v, want ErrUnauthenticated", err)
			}
			if err := c.client.LogoutClient(context.Background(), staff.RefreshToken); err != nil {
				t.Errorf("LogoutClient(staff token): %v", err)
			}

			if w := writesIn(c.store.Calls()[before:]); len(w) != 0 {
				t.Errorf("a staff token on the client routes wrote %v", w)
			}
			tok := c.storedToken(t, staff.RefreshToken)
			if fam, _ := c.store.Family(tok.Family); fam.Revoked() || !tok.UsedAt.IsZero() {
				t.Errorf("staff family %+v, token %+v changed", fam, tok)
			}
			if len(c.tokens.Issued()) != 1 {
				t.Error("a client session was issued for a staff token")
			}
		})
	}
}

func TestRefresh_ClientFamilyRefusedBeforeAnyWrite(t *testing.T) {
	t.Parallel()
	for mode, setUp := range audienceModes {
		t.Run(mode, func(t *testing.T) {
			t.Parallel()
			c := newClientHarness(t)
			login := c.signInByCode(t, "cliente@ex.com")
			next, err := c.client.RefreshClient(context.Background(), appidentity.RefreshInput{RefreshToken: login.Refresh.Reveal()})
			if err != nil {
				t.Fatal(err)
			}
			c.clock.Advance(time.Hour) // login's token is now a reuse on any route
			setUp(c)
			before := len(c.store.Calls())

			for name, token := range map[string]string{"live": next.Refresh.Reveal(), "used": login.Refresh.Reveal()} {
				if _, err := c.refresh(token); !errors.Is(err, shared.ErrUnauthenticated) {
					t.Errorf("Refresh(%s client token): %v, want ErrUnauthenticated", name, err)
				}
				in := appidentity.SwitchTenantInput{RefreshToken: token, TenantID: shared.TenantID(c.ids.NewID())}
				if _, err := c.svc.SwitchTenant(context.Background(), in); !errors.Is(err, shared.ErrUnauthenticated) {
					t.Errorf("SwitchTenant(%s client token): %v, want ErrUnauthenticated", name, err)
				}
				if err := c.svc.Logout(context.Background(), appidentity.LogoutInput{RefreshToken: token}); err != nil {
					t.Errorf("Logout(%s client token): %v", name, err)
				}
			}

			if w := writesIn(c.store.Calls()[before:]); len(w) != 0 {
				t.Errorf("a client token on the staff routes wrote %v", w)
			}
			if fam, _ := c.store.Family(c.refreshOf(t, next).Family); fam.Revoked() {
				t.Error("the staff routes revoked a client family")
			}
			if len(c.deny.JTIs()) != 0 {
				t.Errorf("denied %v", c.deny.JTIs())
			}
		})
	}
}

func TestLogoutClient_RevokesTheFamily(t *testing.T) {
	t.Parallel()
	c := newClientHarness(t)
	login := c.signInByCode(t, "cliente@ex.com")
	ctx, cancel := context.WithCancel(context.Background())
	cancel() // the client hung up; the logout still finishes

	if err := c.client.LogoutClient(ctx, login.Refresh.Reveal()); err != nil {
		t.Fatal(err)
	}

	tok := c.refreshOf(t, login)
	if fam, _ := c.store.Family(tok.Family); !fam.Revoked() {
		t.Error("family not revoked")
	}
	denied := c.deny.Denied()
	if len(denied) != 1 || !slices.Equal(denied[0].JTIs, []shared.ID{tok.AccessJTI}) || denied[0].CtxErr != nil {
		t.Errorf("denied = %+v", denied)
	}
	if _, err := c.client.RefreshClient(context.Background(), appidentity.RefreshInput{RefreshToken: login.Refresh.Reveal()}); !errors.Is(err, shared.ErrUnauthenticated) {
		t.Errorf("refresh after logout: %v", err)
	}
	for _, token := range []string{"", "nope", shared.Secret{9}.Reveal()} {
		if err := c.client.LogoutClient(context.Background(), token); err != nil {
			t.Errorf("LogoutClient(%q): %v", token, err)
		}
	}
	c.store.Fail("RefreshTokenByHash", errBoom)
	if err := c.client.LogoutClient(context.Background(), login.Refresh.Reveal()); !errors.Is(err, errBoom) {
		t.Errorf("store failure: %v", err)
	}
}

// ---- ClientProfile and RenameClient ----

func clientCtx(t *testing.T, id shared.ClientAccountID) context.Context {
	t.Helper()
	p, err := shared.NewClientPrincipal(id)
	if err != nil {
		t.Fatal(err)
	}
	return authz.WithPrincipal(context.Background(), p)
}

func TestClientProfile_StaffRefused(t *testing.T) {
	t.Parallel()
	c := newClientHarness(t)
	s := c.signInByCode(t, "cliente@ex.com")
	staff, err := shared.NewBackofficePrincipal(shared.UserID(c.ids.NewID()), shared.TenantID{}, "")
	if err != nil {
		t.Fatal(err)
	}
	storePage := appshared.WithScope(context.Background(), appshared.Scope{TenantID: shared.TenantID(c.ids.NewID()), Store: true})
	clientOnStorePage := authz.WithPrincipal(storePage, c.lastClaims(t).Principal)

	for name, tc := range map[string]struct {
		ctx  context.Context
		want error
	}{
		"nobody":                 {context.Background(), shared.ErrUnauthenticated},
		"staff":                  {authz.WithPrincipal(context.Background(), staff), shared.ErrForbidden},
		"client on a store page": {clientOnStorePage, authz.ErrScopeMismatch},
	} {
		if _, err := c.client.ClientProfile(tc.ctx); !errors.Is(err, tc.want) {
			t.Errorf("ClientProfile as %s: %v, want %v", name, err, tc.want)
		}
		if _, err := c.client.RenameClient(tc.ctx, "Bruno", 1); !errors.Is(err, tc.want) {
			t.Errorf("RenameClient as %s: %v, want %v", name, err, tc.want)
		}
	}
	if accts := c.accounts.Accounts(); len(accts) != 1 || accts[0].Name != "" || accts[0].Version != 1 {
		t.Errorf("accounts = %+v; a refused rename changed one", accts)
	}

	v, err := c.client.ClientProfile(clientCtx(t, s.Account.ID))
	if err != nil {
		t.Fatal(err)
	}
	if v.ID != s.Account.ID || !slices.Equal(v.Emails, []string{"cliente@ex.com"}) || v.Google || v.Version != 1 {
		t.Errorf("profile = %+v", v)
	}
	if _, err := c.client.ClientProfile(clientCtx(t, shared.ClientAccountID(c.ids.NewID()))); !errors.Is(err, shared.ErrUnauthenticated) {
		t.Errorf("an account that is gone: %v", err)
	}
}

func TestRenameClient(t *testing.T) {
	t.Parallel()
	c := newClientHarness(t)
	s := c.signInByCode(t, "cliente@ex.com")
	ctx := clientCtx(t, s.Account.ID)

	v, err := c.client.RenameClient(ctx, "  Bruno Lima ", 1)
	if err != nil {
		t.Fatal(err)
	}
	if v.Name != "Bruno Lima" || v.Version != 2 {
		t.Errorf("renamed = %+v", v)
	}
	if _, err := c.client.RenameClient(ctx, "Outro", 1); !errors.Is(err, shared.ErrVersionConflict) {
		t.Errorf("stale version: %v", err)
	}
	if _, err := c.client.RenameClient(ctx, "x\ny", 2); !errors.Is(err, shared.ErrInvalid) {
		t.Errorf("bad name: %v", err)
	}
	cleared, err := c.client.RenameClient(ctx, " ", 2)
	if err != nil || cleared.Name != "" || cleared.Version != 3 {
		t.Errorf("clearing = %+v, %v", cleared, err)
	}
	c.accounts.Fail("Update", errBoom)
	if _, err := c.client.RenameClient(ctx, "Bruno", 3); !errors.Is(err, errBoom) {
		t.Errorf("store failure: %v", err)
	}
}
