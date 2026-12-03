package shipping

import (
	"context"
	"crypto/subtle"
	"errors"
	"fmt"

	appshared "github.com/bergsantana/encomendo/backend/internal/app/shared"
	"github.com/bergsantana/encomendo/backend/internal/app/shared/authz"
	"github.com/bergsantana/encomendo/backend/internal/domain/identity"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
	"github.com/bergsantana/encomendo/backend/internal/domain/shipping"
)

// providerErrorAccessDenied is the OAuth error Melhor Envio sends when the
// owner refuses on its page.
const providerErrorAccessDenied = "access_denied"

// Connection reads the Melhor Envio link for the owner: the account, who
// connected and when, and the balance. It needs shipping:connect. A balance
// Melhor Envio could not give is nil, never an error; with no connection the
// view's state is "none".
func (s *Service) Connection(ctx context.Context) (ConnectionView, error) {
	by, err := authz.Require(ctx, identity.PermShippingConnect)
	if err != nil {
		return ConnectionView{}, err
	}
	var (
		conn  *shipping.Connection
		found bool
	)
	err = s.d.Tx.WithinTx(ctx, func(ctx context.Context) error {
		var err error
		conn, found, err = s.d.Connections.Get(ctx)
		return err
	})
	if err != nil {
		return ConnectionView{}, fmt.Errorf("read the connection: %w", err)
	}
	now := s.d.Clock.Now()
	view := ConnectionView{Summary: s.summarize(conn, found, now)}
	if !found {
		return view, nil
	}
	view.AccountName, view.AccountEmail = conn.AccountName(), conn.AccountEmail()
	view.ConnectedBy, view.ConnectedAt, view.AccessExpires = conn.ConnectedBy(), conn.ConnectedAt(), conn.AccessExpires()
	if s.d.Provider != nil && conn.Usable(now) {
		view.Balance = s.balanceOf(ctx, by.TenantID(), conn)
	}
	return view, nil
}

// balanceOf asks Melhor Envio for the balance, nil when it cannot say.
func (s *Service) balanceOf(ctx context.Context, tenant shared.TenantID, conn *shipping.Connection) *shared.Money {
	access, err := s.openToken(tenant, conn.Access(), SlotAccess)
	if err != nil {
		return nil
	}
	bal, err := s.d.Provider.Balance(ctx, access)
	if err != nil {
		if errors.Is(err, ErrProviderUnauthorized) {
			s.markRefused(ctx)
		}
		return nil
	}
	return &bal
}

// StartConnect begins "Conectar Melhor Envio". It needs shipping:connect and
// a Provider (ErrMelhorEnvioOff otherwise). It draws a state and a browser
// binding, keeps the state's hash with the store, the user and the binding's
// hash for OAuthStateTTL, and returns the authorize address and the binding
// the handler sets as a __Host- cookie. Without that cookie the callback
// refuses: an authorize link sent to someone else cannot link their account
// to this store.
func (s *Service) StartConnect(ctx context.Context) (ConnectStart, error) {
	by, err := authz.Require(ctx, identity.PermShippingConnect)
	if err != nil {
		return ConnectStart{}, err
	}
	if s.d.Provider == nil {
		return ConnectStart{}, ErrMelhorEnvioOff
	}
	state, err := s.d.Secrets.NewSecret(ctx)
	if err != nil {
		return ConnectStart{}, fmt.Errorf("draw the OAuth state: %w", err)
	}
	binding, err := s.d.Secrets.NewSecret(ctx)
	if err != nil {
		return ConnectStart{}, fmt.Errorf("draw the OAuth binding: %w", err)
	}
	st := OAuthState{Tenant: by.TenantID(), User: by.UserID(), Binding: binding.Hash(), IssuedAt: s.d.Clock.Now()}
	if err := s.d.OAuth.Put(ctx, state.Hash(), st, OAuthStateTTL); err != nil {
		return ConnectStart{}, fmt.Errorf("keep the OAuth state: %w", err)
	}
	return ConnectStart{AuthorizeURL: s.d.Provider.AuthorizeURL(state.Reveal()), Binding: binding}, nil
}

// CompleteConnect finishes the OAuth the callback received. It has no
// principal and no store in its input: the state, which serves once, names
// the store and the user, and sets the scope the rest runs in (ADR 0009). It
// returns:
//   - OutcomeExpired for a state that is unknown, used, older than
//     OAuthStateTTL or started in another browser (the binding differs);
//   - OutcomeDenied when the owner refused, OutcomeFailed for any other
//     error Melhor Envio sent or when the code gives no tokens;
//   - OutcomeForbidden unless the store is active and the user and the
//     membership exist and allow shipping:connect, read afresh as the authn
//     middleware does (M3), before the code is exchanged and again before
//     the tokens are saved;
//   - OutcomeConnected after sealing the tokens, bound to the store and slot.
//
// The error is for infrastructure that failed (the state store, the
// database), never for an outcome.
func (s *Service) CompleteConnect(ctx context.Context, in CallbackInput) (CallbackOutcome, error) {
	if s.d.Provider == nil {
		return "", ErrMelhorEnvioOff
	}
	st, outcome, err := s.takeState(ctx, in)
	if err != nil || outcome != "" {
		return outcome, err
	}
	if in.ProviderError != "" {
		return providerOutcome(in.ProviderError), nil
	}
	ctx = appshared.WithScope(ctx, appshared.Scope{TenantID: st.Tenant, UserID: st.User})
	if ok, err := s.mayConnect(ctx, st); err != nil || !ok {
		return OutcomeForbidden, err
	}
	tokens, account, err := s.exchange(ctx, in.Code)
	if err != nil {
		return OutcomeFailed, nil //nolint:nilerr // a refused or unreachable Melhor Envio is the outcome "failed", not a server error; the handler redirects
	}
	return s.saveConnection(ctx, st, tokens, account)
}

func providerOutcome(code string) CallbackOutcome {
	if code == providerErrorAccessDenied {
		return OutcomeDenied
	}
	return OutcomeFailed
}

// takeState consumes the callback's state and checks what binds it. A
// non-empty outcome ends the callback.
func (s *Service) takeState(ctx context.Context, in CallbackInput) (OAuthState, CallbackOutcome, error) {
	state, err := shared.ParseSecret(in.State)
	if err != nil || in.Binding == (shared.Secret{}) {
		return OAuthState{}, OutcomeExpired, nil //nolint:nilerr // a malformed state is the same as an unknown one
	}
	st, found, err := s.d.OAuth.Take(ctx, state.Hash())
	if err != nil {
		return OAuthState{}, "", fmt.Errorf("take the OAuth state: %w", err)
	}
	bound := in.Binding.Hash()
	if !found || s.d.Clock.Now().Sub(st.IssuedAt) > OAuthStateTTL || subtle.ConstantTimeCompare(bound[:], st.Binding[:]) != 1 {
		return OAuthState{}, OutcomeExpired, nil
	}
	return st, "", nil
}

// mayConnect reads, in the callback's scope, whether the user may connect the
// store now: the store is active and the user and the membership exist and
// grant shipping:connect.
func (s *Service) mayConnect(ctx context.Context, st OAuthState) (bool, error) {
	var ok bool
	err := s.d.Tx.WithinTx(ctx, func(ctx context.Context) error {
		a, err := s.d.Access.AccessIn(ctx, st.Tenant, st.User)
		ok = a.Allows(identity.PermShippingConnect)
		return err
	})
	if err != nil {
		return false, fmt.Errorf("check the user's access: %w", err)
	}
	return ok, nil
}

// exchange trades the code for tokens and reads the account they open.
func (s *Service) exchange(ctx context.Context, code string) (Tokens, Account, error) {
	tokens, err := s.d.Provider.Exchange(ctx, code)
	if err != nil {
		return Tokens{}, Account{}, fmt.Errorf("exchange the OAuth code: %w", err)
	}
	account, err := s.d.Provider.Account(ctx, tokens.Access)
	if err != nil {
		return Tokens{}, Account{}, fmt.Errorf("read the Melhor Envio account: %w", err)
	}
	return tokens, account, nil
}

// saveConnection seals the tokens and stores the link in the user's scope, as
// the user: the access check is made once more in the same transaction,
// because the user may have been removed while Melhor Envio answered.
func (s *Service) saveConnection(ctx context.Context, st OAuthState, tokens Tokens, account Account) (CallbackOutcome, error) {
	access, err := s.seal(st.Tenant, tokens.Access, SlotAccess)
	if err != nil {
		return "", err
	}
	refresh, err := s.seal(st.Tenant, tokens.Refresh, SlotRefresh)
	if err != nil {
		return "", err
	}
	now := s.d.Clock.Now()
	spec := shipping.ConnectSpec{
		Tenant: st.Tenant, Access: access, Refresh: refresh,
		AccessExpires: now.Add(tokens.AccessExpiresIn), RefreshExpires: now.Add(shipping.RefreshTokenLife),
		AccountName: account.Name, AccountEmail: account.Email, By: st.User, Now: now,
	}
	outcome := OutcomeConnected
	err = s.d.Tx.WithinTx(ctx, func(ctx context.Context) error {
		a, err := s.d.Access.AccessIn(ctx, st.Tenant, st.User)
		if err != nil {
			return fmt.Errorf("check the user's access: %w", err)
		}
		if !a.Allows(identity.PermShippingConnect) {
			outcome = OutcomeForbidden
			return nil
		}
		return s.storeConnection(ctx, spec)
	})
	if err != nil {
		return "", err
	}
	if outcome == OutcomeConnected {
		s.dropQuotes(ctx, st.Tenant)
	}
	return outcome, nil
}

// storeConnection makes the link, or replaces the tokens of the one there.
func (s *Service) storeConnection(ctx context.Context, spec shipping.ConnectSpec) error {
	c, found, err := s.d.Connections.Get(ctx)
	if err != nil {
		return fmt.Errorf("read the connection: %w", err)
	}
	if found {
		err = c.Reconnect(spec)
	} else {
		c, err = shipping.Connect(spec)
	}
	if err != nil {
		return err
	}
	if err := s.d.Connections.Save(ctx, c); err != nil {
		return fmt.Errorf("save the connection: %w", err)
	}
	return nil
}

// Disconnect deletes the store's Melhor Envio link and its cached quotes. It
// needs shipping:connect. Labels already bought stay valid at Melhor Envio;
// the poll stops for the store until it connects again (ADR 0038).
func (s *Service) Disconnect(ctx context.Context) error {
	by, err := authz.Require(ctx, identity.PermShippingConnect)
	if err != nil {
		return err
	}
	err = s.d.Tx.WithinTx(ctx, func(ctx context.Context) error { return s.d.Connections.Delete(ctx) })
	if err != nil {
		return fmt.Errorf("delete the connection: %w", err)
	}
	s.dropQuotes(ctx, by.TenantID())
	return nil
}

// accessToken opens the connection's access token for a use case in the
// caller's scope: ErrNotConnected without a link, ErrReconnect when it needs
// the owner (state or expiry). The Secret is for one Provider call.
func (s *Service) accessToken(ctx context.Context, tenant shared.TenantID) (Secret, error) {
	var sealed shipping.Sealed
	err := s.d.Tx.WithinTx(ctx, func(ctx context.Context) error {
		c, found, err := s.d.Connections.Get(ctx)
		if err != nil {
			return fmt.Errorf("read the connection: %w", err)
		}
		switch {
		case !found:
			return ErrNotConnected
		case !c.Usable(s.d.Clock.Now()):
			return ErrReconnect
		}
		sealed = c.Access()
		return nil
	})
	if err != nil {
		return Secret{}, err
	}
	return s.openToken(tenant, sealed, SlotAccess)
}
