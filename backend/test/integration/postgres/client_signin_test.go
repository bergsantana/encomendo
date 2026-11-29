//go:build integration

package postgres_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/bergsantana/encomendo/backend/internal/adapter/auth"
	"github.com/bergsantana/encomendo/backend/internal/adapter/postgres"
	"github.com/bergsantana/encomendo/backend/internal/adapter/system"
	appidentity "github.com/bergsantana/encomendo/backend/internal/app/identity"
	"github.com/bergsantana/encomendo/backend/internal/app/identity/fake"
	"github.com/bergsantana/encomendo/backend/internal/domain/identity"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// Client sign-in end to end on the real repositories (ADR 0033): the
// client service with Postgres for accounts, codes and families, and fakes
// only for what is not Postgres (Google, the mailer, Redis).

type clientStack struct {
	idStack
	client *appidentity.ClientService
	codes  *fake.LoginCodeMailer
}

func newClientService(t *testing.T) clientStack {
	t.Helper()
	s := identityStack(t)
	svc, err := appidentity.NewService(s.deps)
	if err != nil {
		t.Fatal(err)
	}
	s.svc = svc
	key, err := auth.DeriveLoginCodeKey(s.deps.ResetCodeKey)
	if err != nil {
		t.Fatal(err)
	}
	mail := fake.NewLoginCodeMailer()
	client, err := appidentity.NewClientService(s.deps, appidentity.ClientDeps{
		Accounts: postgres.NewClientAccounts(system.NewIDs()), Codes: postgres.NewLoginCodes(),
		Google: fake.NewGoogleVerifier(), Mailer: mail, OneTime: fake.NewOneTimeTokens(s.clock),
		SendLimit: fake.NewCodeSendLimiter(), LoginCodeKey: key,
	})
	if err != nil {
		t.Fatal(err)
	}
	return clientStack{idStack: s, client: client, codes: mail}
}

func (c clientStack) requestCode(t *testing.T, email string) identity.LoginCode {
	t.Helper()
	if err := c.client.RequestEmailCode(context.Background(), appidentity.EmailCodeInput{Email: email}); err != nil {
		t.Fatalf("RequestEmailCode: %v", err)
	}
	sent := c.codes.Sent()
	return sent[len(sent)-1].Code
}

func (c clientStack) verify(email string, code string, ip string) (appidentity.ClientSession, error) {
	return c.client.VerifyEmailCode(context.Background(), appidentity.VerifyCodeInput{
		Email: email, Code: code, ClientIP: ipPseudonym(ip),
	})
}

func (c clientStack) signIn(t *testing.T) (string, appidentity.ClientSession) {
	t.Helper()
	email := "cliente-" + suffix() + "@teste.encomendo.com.br"
	s, err := c.verify(email, c.requestCode(t, email).Reveal(), "ip-a")
	if err != nil {
		t.Fatalf("VerifyEmailCode: %v", err)
	}
	return email, s
}

func (c clientStack) refresh(token string) (appidentity.ClientSession, error) {
	return c.client.RefreshClient(context.Background(), appidentity.RefreshInput{RefreshToken: token})
}

// wrongCode is a well-formed code other than code.
func wrongCode(code identity.LoginCode) string {
	if code.Reveal() == "000000" {
		return "111111"
	}
	return "000000"
}

func TestClientSignIn_OnPostgres_ReuseRevokesTheFamily(t *testing.T) {
	t.Parallel()
	c := newClientService(t)
	_, first := c.signIn(t)
	second, err := c.refresh(first.Refresh.Reveal())
	if err != nil || second.Account.ID != first.Account.ID {
		t.Fatalf("rotation: %+v, %v", second.Account, err)
	}
	c.clock.Advance(3 * time.Minute) // past the retry window (ADR 0013)

	if _, err := c.refresh(first.Refresh.Reveal()); !errors.Is(err, shared.ErrUnauthenticated) {
		t.Fatalf("a reused client token: %v, want ErrUnauthenticated", err)
	}
	if _, err := c.refresh(second.Refresh.Reveal()); !errors.Is(err, shared.ErrUnauthenticated) {
		t.Errorf("the successor after reuse: %v; the reuse must revoke the whole family", err)
	}
	if denied := c.deny.Denied(); len(denied) == 0 || len(denied[len(denied)-1].JTIs) != 2 {
		t.Errorf("denied = %+v; want both access tokens of the family stopped", denied)
	}
}

// TestClientSignIn_OnPostgres_StaffAndClientTokensApart: a client refresh
// token on the staff route, or a staff one on the client route, is an
// unknown token that changes nothing; logging out with the wrong one ends
// neither login.
func TestClientSignIn_OnPostgres_StaffAndClientTokensApart(t *testing.T) {
	t.Parallel()
	c := newClientService(t)
	staff := signUp(t, c.svc)
	_, client := c.signIn(t)

	if _, err := c.refresh(staff.RefreshToken); !errors.Is(err, shared.ErrUnauthenticated) {
		t.Errorf("a staff token on the client route: %v", err)
	}
	if _, err := c.svc.Refresh(context.Background(), appidentity.RefreshInput{RefreshToken: client.Refresh.Reveal()}); !errors.Is(err, shared.ErrUnauthenticated) {
		t.Errorf("a client token on the staff route: %v", err)
	}
	if err := c.client.LogoutClient(context.Background(), staff.RefreshToken); err != nil {
		t.Fatal(err)
	}
	if err := c.svc.Logout(context.Background(), appidentity.LogoutInput{RefreshToken: client.Refresh.Reveal()}); err != nil {
		t.Fatal(err)
	}
	if _, err := c.svc.Refresh(context.Background(), appidentity.RefreshInput{RefreshToken: staff.RefreshToken}); err != nil {
		t.Errorf("the staff login after the crossed calls: %v", err)
	}
	if _, err := c.refresh(client.Refresh.Reveal()); err != nil {
		t.Errorf("the client login after the crossed calls: %v", err)
	}
}

// TestVerifyEmailCode_OnPostgres_RacingWrongCodesCountEachOnce: the email's
// advisory lock runs the checks one at a time, so of twelve wrong codes at
// once exactly five are counted, and the rest find the code used up.
func TestVerifyEmailCode_OnPostgres_RacingWrongCodesCountEachOnce(t *testing.T) {
	t.Parallel()
	c := newClientService(t)
	email := "cliente-" + suffix() + "@teste.encomendo.com.br"
	wrong := wrongCode(c.requestCode(t, email))
	calls := make([]func() outcome, 12)
	for i := range calls {
		calls[i] = func() outcome {
			_, err := c.verify(email, wrong, "ip-a")
			return outcome{err: err}
		}
	}
	counted, spent := 0, 0
	for _, o := range race(calls...) {
		switch {
		case errors.As(o.err, new(identity.WrongCodeError)):
			counted++
		case errors.Is(o.err, identity.ErrCodeAttempts):
			spent++
		default:
			t.Errorf("a racing wrong code: %v", o.err)
		}
	}
	if counted != identity.MaxLoginAttempts || spent != 12-identity.MaxLoginAttempts {
		t.Errorf("%d counted, %d refused as spent; want %d and %d", counted, spent, identity.MaxLoginAttempts, 12-identity.MaxLoginAttempts)
	}
	var rows int
	if err := env.Seeder(t).DB().QueryRowContext(t.Context(),
		`SELECT count(*) FROM client_login_attempts WHERE email = $1`, email).Scan(&rows); err != nil {
		t.Fatal(err)
	}
	if rows != identity.MaxLoginAttempts {
		t.Errorf("%d attempt rows, want %d", rows, identity.MaxLoginAttempts)
	}
}

// TestVerifyEmailCode_OnPostgres_RacingRightCodesMakeOneAccount: the right
// code raced signs in once and makes one account; the others find it used.
func TestVerifyEmailCode_OnPostgres_RacingRightCodesMakeOneAccount(t *testing.T) {
	t.Parallel()
	c := newClientService(t)
	email := "cliente-" + suffix() + "@teste.encomendo.com.br"
	code := c.requestCode(t, email).Reveal()
	calls := make([]func() outcome, 4)
	for i := range calls {
		calls[i] = func() outcome {
			_, err := c.verify(email, code, "ip-a")
			return outcome{err: err}
		}
	}
	signedIn := 0
	for _, o := range race(calls...) {
		switch {
		case o.err == nil:
			signedIn++
		case !errors.Is(o.err, identity.ErrCodeExpired):
			t.Errorf("a racing right code: %v", o.err)
		}
	}
	var accounts int
	if err := env.Seeder(t).DB().QueryRowContext(t.Context(),
		`SELECT count(*) FROM client_identities WHERE email = $1`, email).Scan(&accounts); err != nil {
		t.Fatal(err)
	}
	if signedIn != 1 || accounts != 1 {
		t.Errorf("%d sign-ins, %d identities; want one of each", signedIn, accounts)
	}
}
