package adsports

import (
	"context"
	"encoding/binary"
	"errors"
	"strconv"
	"testing"
	"time"

	appads "github.com/bergsantana/encomendo/backend/internal/app/ads"
	appshared "github.com/bergsantana/encomendo/backend/internal/app/shared"
	"github.com/bergsantana/encomendo/backend/internal/domain/ads"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// Store is one store of the suite, with a staff user.
type Store struct {
	Tenant shared.TenantID
	User   shared.UserID
}

// Staff returns the staff scope of the store.
func (s Store) Staff() appshared.Scope { return appshared.Scope{TenantID: s.Tenant, UserID: s.User} }

// System returns the store's system scope, the worker's.
func (s Store) System() appshared.Scope { return appshared.Scope{TenantID: s.Tenant, System: true} }

// Page returns the store page scope.
func (s Store) Page() appshared.Scope { return appshared.Scope{TenantID: s.Tenant, Store: true} }

// ConnectionsHarness is a Connections repository with what the suite needs
// around it.
type ConnectionsHarness struct {
	Connections appads.Connections
	Tx          appshared.TxManager
	// NewStore returns a new store with a staff user.
	NewStore func(t *testing.T) Store
	// Now is the time the suite stamps connections with.
	Now func() time.Time
}

type connectionsCase struct {
	name string
	run  func(*testing.T, ConnectionsHarness)
}

// ConnectionsCases are the contract of appads.Connections.
var ConnectionsCases = []connectionsCase{
	{"a store has no connection until it connects", connectionsNone},
	{"a connection round-trips, picks and expiry included", connectionsRoundTrip},
	{"Save raises the version and refuses a stale one", connectionsVersion},
	{"a new connection saved over a changed one is a conflict", connectionsDoubleInsert},
	{"Delete removes it, and deleting again is no error", connectionsDelete},
	{"a stored connection saved after Delete is a conflict", connectionsSaveAfterDelete},
	{"a Page belongs to one store", connectionsPageTaken},
	{"a store sees and deletes its own connection only", connectionsIsolation},
	{"the system scope reads and saves its store's", connectionsSystem},
	{"the store page, no user and no transaction are refused", connectionsScopes},
	{"a failed transaction keeps nothing", connectionsRollback},
}

// RunConnections runs every case; fresh makes a new harness for each.
func RunConnections(t *testing.T, fresh func(t *testing.T) ConnectionsHarness) {
	t.Helper()
	for _, c := range ConnectionsCases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			c.run(t, fresh(t))
		})
	}
}

func (h ConnectionsHarness) in(scope appshared.Scope, fn func(ctx context.Context) error) error {
	return h.Tx.WithinTx(appshared.WithScope(context.Background(), scope), fn)
}

func (h ConnectionsHarness) must(t *testing.T, scope appshared.Scope, fn func(ctx context.Context) error) {
	t.Helper()
	if err := h.in(scope, fn); err != nil {
		t.Fatal(err)
	}
}

func (h ConnectionsHarness) get(t *testing.T, s Store) (*ads.Connection, bool) {
	t.Helper()
	var (
		c     *ads.Connection
		found bool
	)
	h.must(t, s.Staff(), func(ctx context.Context) error {
		var err error
		c, found, err = h.Connections.Get(ctx)
		return err
	})
	return c, found
}

// connect saves a new choosing connection for the store.
func (h ConnectionsHarness) connect(t *testing.T, s Store, expires time.Time) *ads.Connection {
	t.Helper()
	c, err := ads.Connect(ads.ConnectSpec{
		Tenant: s.Tenant, Token: ads.Sealed{Ciphertext: []byte("sealed-" + s.Tenant.String()), KeyID: "k1"},
		TokenExpires: expires, BusinessID: "4242", By: s.User, Now: h.Now(),
	})
	if err != nil {
		t.Fatal(err)
	}
	h.must(t, s.Staff(), func(ctx context.Context) error { return h.Connections.Save(ctx, c) })
	return c
}

// choiceOf is a pick whose Page is the store's own: a Page belongs to one
// store, and the suites share one table when they run on Postgres.
func choiceOf(s Store) ads.Choice {
	return ads.Choice{
		Page:      ads.Asset{ID: strconv.FormatUint(binary.BigEndian.Uint64(s.Tenant[8:]), 10), Name: "Alta RPM"},
		AdAccount: ads.AdAccount{ID: "act_555", Name: "Alta RPM Anúncios", Currency: "BRL"},
		Dataset:   ads.Asset{ID: "900100", Name: "Conjunto"},
	}
}

func connectionsNone(t *testing.T, h ConnectionsHarness) {
	if c, found := h.get(t, h.NewStore(t)); found || c != nil {
		t.Errorf("a new store has %+v", c)
	}
}

func connectionsRoundTrip(t *testing.T, h ConnectionsHarness) {
	s := h.NewStore(t)
	expires := h.Now().Add(60 * 24 * time.Hour).Truncate(time.Microsecond)
	h.connect(t, s, expires)
	c, _ := h.get(t, s)
	choice := choiceOf(s)
	if err := c.Choose(choice, h.Now()); err != nil {
		t.Fatal(err)
	}
	h.must(t, s.Staff(), func(ctx context.Context) error { return h.Connections.Save(ctx, c) })
	got, found := h.get(t, s)
	if !found {
		t.Fatal("the connection is gone")
	}
	w, g := c.Record(), got.Record()
	if g.Tenant != w.Tenant || g.State != ads.ConnectionConnected || g.Choice != choice || g.BusinessID != "4242" ||
		g.ConnectedBy != s.User || string(g.Token.Ciphertext) != string(w.Token.Ciphertext) || g.Token.KeyID != "k1" ||
		!g.TokenExpires.Equal(expires) || g.Version != 2 {
		t.Errorf("connection = %+v, want %+v", g, w)
	}
	other := h.NewStore(t)
	h.connect(t, other, time.Time{})
	if got, _ := h.get(t, other); !got.TokenExpires().IsZero() {
		t.Errorf("a token without expiry reads %v", got.TokenExpires())
	}
}

func connectionsVersion(t *testing.T, h ConnectionsHarness) {
	s := h.NewStore(t)
	h.connect(t, s, time.Time{})
	c, _ := h.get(t, s)
	stale, _ := h.get(t, s)
	c.Refused()
	h.must(t, s.Staff(), func(ctx context.Context) error { return h.Connections.Save(ctx, c) })
	if got, _ := h.get(t, s); got.State() != ads.ConnectionNeedsReconnect || got.Version() != 2 {
		t.Errorf("after the save: %s v%d", got.State(), got.Version())
	}
	stale.Refused()
	err := h.in(s.Staff(), func(ctx context.Context) error { return h.Connections.Save(ctx, stale) })
	if !errors.Is(err, shared.ErrVersionConflict) {
		t.Errorf("a stale save = %v, want a version conflict", err)
	}
}

func connectionsDoubleInsert(t *testing.T, h ConnectionsHarness) {
	s := h.NewStore(t)
	h.connect(t, s, time.Time{})
	c, _ := h.get(t, s)
	c.Refused()
	h.must(t, s.Staff(), func(ctx context.Context) error { return h.Connections.Save(ctx, c) })
	again, _ := ads.Connect(ads.ConnectSpec{
		Tenant: s.Tenant, Token: ads.Sealed{Ciphertext: []byte("x"), KeyID: "k1"}, BusinessID: "1", By: s.User, Now: h.Now(),
	})
	err := h.in(s.Staff(), func(ctx context.Context) error { return h.Connections.Save(ctx, again) })
	if !errors.Is(err, shared.ErrVersionConflict) {
		t.Errorf("a second first save = %v, want a version conflict", err)
	}
}

func connectionsDelete(t *testing.T, h ConnectionsHarness) {
	s := h.NewStore(t)
	h.connect(t, s, time.Time{})
	h.must(t, s.Staff(), func(ctx context.Context) error { return h.Connections.Delete(ctx) })
	if _, found := h.get(t, s); found {
		t.Error("the connection is still there")
	}
	h.must(t, s.Staff(), func(ctx context.Context) error { return h.Connections.Delete(ctx) })
	h.connect(t, s, time.Time{})
}

func connectionsIsolation(t *testing.T, h ConnectionsHarness) {
	a, b := h.NewStore(t), h.NewStore(t)
	c := h.connect(t, a, time.Time{})
	if _, found := h.get(t, b); found {
		t.Error("store B sees store A's connection")
	}
	h.must(t, b.Staff(), func(ctx context.Context) error { return h.Connections.Delete(ctx) })
	if _, found := h.get(t, a); !found {
		t.Error("store B's delete removed store A's connection")
	}
	err := h.in(b.Staff(), func(ctx context.Context) error { return h.Connections.Save(ctx, c) })
	if !errors.Is(err, shared.ErrForbidden) {
		t.Errorf("store B saving A's connection = %v, want forbidden", err)
	}
}

func connectionsSystem(t *testing.T, h ConnectionsHarness) {
	s := h.NewStore(t)
	h.connect(t, s, time.Time{})
	h.must(t, s.System(), func(ctx context.Context) error {
		c, found, err := h.Connections.Get(ctx)
		if err != nil || !found {
			t.Errorf("the system scope reads %v, %v", found, err)
			return err
		}
		c.Refused()
		return h.Connections.Save(ctx, c)
	})
	if got, _ := h.get(t, s); got.State() != ads.ConnectionNeedsReconnect {
		t.Errorf("state = %s", got.State())
	}
}

func connectionsScopes(t *testing.T, h ConnectionsHarness) {
	s := h.NewStore(t)
	c := h.connect(t, s, time.Time{})
	for name, scope := range map[string]appshared.Scope{
		"store page": s.Page(), "no user": {TenantID: s.Tenant}, "empty": {},
	} {
		err := h.in(scope, func(ctx context.Context) error { _, _, err := h.Connections.Get(ctx); return err })
		if err == nil {
			t.Errorf("Get as %s was allowed", name)
		}
		if err := h.in(scope, func(ctx context.Context) error { return h.Connections.Delete(ctx) }); err == nil {
			t.Errorf("Delete as %s was allowed", name)
		}
		if err := h.in(scope, func(ctx context.Context) error { return h.Connections.Save(ctx, c) }); err == nil {
			t.Errorf("Save as %s was allowed", name)
		}
	}
	ctx := appshared.WithScope(context.Background(), s.Staff())
	if _, _, err := h.Connections.Get(ctx); err == nil {
		t.Error("Get outside a transaction was allowed")
	}
	if _, found := h.get(t, s); !found {
		t.Error("a refused scope removed the connection")
	}
}

func connectionsRollback(t *testing.T, h ConnectionsHarness) {
	s := h.NewStore(t)
	boom := errors.New("boom")
	err := h.in(s.Staff(), func(ctx context.Context) error {
		c, _ := ads.Connect(ads.ConnectSpec{
			Tenant: s.Tenant, Token: ads.Sealed{Ciphertext: []byte("x"), KeyID: "k1"}, BusinessID: "1", By: s.User, Now: h.Now(),
		})
		if err := h.Connections.Save(ctx, c); err != nil {
			return err
		}
		return boom
	})
	if !errors.Is(err, boom) {
		t.Fatalf("err = %v", err)
	}
	if _, found := h.get(t, s); found {
		t.Error("a rolled-back save was kept")
	}
}

func connectionsSaveAfterDelete(t *testing.T, h ConnectionsHarness) {
	s := h.NewStore(t)
	h.connect(t, s, time.Time{})
	c, _ := h.get(t, s)
	h.must(t, s.Staff(), func(ctx context.Context) error { return h.Connections.Delete(ctx) })
	if err := c.Choose(choiceOf(s), h.Now()); err != nil {
		t.Fatal(err)
	}
	err := h.in(s.Staff(), func(ctx context.Context) error { return h.Connections.Save(ctx, c) })
	if !errors.Is(err, shared.ErrVersionConflict) {
		t.Errorf("a save after Delete = %v, want a version conflict", err)
	}
	if _, found := h.get(t, s); found {
		t.Error("the deleted connection came back")
	}
}

func connectionsPageTaken(t *testing.T, h ConnectionsHarness) {
	a, b := h.NewStore(t), h.NewStore(t)
	for _, s := range []Store{a, b} {
		h.connect(t, s, time.Time{})
	}
	pick := func(s Store) error {
		c, _ := h.get(t, s)
		if err := c.Choose(choiceOf(a), h.Now()); err != nil {
			t.Fatal(err)
		}
		return h.in(s.Staff(), func(ctx context.Context) error { return h.Connections.Save(ctx, c) })
	}
	if err := pick(a); err != nil {
		t.Fatal(err)
	}
	if err := pick(b); !errors.Is(err, appads.ErrPageTaken) {
		t.Errorf("store B picking A's Page = %v, want ErrPageTaken", err)
	}
	if got, _ := h.get(t, b); got.State() != ads.ConnectionChoosing {
		t.Errorf("store B is %s", got.State())
	}
}
