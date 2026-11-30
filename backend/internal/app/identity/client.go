package identity

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/bergsantana/encomendo/backend/internal/app/shared/authz"
	"github.com/bergsantana/encomendo/backend/internal/domain/identity"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// ClientDeps are the ports of client sign-in, on top of the staff Deps.
// Every one is required.
type ClientDeps struct {
	Accounts ClientAccounts
	Codes    LoginCodes
	Google   GoogleVerifier
	Mailer   LoginCodeMailer
	OneTime  OneTimeTokens
	// SendLimit counts the codes sent to each email, on both send paths
	// (ADR 0033, "No residue left").
	SendLimit CodeSendLimiter
	// LoginCodeKey is the server key sign-in codes are stored under (an
	// HMAC, ADR 0033). It must be secret, at least MinResetCodeKeyLength
	// bytes, and not the reset code key itself: adapter/auth derives it from
	// that key with a label, so the two code spaces stay apart.
	LoginCodeKey []byte
}

// ClientService implements ClientUseCases: client sign-in by emailed code
// and by Google, client sessions, and the client's own account (ADR 0033).
// It shares the staff Service's refresh protocol, on families of the client
// audience only.
//
// Sign-in, refresh and logout are public and run in the zero scope, as the
// staff /auth calls do: the client tables are global, and 0021's fence hides
// them only from a store page scope. ClientProfile and RenameClient run in
// the client principal's own scope.
type ClientService struct {
	base      *Service
	accounts  ClientAccounts
	codes     LoginCodes
	google    GoogleVerifier
	mailer    LoginCodeMailer
	oneTime   OneTimeTokens
	sendLimit CodeSendLimiter
	codeKey   []byte
}

// errMissingClientDeps stops the API at start when a client port is missing.
var errMissingClientDeps = errors.New("identity: client sign-in needs every port of ClientDeps")

// NewClientService returns a ClientService over d and c. It returns an
// error for anything NewService refuses, a missing client port, and a login
// code key that is short or equal to the reset code key.
func NewClientService(d Deps, c ClientDeps) (*ClientService, error) {
	base, err := NewService(d)
	if err != nil {
		return nil, err
	}
	if c.Accounts == nil || c.Codes == nil || c.Google == nil || c.Mailer == nil || c.OneTime == nil || c.SendLimit == nil {
		return nil, errMissingClientDeps
	}
	if len(c.LoginCodeKey) < MinResetCodeKeyLength {
		return nil, fmt.Errorf("identity: the login code key has %d bytes, want at least %d", len(c.LoginCodeKey), MinResetCodeKeyLength)
	}
	if bytes.Equal(c.LoginCodeKey, d.ResetCodeKey) {
		return nil, errors.New("identity: the login code key must be derived from the reset code key, not be it")
	}
	return &ClientService{
		base: base, accounts: c.Accounts, codes: c.Codes, google: c.Google,
		mailer: c.Mailer, oneTime: c.OneTime, sendLimit: c.SendLimit, codeKey: c.LoginCodeKey,
	}, nil
}

// signInAttempts bounds how often a sign-in runs again after a concurrent
// one created the same account or identity first: the second run finds it.
const signInAttempts = 2

// retryOnConflict runs fn again while it fails with shared.ErrConflict, at
// most signInAttempts times in all. fn must be a whole transaction.
func retryOnConflict(fn func() error) error {
	var err error
	for range signInAttempts {
		if err = fn(); !errors.Is(err, shared.ErrConflict) {
			return err
		}
	}
	return err
}

// clientRead is what a session or a profile shows: the account and its
// identities.
type clientRead struct {
	account    *identity.ClientAccount
	identities []identity.ClientIdentity
}

func (c *ClientService) read(ctx context.Context, a *identity.ClientAccount) (clientRead, error) {
	ids, err := c.accounts.Identities(ctx, a.ID())
	if err != nil {
		return clientRead{}, fmt.Errorf("read client identities: %w", err)
	}
	return clientRead{account: a, identities: ids}, nil
}

// readByID reads the account with id. A missing one is
// shared.ErrUnauthenticated: a token of an account that is gone.
func (c *ClientService) readByID(ctx context.Context, id shared.ClientAccountID) (clientRead, error) {
	a, err := c.accounts.ByID(ctx, id)
	if errors.Is(err, shared.ErrNotFound) {
		return clientRead{}, fmt.Errorf("client account %v gone: %w", id, shared.ErrUnauthenticated)
	}
	if err != nil {
		return clientRead{}, fmt.Errorf("read client account: %w", err)
	}
	return c.read(ctx, a)
}

func (r clientRead) view() ClientProfileView {
	v := ClientProfileView{ID: r.account.ID(), Name: r.account.Name(), Emails: []string{}, Version: r.account.Version()}
	for _, i := range r.identities {
		switch i.Kind() {
		case identity.ByEmail:
			v.Emails = append(v.Emails, i.Email().String())
		case identity.ByGoogle:
			v.Google = true
		}
	}
	slices.Sort(v.Emails)
	return v
}

// startClientLogin stores a new client family for account and its first
// token, which names no store (ADR 0033).
func (c *ClientService) startClientLogin(ctx context.Context, account shared.ClientAccountID, f freshToken, now time.Time) error {
	fam, err := identity.NewClientRefreshFamily(f.family, account)
	if err != nil {
		return err
	}
	if err := c.base.refresh.CreateClientFamily(ctx, fam); err != nil {
		return fmt.Errorf("create client refresh family: %w", err)
	}
	tok, err := f.in(fam.ID, shared.TenantID{}, now)
	if err != nil {
		return err
	}
	if err := c.base.refresh.InsertRefreshToken(ctx, shared.AudienceClient, tok); err != nil {
		return fmt.Errorf("store client refresh token: %w", err)
	}
	return nil
}

// issueClient signs the client access token (aud client, no store) after
// the session's transaction committed.
func (c *ClientService) issueClient(ctx context.Context, r clientRead, f freshToken, now time.Time) (ClientSession, error) {
	p, err := shared.NewClientPrincipal(r.account.ID())
	if err != nil {
		// A stored account always has an id: a bug, so a 500, never a 401.
		return ClientSession{}, fmt.Errorf("client session: %s", err.Error())
	}
	expires := now.Add(identity.AccessTokenLifetime)
	access, err := c.base.tokens.Issue(ctx, AccessClaims{Principal: p, JTI: f.jti, IssuedAt: now, ExpiresAt: expires})
	if err != nil {
		return ClientSession{}, fmt.Errorf("issue client access token: %w", err)
	}
	return ClientSession{
		AccessToken: access, AccessExpiresAt: expires,
		Refresh: f.secret, RefreshExpiresAt: now.Add(identity.RefreshTokenLifetime),
		Account: r.view(),
	}, nil
}

// RefreshClient trades a client refresh token for a new client session,
// with the rotation, retry and reuse rules of the staff Refresh (ADR 0013).
// A staff token, a malformed, unknown, expired or revoked one, and one whose
// account is gone are shared.ErrUnauthenticated and change nothing; a reused
// one revokes its family first. A store failure is returned as it is.
func (c *ClientService) RefreshClient(ctx context.Context, in RefreshInput) (ClientSession, error) {
	var read clientRead
	kind := rotationKind{
		aud:   shared.AudienceClient,
		scope: func(ctx context.Context, _ identity.RefreshFamily) context.Context { return publicScope(ctx) },
		prepare: func(ctx context.Context, fam identity.RefreshFamily, _ identity.RefreshToken) (shared.TenantID, error) {
			r, err := c.readByID(ctx, fam.ClientAccount)
			read = r
			return shared.TenantID{}, err
		},
	}
	fresh, now, err := c.base.rotateFamily(ctx, in.RefreshToken, kind)
	if err != nil {
		return ClientSession{}, err
	}
	return c.issueClient(ctx, read, fresh, now)
}

// LogoutClient ("Sair") revokes the family of the client refresh token and
// denylists its recent access tokens. It succeeds for a missing, malformed
// or unknown token and for a staff one, which it leaves alone (the endpoint
// always answers 204), and returns only store failures. It finishes even
// when the client drops the connection.
func (c *ClientService) LogoutClient(ctx context.Context, refresh string) error {
	return c.base.logout(ctx, shared.AudienceClient, refresh, shared.ID{})
}

// ClientProfile returns the caller's account (GET /api/v1/me). It returns
// what authz.RequireClient refuses: shared.ErrUnauthenticated without a
// caller, and an error matching shared.ErrForbidden for a staff one.
func (c *ClientService) ClientProfile(ctx context.Context) (ClientProfileView, error) {
	p, err := authz.RequireClient(ctx)
	if err != nil {
		return ClientProfileView{}, err
	}
	var r clientRead
	err = c.base.tx.WithinTx(ctx, func(ctx context.Context) error {
		r, err = c.readByID(ctx, p.ClientAccountID())
		return err
	})
	if err != nil {
		return ClientProfileView{}, err
	}
	return r.view(), nil
}

// DeleteClientAccount ("Excluir minha conta") deletes the calling client
// account (ADR 0034). In one transaction it revokes every refresh family
// of the account, so every device's session ends, then deletes the
// account: its orders are unlinked in every store, which keeps them and
// its customer records, and its tracking links keep working. After commit
// it denylists the recent access tokens of those families and accessJTI,
// the caller's own, on a context the request's end does not cancel. A
// failure leaves the families and the account as they were. It returns
// what ClientProfile refuses, shared.ErrUnauthenticated for an account
// that is already gone, and store failures.
func (c *ClientService) DeleteClientAccount(ctx context.Context, accessJTI shared.ID) error {
	p, err := authz.RequireClient(ctx)
	if err != nil {
		return err
	}
	now := c.base.clock.Now()
	var jtis []shared.ID
	err = c.base.tx.WithinTx(ctx, func(ctx context.Context) error {
		revoked, err := c.base.refresh.RevokeClientFamilies(ctx, p.ClientAccountID(), now, now.Add(-identity.DenylistWindow))
		if err != nil {
			return fmt.Errorf("revoke client families: %w", err)
		}
		jtis = revoked
		err = c.accounts.Delete(ctx, p.ClientAccountID())
		if errors.Is(err, shared.ErrNotFound) {
			return fmt.Errorf("client account %v gone: %w", p.ClientAccountID(), shared.ErrUnauthenticated)
		}
		if err != nil {
			return fmt.Errorf("delete client account: %w", err)
		}
		return nil
	})
	if err != nil {
		return err
	}
	if !accessJTI.IsZero() {
		jtis = append(jtis, accessJTI)
	}
	dctx, cancel := detached(ctx)
	defer cancel()
	c.base.deny(dctx, jtis, now)
	return nil
}

// RenameClient sets the caller's name ("Seu nome"; blank clears it) on the
// account at version (PUT /api/v1/me). It returns what ClientProfile
// refuses, a ValidationError on "name", and shared.ErrVersionConflict when
// the account is no longer at version.
func (c *ClientService) RenameClient(ctx context.Context, name string, version int) (ClientProfileView, error) {
	p, err := authz.RequireClient(ctx)
	if err != nil {
		return ClientProfileView{}, err
	}
	var r clientRead
	err = c.base.tx.WithinTx(ctx, func(ctx context.Context) error {
		a, err := c.accounts.ByID(ctx, p.ClientAccountID())
		if errors.Is(err, shared.ErrNotFound) {
			return fmt.Errorf("client account %v gone: %w", p.ClientAccountID(), shared.ErrUnauthenticated)
		}
		if err != nil {
			return fmt.Errorf("read client account: %w", err)
		}
		if a.Version() != version {
			return shared.ErrVersionConflict
		}
		if err := a.Rename(name); err != nil {
			return err
		}
		if err := c.accounts.Update(ctx, a); err != nil {
			return fmt.Errorf("rename client account: %w", err)
		}
		r, err = c.readByID(ctx, p.ClientAccountID())
		return err
	})
	if err != nil {
		return ClientProfileView{}, err
	}
	return r.view(), nil
}
