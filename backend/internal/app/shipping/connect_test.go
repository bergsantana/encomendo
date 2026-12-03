package shipping_test

import (
	"context"
	"errors"
	"testing"
	"time"

	appshared "github.com/bergsantana/encomendo/backend/internal/app/shared"
	appshipping "github.com/bergsantana/encomendo/backend/internal/app/shipping"
	"github.com/bergsantana/encomendo/backend/internal/app/shipping/fake"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
	"github.com/bergsantana/encomendo/backend/internal/domain/shipping"
)

// accessOf marks the user as a member of the store, active, with the role.
func (w *world) accessOf(p shared.Principal, role shared.Role) {
	w.access.Set(w.tenant, p.UserID(), appshipping.Access{Role: role, StoreActive: true, UserActive: true, Member: true})
}

// started begins a connection as the owner and returns what the callback gets.
func (w *world) started() (appshipping.CallbackInput, appshipping.ConnectStart) {
	w.t.Helper()
	w.accessOf(w.owner, shared.RoleOwner)
	st, err := w.svc.StartConnect(w.as(w.owner))
	if err != nil {
		w.t.Fatalf("StartConnect: %v", err)
	}
	return appshipping.CallbackInput{State: stateOf(st.AuthorizeURL), Code: "code-1", Binding: st.Binding}, st
}

func TestStartConnect_OwnerOnly(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	for name, p := range map[string]shared.Principal{"admin": w.admin, "staff": w.staff, "viewer": w.viewer} {
		t.Run(name, func(t *testing.T) {
			_, err := w.svc.StartConnect(w.as(p))
			isErr(t, err, shared.ErrForbidden)
		})
	}
	if w.oauth.Len() != 0 {
		t.Error("a refused start kept a state")
	}
	st, err := w.svc.StartConnect(w.as(w.owner))
	if err != nil {
		t.Fatal(err)
	}
	if stateOf(st.AuthorizeURL) == "" || st.Binding == (shared.Secret{}) || w.oauth.Len() != 1 {
		t.Errorf("start = %+v, states held %d", st, w.oauth.Len())
	}
	if stateOf(st.AuthorizeURL) == st.Binding.Reveal() {
		t.Error("the state and the binding are the same secret")
	}
}

func TestStartConnect_NeedsTheProvider(t *testing.T) {
	t.Parallel()
	w := newWorldWith(t, func(d *appshipping.Deps) { d.Provider = nil })
	_, err := w.svc.StartConnect(w.as(w.owner))
	isErr(t, err, appshipping.ErrMelhorEnvioOff)
	_, err = w.svc.CompleteConnect(context.Background(), appshipping.CallbackInput{State: "x"})
	isErr(t, err, appshipping.ErrMelhorEnvioOff)
}

func TestCompleteConnect_Connected(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	in, _ := w.started()
	out, err := w.svc.CompleteConnect(context.Background(), in)
	if err != nil || out != appshipping.OutcomeConnected {
		t.Fatalf("CompleteConnect = %v, %v", out, err)
	}
	v, err := w.svc.Connection(w.as(w.owner))
	if err != nil {
		t.Fatal(err)
	}
	if v.Summary.State != appshipping.StateConnected || v.AccountName != "Loja Teste" || v.ConnectedBy != w.owner.UserID() || v.Balance == nil {
		t.Errorf("connection = %+v", v)
	}
	if want := start.Add(30 * 24 * time.Hour); !v.AccessExpires.Equal(want) {
		t.Errorf("access expires %v, want %v", v.AccessExpires, want)
	}
	last := w.tx.Scopes()[len(w.tx.Scopes())-3] // the transaction that stored the link
	if last.TenantID != w.tenant || last.UserID != w.owner.UserID() || last.Store || last.System {
		t.Errorf("the callback ran in scope %+v, want the tenant and user of the state", last)
	}
}

func TestCompleteConnect_TokensAreSealedAndBound(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	in, _ := w.started()
	if _, err := w.svc.CompleteConnect(context.Background(), in); err != nil {
		t.Fatal(err)
	}
	var c *shipping.Connection
	err := w.inTx(w.owner, func(ctx context.Context) error {
		var err error
		c, _, err = w.store.Connections().Get(ctx)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	vault := fake.Vault{}
	plain, err := vault.Open(c.Access().Ciphertext, c.Access().KeyID, appshipping.TokenBind(w.tenant, appshipping.SlotAccess))
	if err != nil || string(plain) != "access-1" {
		t.Fatalf("opening the access token = %q, %v", plain, err)
	}
	if string(c.Access().Ciphertext) == "access-1" || containsText(c.Access().Ciphertext, "access-1") {
		t.Error("the access token is stored in the clear")
	}
	if _, err := vault.Open(c.Access().Ciphertext, c.Access().KeyID, appshipping.TokenBind(w.tenant, appshipping.SlotRefresh)); err == nil {
		t.Error("the access ciphertext opened in the refresh slot")
	}
	other := shared.TenantID(w.ids.NewID())
	if _, err := vault.Open(c.Access().Ciphertext, c.Access().KeyID, appshipping.TokenBind(other, appshipping.SlotAccess)); err == nil {
		t.Error("the access ciphertext opened for another store")
	}
}

func containsText(b []byte, s string) bool {
	for i := 0; i+len(s) <= len(b); i++ {
		if string(b[i:i+len(s)]) == s {
			return true
		}
	}
	return false
}

func TestCompleteConnect_ExpiredStates(t *testing.T) {
	t.Parallel()
	for name, mutate := range map[string]func(*world, *appshipping.CallbackInput){
		"unknown state":   func(_ *world, in *appshipping.CallbackInput) { in.State = shared.Secret{1}.Reveal() },
		"garbled state":   func(_ *world, in *appshipping.CallbackInput) { in.State = "not a state" },
		"empty state":     func(_ *world, in *appshipping.CallbackInput) { in.State = "" },
		"another browser": func(_ *world, in *appshipping.CallbackInput) { in.Binding = shared.Secret{9} },
		"no cookie":       func(_ *world, in *appshipping.CallbackInput) { in.Binding = shared.Secret{} },
		"too old":         func(w *world, _ *appshipping.CallbackInput) { w.clock.Advance(appshipping.OAuthStateTTL + time.Second) },
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			w := newWorld(t)
			in, _ := w.started()
			mutate(w, &in)
			out, err := w.svc.CompleteConnect(context.Background(), in)
			if err != nil || out != appshipping.OutcomeExpired {
				t.Errorf("CompleteConnect = %v, %v, want expired", out, err)
			}
			if w.provider.Calls("Exchange") != 0 {
				t.Error("the code was exchanged for a state that is not valid")
			}
		})
	}
}

func TestCompleteConnect_ReplayedStateServesOnce(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	in, _ := w.started()
	if out, _ := w.svc.CompleteConnect(context.Background(), in); out != appshipping.OutcomeConnected {
		t.Fatalf("first callback = %v", out)
	}
	out, err := w.svc.CompleteConnect(context.Background(), in)
	if err != nil || out != appshipping.OutcomeExpired {
		t.Errorf("replayed callback = %v, %v, want expired", out, err)
	}
	if got := w.provider.Calls("Exchange"); got != 1 {
		t.Errorf("Exchange calls = %d, want 1", got)
	}
}

func TestCompleteConnect_WrongBindingBurnsTheState(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	in, st := w.started()
	bad := in
	bad.Binding = shared.Secret{7}
	if out, _ := w.svc.CompleteConnect(context.Background(), bad); out != appshipping.OutcomeExpired {
		t.Fatalf("callback in another browser = %v", out)
	}
	in.Binding = st.Binding
	if out, _ := w.svc.CompleteConnect(context.Background(), in); out != appshipping.OutcomeExpired {
		t.Errorf("the owner's own callback after the forged one = %v, want expired (the state serves once)", out)
	}
}

func TestCompleteConnect_ProviderErrors(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	in, _ := w.started()
	in.ProviderError = "access_denied"
	out, err := w.svc.CompleteConnect(context.Background(), in)
	if err != nil || out != appshipping.OutcomeDenied {
		t.Errorf("denied = %v, %v", out, err)
	}
	in, _ = w.started()
	in.ProviderError = "server_error"
	out, err = w.svc.CompleteConnect(context.Background(), in)
	if err != nil || out != appshipping.OutcomeFailed {
		t.Errorf("another error = %v, %v", out, err)
	}
	if w.provider.Calls("Exchange") != 0 {
		t.Error("a refused authorization was exchanged")
	}
}

func TestCompleteConnect_ExchangeFailed(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	in, _ := w.started()
	w.provider.Fail("Exchange", appshipping.ErrProviderUnavailable)
	out, err := w.svc.CompleteConnect(context.Background(), in)
	if err != nil || out != appshipping.OutcomeFailed {
		t.Errorf("CompleteConnect = %v, %v, want failed", out, err)
	}
	if v, _ := w.svc.Connection(w.as(w.owner)); v.Summary.State != appshipping.StateNone {
		t.Errorf("state after a failed exchange = %q", v.Summary.State)
	}
}

// The callback has no session: it must refuse what the authn middleware
// would refuse, read afresh (security review, M3).
func TestCompleteConnect_RefusesWhoCouldNotConnectNow(t *testing.T) {
	t.Parallel()
	for name, acc := range map[string]appshipping.Access{
		"store suspended":    {Role: shared.RoleOwner, StoreActive: false, UserActive: true, Member: true},
		"user gone":          {Role: shared.RoleOwner, StoreActive: true, UserActive: false, Member: true},
		"membership removed": {Role: shared.RoleOwner, StoreActive: true, UserActive: true, Member: false},
		"role lowered":       {Role: shared.RoleAdmin, StoreActive: true, UserActive: true, Member: true},
		"nobody":             {},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			w := newWorld(t)
			in, _ := w.started()
			w.access.Set(w.tenant, w.owner.UserID(), acc)
			out, err := w.svc.CompleteConnect(context.Background(), in)
			if err != nil || out != appshipping.OutcomeForbidden {
				t.Errorf("CompleteConnect = %v, %v, want forbidden", out, err)
			}
			if w.provider.Calls("Exchange") != 0 {
				t.Error("the code was exchanged for a user who may not connect")
			}
			if v, _ := w.inConnections(); v {
				t.Error("a connection was stored")
			}
		})
	}
}

// inConnections reports whether the store has a connection.
func (w *world) inConnections() (bool, error) {
	var found bool
	err := w.inTx(w.owner, func(ctx context.Context) error {
		var err error
		_, found, err = w.store.Connections().Get(ctx)
		return err
	})
	return found, err
}

// removingProvider takes the user's membership away while Melhor Envio
// answers, as a removal during the redirect would.
type removingProvider struct {
	*fake.Provider
	remove func()
}

func (p removingProvider) Account(ctx context.Context, a appshipping.Secret) (appshipping.Account, error) {
	p.remove()
	return p.Provider.Account(ctx, a)
}

func TestCompleteConnect_RechecksBeforeSaving(t *testing.T) {
	t.Parallel()
	var w *world
	w = newWorldWith(t, func(d *appshipping.Deps) {
		d.Provider = removingProvider{Provider: fake.NewProvider(sharedClock()), remove: func() {
			w.access.Set(w.tenant, w.owner.UserID(), appshipping.Access{StoreActive: true, UserActive: true})
		}}
	})
	in, _ := w.started()
	out, err := w.svc.CompleteConnect(context.Background(), in)
	if err != nil || out != appshipping.OutcomeForbidden {
		t.Errorf("CompleteConnect = %v, %v, want forbidden", out, err)
	}
	if found, _ := w.inConnections(); found {
		t.Error("a connection was stored for a user removed meanwhile")
	}
}

func TestCompleteConnect_ReconnectReplacesTheTokens(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.setup()
	w.clock.Advance(40 * 24 * time.Hour) // the access token expired
	if v, _ := w.svc.Connection(w.as(w.owner)); v.Summary.State != appshipping.StateNeedsReconnect {
		t.Fatalf("an expired link reads %q, want needs_reconnect", v.Summary.State)
	}
	w.connect()
	v, err := w.svc.Connection(w.as(w.owner))
	if err != nil || v.Summary.State != appshipping.StateConnected {
		t.Fatalf("after reconnecting = %+v, %v", v, err)
	}
	access, err := w.svc.Quote(w.as(w.staff), appshipping.QuoteRequest{Cart: w.cartOf(), PostalCode: cep})
	if err != nil || access.Provider != shipping.ProviderOK {
		t.Errorf("quote after reconnecting = %+v, %v", access, err)
	}
}

func TestCompleteConnect_StateStoreDownIsAnErrorNotAnOutcome(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	in, _ := w.started()
	w.oauth.Down(shared.ErrUnavailable)
	out, err := w.svc.CompleteConnect(context.Background(), in)
	if err == nil || out != "" {
		t.Errorf("CompleteConnect = %q, %v, want an error and no outcome", out, err)
	}
	_, err = w.svc.StartConnect(w.as(w.owner))
	isErr(t, err, shared.ErrUnavailable)
}

func TestCompleteConnect_ClearsCachedQuotes(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.setup()
	req := appshipping.QuoteRequest{Cart: w.cartOf(), PostalCode: cep}
	if _, err := w.svc.Quote(w.as(w.staff), req); err != nil {
		t.Fatal(err)
	}
	w.connect()
	if _, err := w.svc.Quote(w.as(w.staff), req); err != nil {
		t.Fatal(err)
	}
	if got := w.provider.Calls("Calculate"); got != 2 {
		t.Errorf("Calculate calls = %d, want 2: connecting must clear the store's cached quotes", got)
	}
}

func TestDisconnect(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.setup()
	for name, p := range map[string]shared.Principal{"admin": w.admin, "staff": w.staff, "viewer": w.viewer} {
		if err := w.svc.Disconnect(w.as(p)); !errors.Is(err, shared.ErrForbidden) {
			t.Errorf("%s Disconnect = %v, want forbidden", name, err)
		}
	}
	if found, _ := w.inConnections(); !found {
		t.Fatal("a refused disconnect removed the link")
	}
	req := appshipping.QuoteRequest{Cart: w.cartOf(), PostalCode: cep}
	if _, err := w.svc.Quote(w.as(w.staff), req); err != nil {
		t.Fatal(err)
	}
	if err := w.svc.Disconnect(w.as(w.owner)); err != nil {
		t.Fatal(err)
	}
	if found, _ := w.inConnections(); found {
		t.Error("the link is still there")
	}
	res, err := w.svc.Quote(w.as(w.staff), req)
	if err != nil || res.Provider != shipping.ProviderNotConnected {
		t.Errorf("quote after disconnecting = %+v, %v, want not_connected (the cached quote is gone)", res, err)
	}
	if err := w.svc.Disconnect(w.as(w.owner)); err != nil {
		t.Errorf("disconnecting twice = %v, want none", err)
	}
}

func TestConnection_ViewIsTheOwnersAndBalanceIsOptional(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	for name, p := range map[string]shared.Principal{"admin": w.admin, "staff": w.staff, "viewer": w.viewer} {
		if _, err := w.svc.Connection(w.as(p)); !errors.Is(err, shared.ErrForbidden) {
			t.Errorf("%s Connection = %v, want forbidden", name, err)
		}
	}
	v, err := w.svc.Connection(w.as(w.owner))
	if err != nil || v.Summary.State != appshipping.StateNone || v.AccountName != "" {
		t.Errorf("no link = %+v, %v", v, err)
	}
	w.connect()
	w.provider.Fail("Balance", appshipping.ErrProviderUnavailable)
	v, err = w.svc.Connection(w.as(w.owner))
	if err != nil || v.Summary.State != appshipping.StateConnected || v.Balance != nil {
		t.Errorf("balance unavailable = %+v, %v, want connected with no balance", v, err)
	}
	w.provider.Fail("Balance", nil)
	w.provider.SetBalance(brl(4200))
	if v, _ = w.svc.Connection(w.as(w.owner)); v.Balance == nil || v.Balance.Cents() != 4200 {
		t.Errorf("balance = %v, want R$ 42,00", v.Balance)
	}
	w.provider.Revoke(true)
	if v, _ = w.svc.Connection(w.as(w.owner)); v.Balance != nil {
		t.Error("a refused token still gave a balance")
	}
	if v, _ = w.svc.Connection(w.as(w.owner)); v.Summary.State != appshipping.StateNeedsReconnect {
		t.Errorf("a refused token left the link %q, want needs_reconnect", v.Summary.State)
	}
}

func sharedClock() appshared.Clock { return fixedClock{} }

type fixedClock struct{}

func (fixedClock) Now() time.Time { return start }
