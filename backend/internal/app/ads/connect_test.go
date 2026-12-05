package ads_test

import (
	"context"
	"errors"
	"net/url"
	"strings"
	"testing"
	"time"

	appads "github.com/bergsantana/encomendo/backend/internal/app/ads"
	"github.com/bergsantana/encomendo/backend/internal/app/ads/fake"
	billingfake "github.com/bergsantana/encomendo/backend/internal/app/billing/fake"
	"github.com/bergsantana/encomendo/backend/internal/app/shared/authz"
	sharedfake "github.com/bergsantana/encomendo/backend/internal/app/shared/fake"
	"github.com/bergsantana/encomendo/backend/internal/domain/ads"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

var start = time.Date(2026, 12, 4, 15, 0, 0, 0, time.UTC)

// world is the ads service over fakes, with a store and one principal per
// role.
type world struct {
	t         *testing.T
	clock     *sharedfake.Clock
	ids       *sharedfake.IDs
	tenant    shared.TenantID
	conns     *fake.Connections
	connector *fake.Connector
	oauth     *fake.OAuthStates
	access    *fake.Access
	secrets   *sharedfake.Secrets
	ads       *fake.Ads
	settings  *fake.Settings
	catalog   *fake.Catalog
	store     *fake.Store
	photos    *fake.Photos
	cache     *sharedfake.Cache
	plan      *billingfake.Plan
	svc       *appads.Service

	owner, admin, staff, viewer shared.Principal
}

func newWorld(t *testing.T) *world { t.Helper(); return newWorldWith(t, func(*appads.Deps) {}) }

func newWorldWith(t *testing.T, edit func(*appads.Deps)) *world {
	t.Helper()
	clock := sharedfake.NewClock(start)
	ids := sharedfake.NewIDs(clock)
	w := &world{
		t: t, clock: clock, ids: ids, tenant: shared.TenantID(ids.NewID()), conns: fake.NewConnections(),
		connector: fake.NewConnector(), oauth: fake.NewOAuthStates(clock), access: fake.NewAccess(), secrets: sharedfake.NewSecrets(),
		ads: fake.NewAds(), settings: fake.NewSettings(), catalog: fake.NewCatalog(), store: fake.NewStore(), photos: fake.NewPhotos(), cache: sharedfake.NewCache(clock),
		plan: billingfake.NewPlan(),
	}
	d := appads.Deps{
		Connector: w.connector, Publisher: w.connector, Reporter: w.connector, Locator: w.connector, Leads: w.connector,
		Plan: w.plan, Vault: fake.Vault{}, Connections: w.conns, Settings: w.settings, OAuth: w.oauth, Access: w.access,
		Ads: w.ads, Catalog: w.catalog, Store: w.store, Photos: w.photos, Names: fake.Names{},
		Idempotency: sharedfake.NewIdempotency(clock), Cache: w.cache, Secrets: w.secrets, IDs: ids,
		Tx: sharedfake.NewTxManager(), Clock: clock, StoreTemplate: "https://{slug}.encomendo.test",
	}
	edit(&d)
	svc, err := appads.NewService(d)
	if err != nil {
		t.Fatal(err)
	}
	w.svc = svc
	t.Cleanup(func() {
		if got := w.connector.CallsInTx(); len(got) > 0 {
			t.Errorf("Meta was called inside a database transaction: %v", got)
		}
	})
	w.owner, w.admin, w.staff, w.viewer = w.principal(shared.RoleOwner), w.principal(shared.RoleAdmin),
		w.principal(shared.RoleStaff), w.principal(shared.RoleViewer)
	for p, role := range map[shared.Principal]shared.Role{w.owner: shared.RoleOwner, w.admin: shared.RoleAdmin} {
		w.access.Set(w.tenant, p.UserID(), appads.Access{Role: role, StoreActive: true, UserActive: true, Member: true})
	}
	return w
}

func (w *world) principal(role shared.Role) shared.Principal {
	p, err := shared.NewBackofficePrincipal(shared.UserID(w.ids.NewID()), w.tenant, role)
	if err != nil {
		w.t.Fatal(err)
	}
	return p
}

func (w *world) as(p shared.Principal) context.Context {
	return authz.WithPrincipal(context.Background(), p)
}

func isErr(t *testing.T, err, want error) {
	t.Helper()
	if !errors.Is(err, want) {
		t.Fatalf("error = %v, want %v", err, want)
	}
}

func stateOf(authorize string) string {
	u, err := url.Parse(authorize)
	if err != nil {
		return ""
	}
	return u.Query().Get("state")
}

// started begins a connection as the owner and returns what the callback
// gets, with a code Meta accepts.
func (w *world) started() appads.CallbackInput {
	w.t.Helper()
	st, err := w.svc.StartConnect(w.as(w.owner))
	if err != nil {
		w.t.Fatalf("StartConnect: %v", err)
	}
	return appads.CallbackInput{State: stateOf(st.AuthorizeURL), Code: w.connector.IssueCode(), Binding: st.Binding}
}

// connected runs a whole login and returns the outcome.
func (w *world) connected() appads.CallbackOutcome {
	w.t.Helper()
	got, err := w.svc.CompleteConnect(context.Background(), w.started())
	if err != nil {
		w.t.Fatalf("CompleteConnect: %v", err)
	}
	return got
}

func goodChoice() appads.ChooseInput {
	return appads.ChooseInput{PageID: fake.DefaultPage.ID, AdAccountID: fake.DefaultAdAccount.ID, DatasetID: fake.DefaultDataset.ID}
}

func TestStartConnect_OwnerOnly(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	for name, p := range map[string]shared.Principal{"admin": w.admin, "staff": w.staff, "viewer": w.viewer} {
		_, err := w.svc.StartConnect(w.as(p))
		if !errors.Is(err, shared.ErrForbidden) {
			t.Errorf("%s: %v, want forbidden", name, err)
		}
	}
	if w.oauth.Len() != 0 {
		t.Error("a refused start kept a state")
	}
	st, err := w.svc.StartConnect(w.as(w.owner))
	if err != nil {
		t.Fatal(err)
	}
	if stateOf(st.AuthorizeURL) == "" || st.Binding == (shared.Secret{}) || w.oauth.Len() != 1 || stateOf(st.AuthorizeURL) == st.Binding.Reveal() {
		t.Errorf("start = %+v, states held %d", st, w.oauth.Len())
	}
}

func TestStartConnect_StateStoreDown(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.oauth.Down(shared.ErrUnavailable)
	_, err := w.svc.StartConnect(w.as(w.owner))
	isErr(t, err, shared.ErrUnavailable)
	w.oauth.Down(nil)
	w.secrets.Fail(errors.New("no entropy"))
	if _, err := w.svc.StartConnect(w.as(w.owner)); err == nil {
		t.Error("a failed secret source started a connection")
	}
}

func TestEveryUseCase_IsOffWithoutMeta(t *testing.T) {
	t.Parallel()
	w := newWorldWith(t, func(d *appads.Deps) {
		d.Connector, d.Publisher, d.Reporter, d.Locator, d.Leads = nil, nil, nil, nil, nil
	})
	ctx := w.as(w.owner)
	_, err := w.svc.Connection(ctx)
	isErr(t, err, appads.ErrMetaOff)
	_, err = w.svc.StartConnect(ctx)
	isErr(t, err, appads.ErrMetaOff)
	_, err = w.svc.CompleteConnect(context.Background(), appads.CallbackInput{})
	isErr(t, err, appads.ErrMetaOff)
	_, err = w.svc.Assets(ctx)
	isErr(t, err, appads.ErrMetaOff)
	_, err = w.svc.Choose(ctx, goodChoice())
	isErr(t, err, appads.ErrMetaOff)
	isErr(t, w.svc.Disconnect(ctx), appads.ErrMetaOff)
	isErr(t, appads.ErrMetaOff, shared.ErrNotFound)
}

func TestCompleteConnect_SealsTheTokenAndStartsChoosing(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.connector.SetExpiresIn(60 * 24 * time.Hour)
	if got := w.connected(); got != appads.OutcomeConnected {
		t.Fatalf("outcome = %s", got)
	}
	rec, ok := w.conns.Record(w.tenant)
	if !ok || rec.State != ads.ConnectionChoosing || rec.BusinessID != fake.DefaultBusiness || rec.ConnectedBy != w.owner.UserID() ||
		!rec.TokenExpires.Equal(start.Add(60*24*time.Hour)) {
		t.Fatalf("stored = %+v", rec)
	}
	if strings.Contains(string(rec.Token.Ciphertext), "EAAfake") {
		t.Error("the token is stored in the clear")
	}
	plain, err := fake.Vault{}.Open(rec.Token.Ciphertext, rec.Token.KeyID, appads.TokenBind(w.tenant))
	if err != nil || !strings.HasPrefix(string(plain), "EAAfake-") {
		t.Errorf("the sealed token opens to %q, %v", plain, err)
	}
	if _, err := (fake.Vault{}).Open(rec.Token.Ciphertext, rec.Token.KeyID, appads.TokenBind(shared.TenantID{9})); err == nil {
		t.Error("the token opens for another store")
	}
	v, err := w.svc.Connection(w.as(w.viewer))
	if err != nil || v.State != ads.ConnectionChoosing || !v.Choice.IsZero() || !v.ConnectedAt.Equal(start) {
		t.Errorf("view = %+v, %v", v, err)
	}
}

func TestCompleteConnect_Outcomes(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		edit func(w *world, in *appads.CallbackInput)
		want appads.CallbackOutcome
	}{
		{"the Dono refused", func(_ *world, in *appads.CallbackInput) { in.Code, in.ProviderError = "", "access_denied" }, appads.OutcomeDenied},
		{"another Meta error", func(_ *world, in *appads.CallbackInput) { in.Code, in.ProviderError = "", "server_error" }, appads.OutcomeFailed},
		{"no binding", func(_ *world, in *appads.CallbackInput) { in.Binding = shared.Secret{} }, appads.OutcomeExpired},
		{"another browser", func(_ *world, in *appads.CallbackInput) { in.Binding = shared.Secret{1} }, appads.OutcomeExpired},
		{"a malformed state", func(_ *world, in *appads.CallbackInput) { in.State = "nope" }, appads.OutcomeExpired},
		{"an unknown state", func(_ *world, in *appads.CallbackInput) { in.State = shared.Secret{7}.Reveal() }, appads.OutcomeExpired},
		{"a late callback", func(w *world, _ *appads.CallbackInput) { w.clock.Advance(appads.OAuthStateTTL + time.Second) }, appads.OutcomeExpired},
		{"a code Meta refuses", func(_ *world, in *appads.CallbackInput) { in.Code = "stolen" }, appads.OutcomeFailed},
		{"Meta down", func(w *world, _ *appads.CallbackInput) { w.connector.Fail("ExchangeCode", appads.ErrMetaUnavailable) }, appads.OutcomeFailed},
		{"no business", func(w *world, _ *appads.CallbackInput) { w.connector.SetBusiness("") }, appads.OutcomeFailed},
		{"a business that is not Meta's", func(w *world, _ *appads.CallbackInput) { w.connector.SetBusiness("loja") }, appads.OutcomeFailed},
		{"no longer the owner", func(w *world, _ *appads.CallbackInput) {
			w.access.Set(w.tenant, w.owner.UserID(), appads.Access{Role: shared.RoleAdmin, StoreActive: true, UserActive: true, Member: true})
		}, appads.OutcomeForbidden},
		{"a suspended store", func(w *world, _ *appads.CallbackInput) {
			w.access.Set(w.tenant, w.owner.UserID(), appads.Access{Role: shared.RoleOwner, UserActive: true, Member: true})
		}, appads.OutcomeForbidden},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			w := newWorld(t)
			in := w.started()
			tt.edit(w, &in)
			got, err := w.svc.CompleteConnect(context.Background(), in)
			// Meta failing the exchange comes back with its error, for the
			// handler's log; every other outcome has none.
			metaFailed := tt.name == "Meta down" || tt.name == "a code Meta refuses"
			if got != tt.want || (err != nil) != metaFailed {
				t.Fatalf("CompleteConnect = %s, %v; want %s", got, err, tt.want)
			}
			if _, ok := w.conns.Record(w.tenant); ok {
				t.Error("a connection was kept")
			}
		})
	}
}

func TestCompleteConnect_StateServesOnce(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	in := w.started()
	if got, err := w.svc.CompleteConnect(context.Background(), in); err != nil || got != appads.OutcomeConnected {
		t.Fatalf("first = %s, %v", got, err)
	}
	in.Code = w.connector.IssueCode()
	if got, err := w.svc.CompleteConnect(context.Background(), in); err != nil || got != appads.OutcomeExpired {
		t.Errorf("replay = %s, %v; want expired", got, err)
	}
}

func TestCompleteConnect_InfrastructureFails(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	in := w.started()
	w.oauth.Down(shared.ErrUnavailable)
	if _, err := w.svc.CompleteConnect(context.Background(), in); !errors.Is(err, shared.ErrUnavailable) {
		t.Errorf("state store down = %v", err)
	}
	w.oauth.Down(nil)
	in = w.started()
	w.access.FailWith(errors.New("db down"))
	if got, err := w.svc.CompleteConnect(context.Background(), in); err == nil || got != appads.OutcomeForbidden {
		t.Errorf("access read failing = %s, %v; want forbidden and an error", got, err)
	}
}

// The user may lose the store between the code's exchange and the save: the
// save reads the access again, in its own transaction.
func TestCompleteConnect_ReadsTheRoleAgainBeforeSaving(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	in := w.started()
	demote := &demotingConnector{Connector: w.connector, w: w}
	w2 := newWorldWith(t, func(d *appads.Deps) {
		d.Connector, d.Connections, d.OAuth, d.Access = demote, w.conns, w.oauth, w.access
	})
	got, err := w2.svc.CompleteConnect(context.Background(), in)
	if err != nil || got != appads.OutcomeForbidden {
		t.Fatalf("outcome = %s, %v; want forbidden", got, err)
	}
	if _, ok := w.conns.Record(w.tenant); ok {
		t.Error("the token was kept for a user who lost the store")
	}
}

// demotingConnector takes the owner's role away while Meta answers.
type demotingConnector struct {
	*fake.Connector
	w *world
}

func (d *demotingConnector) ExchangeCode(ctx context.Context, code string) (appads.Login, error) {
	d.w.access.Set(d.w.tenant, d.w.owner.UserID(), appads.Access{Role: shared.RoleViewer, StoreActive: true, UserActive: true, Member: true})
	return d.Connector.ExchangeCode(ctx, code)
}

func TestCompleteConnect_ReconnectForgetsThePicks(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.connected()
	if _, err := w.svc.Choose(w.as(w.owner), goodChoice()); err != nil {
		t.Fatal(err)
	}
	w.connector.SetBusiness("5151")
	if got := w.connected(); got != appads.OutcomeConnected {
		t.Fatalf("reconnect = %s", got)
	}
	rec, _ := w.conns.Record(w.tenant)
	if rec.State != ads.ConnectionChoosing || !rec.Choice.IsZero() || rec.BusinessID != "5151" || rec.Version != 3 {
		t.Errorf("after reconnecting: %+v", rec)
	}
}

func TestConnection_EveryRoleReadsNoToken(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	v, err := w.svc.Connection(w.as(w.staff))
	if err != nil || v.State != appads.StateNone {
		t.Fatalf("no connection = %+v, %v", v, err)
	}
	w.connected()
	if _, err := w.svc.Choose(w.as(w.owner), goodChoice()); err != nil {
		t.Fatal(err)
	}
	for _, p := range []shared.Principal{w.owner, w.admin, w.staff, w.viewer} {
		v, err := w.svc.Connection(w.as(p))
		if err != nil || v.State != ads.ConnectionConnected || v.Choice.Page != fake.DefaultPage || v.Choice.AdAccount != fake.DefaultAdAccount {
			t.Errorf("%s reads %+v, %v", p.Role(), v, err)
		}
	}
	if _, err := w.svc.Connection(context.Background()); !errors.Is(err, shared.ErrUnauthenticated) {
		t.Errorf("no principal = %v", err)
	}
}

func TestConnection_ExpiredTokenReadsNeedsReconnect(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.connector.SetExpiresIn(time.Hour)
	w.connected()
	w.clock.Advance(2 * time.Hour)
	v, err := w.svc.Connection(w.as(w.owner))
	if err != nil || v.State != ads.ConnectionNeedsReconnect {
		t.Errorf("view = %+v, %v", v, err)
	}
	_, err = w.svc.Assets(w.as(w.owner))
	isErr(t, err, ads.ErrReconnectNeeded)
	if w.connector.Calls("ListPages") != 0 {
		t.Error("an expired token was sent to Meta")
	}
}

func TestAssets_ListsLiveForTheOwnerOnly(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	_, err := w.svc.Assets(w.as(w.owner))
	isErr(t, err, appads.ErrNotConnected)
	w.connected()
	for _, p := range []shared.Principal{w.admin, w.staff, w.viewer} {
		if _, err := w.svc.Assets(w.as(p)); !errors.Is(err, shared.ErrForbidden) {
			t.Errorf("%s: %v, want forbidden", p.Role(), err)
		}
	}
	v, err := w.svc.Assets(w.as(w.owner))
	if err != nil {
		t.Fatal(err)
	}
	if len(v.Pages) != 1 || len(v.AdAccounts) != 2 || v.AdAccounts[1].Currency != "USD" {
		t.Errorf("assets = %+v", v)
	}
	// The default dataset is listed by both ad accounts, and shown once.
	if len(v.Datasets) != 2 || v.Datasets[0] != fake.DefaultDataset || v.Datasets[1] != fake.DollarDataset {
		t.Errorf("datasets = %+v", v.Datasets)
	}
	w.connector.SetPages()
	if v, err := w.svc.Assets(w.as(w.owner)); err != nil || v.Pages == nil || len(v.Pages) != 0 {
		t.Errorf("no Pages = %#v, %v; want an empty list", v.Pages, err)
	}
}

func TestAssets_MetaFailing(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.connected()
	w.connector.Fail("ListDatasets", appads.ErrMetaBusy)
	_, err := w.svc.Assets(w.as(w.owner))
	isErr(t, err, appads.ErrMetaBusy)
	w.connector.Fail("ListDatasets", nil)
	w.connector.Fail("ListAdAccounts", appads.ErrMetaUnavailable)
	_, err = w.svc.Assets(w.as(w.owner))
	isErr(t, err, shared.ErrUnavailable)
	w.connector.Fail("ListAdAccounts", nil)
	if rec, _ := w.conns.Record(w.tenant); rec.State != ads.ConnectionChoosing {
		t.Errorf("an outage changed the state to %s", rec.State)
	}

	// A refused token marks the connection, and is never the user's own 401.
	w.connector.RefuseTokens(true)
	_, err = w.svc.Assets(w.as(w.owner))
	isErr(t, err, ads.ErrReconnectNeeded)
	if errors.Is(err, shared.ErrUnauthenticated) {
		t.Error("a refused Meta token reads as the user's own session failing")
	}
	if rec, _ := w.conns.Record(w.tenant); rec.State != ads.ConnectionNeedsReconnect {
		t.Errorf("state = %s, want needs_reconnect", rec.State)
	}
}

func TestChoose_ConnectsAndSubscribesThePage(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.connected()
	if _, err := w.svc.Choose(w.as(w.admin), goodChoice()); !errors.Is(err, shared.ErrForbidden) {
		t.Errorf("admin: %v, want forbidden", err)
	}
	v, err := w.svc.Choose(w.as(w.owner), goodChoice())
	if err != nil {
		t.Fatal(err)
	}
	want := ads.Choice{Page: fake.DefaultPage, AdAccount: fake.DefaultAdAccount, Dataset: fake.DefaultDataset}
	if v.State != ads.ConnectionConnected || v.Choice != want {
		t.Errorf("view = %+v", v)
	}
	if !w.connector.Subscribed(fake.DefaultPage.ID) {
		t.Error("the Page was not subscribed to leadgen")
	}
	rec, _ := w.conns.Record(w.tenant)
	if rec.State != ads.ConnectionConnected || rec.Choice != want || rec.Version != 2 {
		t.Errorf("stored = %+v", rec)
	}
}

func TestChoose_Refuses(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name, field, message string
		edit                 func(*appads.ChooseInput)
	}{
		{"an ad account in dollars", "adAccountId", ads.MsgAdAccountNotBRL, func(in *appads.ChooseInput) { in.AdAccountID = fake.DollarAdAccount.ID }},
		{"an ad account Meta does not list", "adAccountId", "Escolha uma conta de anúncios da lista.", func(in *appads.ChooseInput) { in.AdAccountID = "act_1" }},
		{"a Page Meta does not list", "pageId", "Escolha uma página da lista.", func(in *appads.ChooseInput) { in.PageID = "1" }},
		{"a dataset Meta does not list", "datasetId", "Escolha um conjunto de dados da lista.", func(in *appads.ChooseInput) { in.DatasetID = "1" }},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			w := newWorld(t)
			w.connected()
			in := goodChoice()
			tt.edit(&in)
			_, err := w.svc.Choose(w.as(w.owner), in)
			var v *shared.ValidationError
			if !errors.As(err, &v) || len(v.Fields) != 1 || v.Fields[0].Field != tt.field || v.Fields[0].Message != tt.message {
				t.Fatalf("Choose() = %v, want %s: %s", err, tt.field, tt.message)
			}
			if w.connector.Subscribed(fake.DefaultPage.ID) {
				t.Error("a refused choice subscribed the Page")
			}
			if rec, _ := w.conns.Record(w.tenant); rec.State != ads.ConnectionChoosing {
				t.Errorf("state = %s", rec.State)
			}
		})
	}
}

func TestChoose_StateAndMetaFailures(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	_, err := w.svc.Choose(w.as(w.owner), goodChoice())
	isErr(t, err, appads.ErrNotConnected)
	w.connected()

	w.connector.Fail("SubscribePage", appads.ErrMetaUnavailable)
	_, err = w.svc.Choose(w.as(w.owner), goodChoice())
	isErr(t, err, appads.ErrMetaUnavailable)
	if rec, _ := w.conns.Record(w.tenant); rec.State != ads.ConnectionChoosing {
		t.Errorf("a failed subscription connected the store: %s", rec.State)
	}
	w.connector.Fail("SubscribePage", nil)

	w.connector.Fail("PageAccess", appads.ErrMetaUnauthorized)
	_, err = w.svc.Choose(w.as(w.owner), goodChoice())
	isErr(t, err, ads.ErrReconnectNeeded)
	if rec, _ := w.conns.Record(w.tenant); rec.State != ads.ConnectionNeedsReconnect {
		t.Errorf("state = %s, want needs_reconnect", rec.State)
	}
	_, err = w.svc.Choose(w.as(w.owner), goodChoice())
	isErr(t, err, ads.ErrReconnectNeeded)
}

func TestChoose_ConcurrentReconnectIsAConflict(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.connected()
	racing := &reconnectingConnector{Connector: w.connector, w: w}
	w2 := newWorldWith(t, func(d *appads.Deps) {
		d.Connector, d.Connections, d.OAuth, d.Access, d.Clock = racing, w.conns, w.oauth, w.access, w.clock
	})
	w2.tenant, w2.owner = w.tenant, w.owner
	_, err := w2.svc.Choose(w.as(w.owner), goodChoice())
	isErr(t, err, shared.ErrVersionConflict)
}

// reconnectingConnector finishes another login while the Page is subscribed.
type reconnectingConnector struct {
	*fake.Connector
	w    *world
	done bool
}

func (r *reconnectingConnector) SubscribePage(ctx context.Context, page appads.Secret, id string) error {
	if !r.done {
		r.done = true
		r.w.connected()
	}
	return r.Connector.SubscribePage(ctx, page, id)
}

func TestDisconnect_RevokesAndForgets(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	if err := w.svc.Disconnect(w.as(w.owner)); err != nil {
		t.Errorf("no connection: %v", err)
	}
	w.connected()
	rec, _ := w.conns.Record(w.tenant)
	plain, _ := fake.Vault{}.Open(rec.Token.Ciphertext, rec.Token.KeyID, appads.TokenBind(w.tenant))
	if err := w.svc.Disconnect(w.as(w.admin)); !errors.Is(err, shared.ErrForbidden) {
		t.Errorf("admin: %v", err)
	}
	if err := w.svc.Disconnect(w.as(w.owner)); err != nil {
		t.Fatal(err)
	}
	if _, ok := w.conns.Record(w.tenant); ok || !w.connector.Revoked(string(plain)) {
		t.Errorf("after Disconnect: kept %v, revoked %v", ok, w.connector.Revoked(string(plain)))
	}
	v, _ := w.svc.Connection(w.as(w.owner))
	if v.State != appads.StateNone {
		t.Errorf("state = %s", v.State)
	}
}

func TestDisconnect_ForgetsEvenWhenMetaFails(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.connected()
	w.connector.Fail("Revoke", appads.ErrMetaUnavailable)
	if err := w.svc.Disconnect(w.as(w.owner)); err != nil {
		t.Fatal(err)
	}
	if _, ok := w.conns.Record(w.tenant); ok {
		t.Error("the token is kept when Meta is down")
	}
	w.connected()
	w.conns.FailWith(errors.New("db down"))
	if err := w.svc.Disconnect(w.as(w.owner)); err == nil {
		t.Error("a failed read was no error")
	}
}

func TestNewService_NeedsEveryPort(t *testing.T) {
	t.Parallel()
	clock := sharedfake.NewClock(start)
	full := appads.Deps{
		Plan: billingfake.NewPlan(), Vault: fake.Vault{}, Connections: fake.NewConnections(), Settings: fake.NewSettings(), OAuth: fake.NewOAuthStates(clock),
		Access: fake.NewAccess(), Ads: fake.NewAds(), Catalog: fake.NewCatalog(), Store: fake.NewStore(), Photos: fake.NewPhotos(),
		Names: fake.Names{}, Idempotency: sharedfake.NewIdempotency(clock), Cache: sharedfake.NewCache(clock),
		Secrets: sharedfake.NewSecrets(), IDs: sharedfake.NewIDs(clock), Tx: sharedfake.NewTxManager(), Clock: clock,
		StoreTemplate: "https://{slug}.encomendo.test",
	}
	if _, err := appads.NewService(full); err != nil {
		t.Fatalf("without the Meta ports: %v", err)
	}
	half := full
	half.Connector = fake.NewConnector()
	if _, err := appads.NewService(half); err == nil {
		t.Error("a Connector without the other Meta ports was accepted")
	}
	for name, edit := range map[string]func(*appads.Deps){
		"Plan": func(d *appads.Deps) { d.Plan = nil }, "Vault": func(d *appads.Deps) { d.Vault = nil }, "Connections": func(d *appads.Deps) { d.Connections = nil },
		"Settings": func(d *appads.Deps) { d.Settings = nil },
		"OAuth":    func(d *appads.Deps) { d.OAuth = nil }, "Access": func(d *appads.Deps) { d.Access = nil },
		"Secrets": func(d *appads.Deps) { d.Secrets = nil }, "Tx": func(d *appads.Deps) { d.Tx = nil },
		"Clock": func(d *appads.Deps) { d.Clock = nil }, "Ads": func(d *appads.Deps) { d.Ads = nil },
		"Catalog": func(d *appads.Deps) { d.Catalog = nil }, "Store": func(d *appads.Deps) { d.Store = nil },
		"Photos": func(d *appads.Deps) { d.Photos = nil }, "Names": func(d *appads.Deps) { d.Names = nil },
		"Idempotency": func(d *appads.Deps) { d.Idempotency = nil }, "Cache": func(d *appads.Deps) { d.Cache = nil },
		"IDs": func(d *appads.Deps) { d.IDs = nil }, "StoreTemplate": func(d *appads.Deps) { d.StoreTemplate = "https://x" },
	} {
		d := full
		edit(&d)
		if _, err := appads.NewService(d); err == nil || !strings.Contains(err.Error(), name) {
			t.Errorf("without %s: %v", name, err)
		}
	}
}

func TestAccess_Allows(t *testing.T) {
	t.Parallel()
	ok := appads.Access{Role: shared.RoleOwner, StoreActive: true, UserActive: true, Member: true}
	if !ok.Allows("ads:connect") {
		t.Error("the owner may not connect")
	}
	for name, a := range map[string]appads.Access{
		"admin":     {Role: shared.RoleAdmin, StoreActive: true, UserActive: true, Member: true},
		"suspended": {Role: shared.RoleOwner, UserActive: true, Member: true},
		"no user":   {Role: shared.RoleOwner, StoreActive: true, Member: true},
		"no member": {Role: shared.RoleOwner, StoreActive: true, UserActive: true},
	} {
		if a.Allows("ads:connect") {
			t.Errorf("%s may connect", name)
		}
	}
}

// "Desconectar" while a pick waits for Meta: the pick's save is a conflict,
// and the token the Dono asked to forget never comes back.
func TestChoose_AfterADisconnectIsAConflict(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.connected()
	racing := &disconnectingConnector{Connector: w.connector, w: w}
	w2 := newWorldWith(t, func(d *appads.Deps) {
		d.Connector, d.Connections, d.OAuth, d.Access, d.Clock = racing, w.conns, w.oauth, w.access, w.clock
	})
	_, err := w2.svc.Choose(w.as(w.owner), goodChoice())
	isErr(t, err, shared.ErrVersionConflict)
	if _, ok := w.conns.Record(w.tenant); ok {
		t.Error("the disconnected token came back")
	}
}

// disconnectingConnector disconnects the store while the Page is subscribed.
type disconnectingConnector struct {
	*fake.Connector
	w *world
}

func (d *disconnectingConnector) SubscribePage(ctx context.Context, page appads.Secret, id string) error {
	if err := d.w.svc.Disconnect(d.w.as(d.w.owner)); err != nil {
		return err
	}
	return d.Connector.SubscribePage(ctx, page, id)
}

// A refusal of the old token never marks a login that finished meanwhile.
func TestAssets_ARefusalDoesNotMarkANewerLogin(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.connected()
	racing := &reconnectThenRefuse{Connector: w.connector, w: w}
	w2 := newWorldWith(t, func(d *appads.Deps) {
		d.Connector, d.Connections, d.OAuth, d.Access, d.Clock = racing, w.conns, w.oauth, w.access, w.clock
	})
	_, err := w2.svc.Assets(w.as(w.owner))
	isErr(t, err, ads.ErrReconnectNeeded)
	if rec, _ := w.conns.Record(w.tenant); rec.State != ads.ConnectionChoosing {
		t.Errorf("the newer login reads %s, want choosing", rec.State)
	}
}

// reconnectThenRefuse finishes a new login, then answers the old token's
// call with Meta's refusal.
type reconnectThenRefuse struct {
	*fake.Connector
	w *world
}

func (r *reconnectThenRefuse) ListPages(context.Context, appads.Secret) ([]ads.Asset, error) {
	r.w.connected()
	return nil, appads.ErrMetaUnauthorized
}

// A Page belongs to one store: a second store picking it reads why.
func TestChoose_APageOfAnotherStoreIsTaken(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.connected()
	if _, err := w.svc.Choose(w.as(w.owner), goodChoice()); err != nil {
		t.Fatal(err)
	}
	other := newWorldWith(t, func(d *appads.Deps) { d.Connector, d.Connections = w.connector, w.conns })
	// The fake ids repeat per world: give the second store an id of its own.
	other.connector, other.tenant = w.connector, shared.TenantID{0xA}
	other.owner = other.principal(shared.RoleOwner)
	other.access.Set(other.tenant, other.owner.UserID(), appads.Access{Role: shared.RoleOwner, StoreActive: true, UserActive: true, Member: true})
	other.connected()
	_, err := other.svc.Choose(other.as(other.owner), goodChoice())
	var v *shared.ValidationError
	if !errors.As(err, &v) || v.Fields[0].Field != "pageId" {
		t.Fatalf("Choose() = %v, want the Page taken", err)
	}
}

// The chosen account's datasets are read first: a dataset there costs one
// call; one of another account is still found.
func TestChoose_ReadsTheChosenAccountsDatasetsFirst(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.connected()
	if _, err := w.svc.Choose(w.as(w.owner), goodChoice()); err != nil || w.connector.Calls("ListDatasets") != 1 {
		t.Fatalf("Choose = %v after %d dataset lists, want 1", err, w.connector.Calls("ListDatasets"))
	}
	in := goodChoice()
	in.DatasetID = fake.DollarDataset.ID
	if v, err := w.svc.Choose(w.as(w.owner), in); err != nil || v.Choice.Dataset != fake.DollarDataset {
		t.Errorf("a dataset of the other account = %+v, %v", v.Choice, err)
	}
}
