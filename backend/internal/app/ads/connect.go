package ads

import (
	"cmp"
	"context"
	"crypto/subtle"
	"errors"
	"fmt"
	"slices"

	appshared "github.com/bergsantana/encomendo/backend/internal/app/shared"
	"github.com/bergsantana/encomendo/backend/internal/app/shared/authz"
	"github.com/bergsantana/encomendo/backend/internal/domain/ads"
	"github.com/bergsantana/encomendo/backend/internal/domain/billing"
	"github.com/bergsantana/encomendo/backend/internal/domain/identity"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// providerErrorAccessDenied is the OAuth error Meta sends when the Dono
// refuses on its dialog.
const providerErrorAccessDenied = "access_denied"

// Connection reads the store's Meta connection for Configurações › Anúncios.
// It needs ads:read and META_ENABLED (ErrMetaOff otherwise). With no
// connection the view's state is StateNone; a token past its expiry reads
// needs_reconnect. It never calls Meta and never returns a token.
func (s *Service) Connection(ctx context.Context) (ConnectionView, error) {
	if _, err := s.require(ctx, identity.PermAdsRead); err != nil {
		return ConnectionView{}, err
	}
	if s.d.Connector == nil {
		return ConnectionView{}, ErrMetaOff
	}
	c, found, err := s.read(ctx)
	if err != nil {
		return ConnectionView{}, err
	}
	return s.view(c, found), nil
}

func (s *Service) view(c *ads.Connection, found bool) ConnectionView {
	if !found {
		return ConnectionView{State: StateNone}
	}
	return ConnectionView{State: c.StateAt(s.d.Clock.Now()), Choice: c.Choice(), ConnectedAt: c.ConnectedAt()}
}

// read returns the store's connection, in its own transaction.
func (s *Service) read(ctx context.Context) (*ads.Connection, bool, error) {
	var (
		c     *ads.Connection
		found bool
	)
	err := s.d.Tx.WithinTx(ctx, func(ctx context.Context) error {
		var err error
		c, found, err = s.d.Connections.Get(ctx)
		return err
	})
	if err != nil {
		return nil, false, fmt.Errorf("read the Meta connection: %w", err)
	}
	return c, found, nil
}

// StartConnect begins "Conectar a Meta". It needs ads:connect and
// META_ENABLED (ErrMetaOff otherwise). It draws a state and a browser
// binding, keeps the state's hash with the store, the user and the binding's
// hash for OAuthStateTTL, and returns the dialog's address and the binding
// the handler sets as a __Host- cookie. Without that cookie the callback
// refuses: a login link sent to someone else cannot link their Meta
// business to this store.
func (s *Service) StartConnect(ctx context.Context) (ConnectStart, error) {
	by, err := s.require(ctx, identity.PermAdsConnect)
	if err != nil {
		return ConnectStart{}, err
	}
	if s.d.Connector == nil {
		return ConnectStart{}, ErrMetaOff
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
	return ConnectStart{AuthorizeURL: s.d.Connector.AuthorizeURL(state.Reveal()), Binding: binding}, nil
}

// CompleteConnect finishes the login the callback received. It has no
// principal and no store in its input: the state, which serves once, names
// the store and the user, and sets the scope the rest runs in (ADR 0009). It
// returns:
//   - OutcomeExpired for a state that is unknown, used, older than
//     OAuthStateTTL or started in another browser (the binding differs);
//   - OutcomeDenied when the Dono refused, OutcomeFailed for any other error
//     Meta sent, or when the code gives no token or no business (with the
//     exchange's error, when there is one, for the handler to log);
//   - OutcomeForbidden unless the store is active and the user and the
//     membership exist and allow ads:connect, read afresh before the code is
//     exchanged and again before the token is saved, and the store's plan
//     includes Anúncios when the code is exchanged (ADR 0049 section 9);
//   - OutcomeConnected after sealing the token, bound to the store. The
//     connection is then choosing: a new login forgets earlier picks.
//
// The error is for what failed (the state store, the database, Meta's
// exchange) and comes with OutcomeFailed or OutcomeForbidden; the handler
// logs it and redirects all the same. With META_ENABLED off it is ErrMetaOff.
func (s *Service) CompleteConnect(ctx context.Context, in CallbackInput) (CallbackOutcome, error) {
	if s.d.Connector == nil {
		return "", ErrMetaOff
	}
	st, outcome, err := s.takeState(ctx, in)
	if err != nil || outcome != "" {
		return outcome, err
	}
	if in.ProviderError != "" {
		if in.ProviderError == providerErrorAccessDenied {
			return OutcomeDenied, nil
		}
		return OutcomeFailed, nil
	}
	ctx = appshared.WithScope(ctx, appshared.Scope{TenantID: st.Tenant, UserID: st.User})
	if ok, err := s.mayConnect(ctx, st); err != nil || !ok {
		return OutcomeForbidden, err
	}
	login, err := s.d.Connector.ExchangeCode(ctx, in.Code)
	if err != nil {
		return OutcomeFailed, fmt.Errorf("exchange the Meta code: %w", err)
	}
	if login.Access.IsZero() || login.BusinessID == "" {
		return OutcomeFailed, nil
	}
	return s.saveConnection(ctx, st, login)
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

// mayConnect reads, in the callback's scope, whether the user may connect
// the store now, and whether its plan still includes Anúncios: the plan may
// have changed since the login began (ADR 0049 section 9).
func (s *Service) mayConnect(ctx context.Context, st OAuthState) (bool, error) {
	var ok bool
	err := s.d.Tx.WithinTx(ctx, func(ctx context.Context) error {
		a, err := s.d.Access.AccessIn(ctx, st.Tenant, st.User)
		ok = a.Allows(identity.PermAdsConnect)
		return err
	})
	if err != nil {
		return false, fmt.Errorf("check the user's access: %w", err)
	}
	if !ok {
		return false, nil
	}
	err = s.inPlan(ctx, st.Tenant)
	if errors.Is(err, billing.ErrFeatureNotInPlan) {
		return false, nil
	}
	return err == nil, err
}

// saveConnection seals the token and stores the connection in the user's
// scope: the access check is made once more in the same transaction, because
// the user may have been removed while Meta answered.
func (s *Service) saveConnection(ctx context.Context, st OAuthState, login Login) (CallbackOutcome, error) {
	sealed, err := s.seal(st.Tenant, login.Access)
	if err != nil {
		return "", err
	}
	now := s.d.Clock.Now()
	spec := ads.ConnectSpec{Tenant: st.Tenant, Token: sealed, BusinessID: login.BusinessID, By: st.User, Now: now}
	if login.ExpiresIn > 0 {
		spec.TokenExpires = now.Add(login.ExpiresIn)
	}
	outcome := OutcomeConnected
	err = s.d.Tx.WithinTx(ctx, func(ctx context.Context) error {
		a, err := s.d.Access.AccessIn(ctx, st.Tenant, st.User)
		if err != nil {
			return fmt.Errorf("check the user's access: %w", err)
		}
		if !a.Allows(identity.PermAdsConnect) {
			outcome = OutcomeForbidden
			return nil
		}
		return s.storeConnection(ctx, spec)
	})
	if errors.Is(err, ads.ErrInvalidConnection) {
		// Meta answered a business id that is not one: nothing was kept.
		return OutcomeFailed, nil
	}
	if err != nil {
		return "", err
	}
	if outcome == OutcomeConnected {
		s.connectionChanged(ctx, st.Tenant)
	}
	return outcome, nil
}

// storeConnection makes the connection, or replaces the token of the one
// there.
func (s *Service) storeConnection(ctx context.Context, spec ads.ConnectSpec) error {
	c, found, err := s.d.Connections.Get(ctx)
	if err != nil {
		return fmt.Errorf("read the Meta connection: %w", err)
	}
	if found {
		err = c.Reconnect(spec)
	} else {
		c, err = ads.Connect(spec)
	}
	if err != nil {
		return err
	}
	if err := s.d.Connections.Save(ctx, c); err != nil {
		return fmt.Errorf("save the Meta connection: %w", err)
	}
	return nil
}

// Assets lists, live from Meta, the Pages, ad accounts and datasets the
// store's token reaches, never cached. It needs ads:connect and
// META_ENABLED (ErrMetaOff). It returns ErrNotConnected without a
// connection, ads.ErrReconnectNeeded when the token expired or Meta refuses
// it (the connection is then marked needs_reconnect), and an error matching
// ErrMetaUnavailable or ErrMetaBusy when Meta does not answer.
func (s *Service) Assets(ctx context.Context) (AssetsView, error) {
	if _, err := s.require(ctx, identity.PermAdsConnect); err != nil {
		return AssetsView{}, err
	}
	if s.d.Connector == nil {
		return AssetsView{}, ErrMetaOff
	}
	c, err := s.usable(ctx)
	if err != nil {
		return AssetsView{}, err
	}
	access, err := s.open(c.Tenant(), c.Token())
	if err != nil {
		return AssetsView{}, err
	}
	v, err := s.list(ctx, access)
	if err != nil {
		return AssetsView{}, s.metaFailed(ctx, c, err)
	}
	return v, nil
}

// usable returns the store's connection when its token may be used now:
// ErrNotConnected without one, ads.ErrReconnectNeeded when it was refused or
// expired.
func (s *Service) usable(ctx context.Context) (*ads.Connection, error) {
	c, found, err := s.read(ctx)
	switch {
	case err != nil:
		return nil, err
	case !found:
		return nil, ErrNotConnected
	case !c.Usable(s.d.Clock.Now()):
		return nil, ads.ErrReconnectNeeded
	}
	return c, nil
}

// list reads the three lists from Meta. The datasets are each ad account's,
// once each, by name.
func (s *Service) list(ctx context.Context, access Secret) (AssetsView, error) {
	pages, err := s.d.Connector.ListPages(ctx, access)
	if err != nil {
		return AssetsView{}, fmt.Errorf("list the Pages: %w", err)
	}
	accounts, err := s.d.Connector.ListAdAccounts(ctx, access)
	if err != nil {
		return AssetsView{}, fmt.Errorf("list the ad accounts: %w", err)
	}
	seen := map[string]bool{}
	datasets := []ads.Asset{}
	for _, a := range accounts {
		got, err := s.d.Connector.ListDatasets(ctx, access, a.ID)
		if err != nil {
			return AssetsView{}, fmt.Errorf("list the datasets of %s: %w", a.ID, err)
		}
		for _, d := range got {
			if !seen[d.ID] {
				seen[d.ID] = true
				datasets = append(datasets, d)
			}
		}
	}
	slices.SortStableFunc(datasets, func(a, b ads.Asset) int { return cmp.Compare(a.Name, b.Name) })
	return AssetsView{Pages: orEmpty(pages), AdAccounts: orEmpty(accounts), Datasets: datasets}, nil
}

func orEmpty[T any](s []T) []T {
	if s == nil {
		return []T{}
	}
	return s
}

// metaFailed turns Meta refusing the token of used (the connection whose
// token the call was made with) into needs_reconnect: the connection is marked, and the
// caller gets ads.ErrReconnectNeeded, never the refusal itself, which would
// read as the user's own session failing (401). Any other error is returned
// as it is.
func (s *Service) metaFailed(ctx context.Context, used *ads.Connection, err error) error {
	if !errors.Is(err, ErrMetaUnauthorized) {
		return err
	}
	s.markRefused(ctx, used.Version())
	return fmt.Errorf("meta refused the store's token: %w", ads.ErrReconnectNeeded)
}

// markRefused marks the connection needs_reconnect, if it is still the one
// read at version: a login that finished meanwhile holds a new token Meta
// did not refuse. It is best effort: when it fails, the next call to Meta
// finds the token refused again.
func (s *Service) markRefused(ctx context.Context, version int) {
	_ = s.d.Tx.WithinTx(ctx, func(ctx context.Context) error { // best effort, see above
		c, found, err := s.d.Connections.Get(ctx)
		if err != nil || !found || c.Version() != version {
			return err
		}
		c.Refused()
		return s.d.Connections.Save(ctx, c)
	})
	s.connectionChanged(ctx, appshared.ScopeFrom(ctx).TenantID)
}

// Choose keeps the Dono's picks: each id must be one Meta lists for the
// token now, and the ad account must be in BRL. The Page is then subscribed
// to leadgen with its own token, and the connection becomes connected. It
// needs ads:connect and META_ENABLED (ErrMetaOff). It returns a
// ValidationError on pageId, adAccountId or datasetId for a pick Meta does
// not list or an ad account in another currency ("A conta de anúncios
// precisa estar em reais (BRL)."), ErrNotConnected, ads.ErrReconnectNeeded,
// the Meta port's unavailable or busy errors, ErrPageTaken for a Page another
// store holds, and shared.ErrVersionConflict when the connection changed or
// was disconnected meanwhile.
func (s *Service) Choose(ctx context.Context, in ChooseInput) (ConnectionView, error) {
	if _, err := s.require(ctx, identity.PermAdsConnect); err != nil {
		return ConnectionView{}, err
	}
	if s.d.Connector == nil {
		return ConnectionView{}, ErrMetaOff
	}
	c, err := s.usable(ctx)
	if err != nil {
		return ConnectionView{}, err
	}
	access, err := s.open(c.Tenant(), c.Token())
	if err != nil {
		return ConnectionView{}, err
	}
	choice, err := s.pickLive(ctx, access, in)
	if err != nil {
		return ConnectionView{}, s.metaFailed(ctx, c, err)
	}
	if err := c.Choose(choice, s.d.Clock.Now()); err != nil {
		return ConnectionView{}, err
	}
	if err := s.subscribe(ctx, access, choice.Page.ID); err != nil {
		return ConnectionView{}, s.metaFailed(ctx, c, err)
	}
	err = s.d.Tx.WithinTx(ctx, func(ctx context.Context) error { return s.d.Connections.Save(ctx, c) })
	if err != nil {
		return ConnectionView{}, fmt.Errorf("save the Meta connection: %w", err)
	}
	s.connectionChanged(ctx, c.Tenant())
	return s.view(c, true), nil
}

// subscribe subscribes the Page to leadgen with the Page's own token.
func (s *Service) subscribe(ctx context.Context, access Secret, pageID string) error {
	page, err := s.d.Connector.PageAccess(ctx, access, pageID)
	if err != nil {
		return fmt.Errorf("read the Page's token: %w", err)
	}
	if err := s.d.Connector.SubscribePage(ctx, page, pageID); err != nil {
		return fmt.Errorf("subscribe the Page to leadgen: %w", err)
	}
	return nil
}

// pickLive reads from Meta the Pages and the ad accounts, then the datasets:
// the chosen ad account's first, which holds the chosen dataset in the
// common case (one call), and the other accounts' only when it does not, as
// Assets lists them all. It picks the Dono's ids from what it read.
func (s *Service) pickLive(ctx context.Context, access Secret, in ChooseInput) (ads.Choice, error) {
	var live AssetsView
	var err error
	if live.Pages, err = s.d.Connector.ListPages(ctx, access); err != nil {
		return ads.Choice{}, fmt.Errorf("list the Pages: %w", err)
	}
	if live.AdAccounts, err = s.d.Connector.ListAdAccounts(ctx, access); err != nil {
		return ads.Choice{}, fmt.Errorf("list the ad accounts: %w", err)
	}
	accounts := slices.Clone(live.AdAccounts)
	if i := slices.IndexFunc(accounts, func(a ads.AdAccount) bool { return a.ID == in.AdAccountID }); i > 0 {
		accounts[0], accounts[i] = accounts[i], accounts[0]
	}
	for _, a := range accounts {
		got, err := s.d.Connector.ListDatasets(ctx, access, a.ID)
		if err != nil {
			return ads.Choice{}, fmt.Errorf("list the datasets of %s: %w", a.ID, err)
		}
		live.Datasets = append(live.Datasets, got...)
		if _, found := findAsset(got, in.DatasetID); found {
			break
		}
	}
	return pick(live, in)
}

// pick finds each chosen id in what Meta listed, or names the field whose
// id it does not list.
func pick(live AssetsView, in ChooseInput) (ads.Choice, error) {
	var (
		choice ads.Choice
		fields []shared.FieldError
		found  bool
	)
	if choice.Page, found = findAsset(live.Pages, in.PageID); !found {
		fields = append(fields, shared.FieldError{Field: "pageId", Message: "Escolha uma página da lista."})
	}
	i := slices.IndexFunc(live.AdAccounts, func(a ads.AdAccount) bool { return a.ID == in.AdAccountID })
	if i < 0 {
		fields = append(fields, shared.FieldError{Field: "adAccountId", Message: "Escolha uma conta de anúncios da lista."})
	} else {
		choice.AdAccount = live.AdAccounts[i]
	}
	if choice.Dataset, found = findAsset(live.Datasets, in.DatasetID); !found {
		fields = append(fields, shared.FieldError{Field: "datasetId", Message: "Escolha um conjunto de dados da lista."})
	}
	if len(fields) > 0 {
		return ads.Choice{}, shared.NewValidationError(fields...)
	}
	return choice, nil
}

func findAsset(list []ads.Asset, id string) (ads.Asset, bool) {
	i := slices.IndexFunc(list, func(a ads.Asset) bool { return a.ID == id })
	if i < 0 {
		return ads.Asset{}, false
	}
	return list[i], true
}

// Disconnect is "Desconectar": it asks Meta to revoke the token, best effort
// (Meta down or refusing changes nothing), and deletes the connection. It
// needs ads:connect and META_ENABLED (ErrMetaOff). A store with no
// connection is no error. Ads already running stay in Meta (ADR 0043).
// It works whatever the plan, so a store that lost Anúncios can still
// revoke Encomendo's access to its Meta business (ADR 0049 section 9).
func (s *Service) Disconnect(ctx context.Context) error {
	if _, err := authz.Require(ctx, identity.PermAdsConnect); err != nil {
		return err
	}
	if s.d.Connector == nil {
		return ErrMetaOff
	}
	c, found, err := s.read(ctx)
	if err != nil {
		return err
	}
	if found {
		s.revoke(ctx, c)
	}
	err = s.d.Tx.WithinTx(ctx, func(ctx context.Context) error { return s.d.Connections.Delete(ctx) })
	if err != nil {
		return fmt.Errorf("delete the Meta connection: %w", err)
	}
	s.connectionChanged(ctx, appshared.ScopeFrom(ctx).TenantID)
	return nil
}

// revoke asks Meta to drop the token. It is best effort: the token is
// forgotten either way, and a token Meta keeps is one Encomendo no longer
// holds.
func (s *Service) revoke(ctx context.Context, c *ads.Connection) {
	access, err := s.open(c.Tenant(), c.Token())
	if err != nil {
		return
	}
	_ = s.d.Connector.Revoke(ctx, access) // best effort, see above
}
