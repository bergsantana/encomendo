package shippingports

import (
	"context"
	"testing"
	"time"

	"github.com/bergsantana/encomendo/backend/internal/domain/shipping"
)

// ConnectionCases are the contract of Connections and of what StoreSource
// shows the store page of a connection.
var ConnectionCases = []reposCase{
	{"a store has no connection until it connects", connectionNone},
	{"a connection round-trips with its sealed tokens", connectionRoundTrip},
	{"Save raises the version of an existing link and checks it", connectionVersion},
	{"Delete removes the link, and deleting again is no error", connectionDelete},
	{"a store sees its own connection only", connectionIsolation},
	{"the system scope reads and saves the connection of its store", connectionSystem},
	{"the store page and a call outside a transaction are refused", connectionScopes},
	{"the store page gets the token only while connected and unexpired", connectionStoreSource},
}

func (h Harness) getConnection(t *testing.T, s Store) (*shipping.Connection, bool) {
	t.Helper()
	var (
		c     *shipping.Connection
		found bool
	)
	h.must(t, s.Staff(), func(ctx context.Context) error {
		var err error
		c, found, err = h.Connections.Get(ctx)
		return err
	})
	return c, found
}

func connectionNone(t *testing.T, h Harness) {
	s := h.NewStore(t)
	if c, found := h.getConnection(t, s); found || c != nil {
		t.Errorf("a new store has the connection %+v", c)
	}
}

func connectionRoundTrip(t *testing.T, h Harness) {
	s := h.NewStore(t)
	want := h.connect(t, s, 30*24*time.Hour)
	got, found := h.getConnection(t, s)
	if !found {
		t.Fatal("the connection is gone")
	}
	w, g := want.Record(), got.Record()
	if g.Tenant != w.Tenant || g.State != shipping.ConnectionConnected || g.AccountName != w.AccountName || g.AccountEmail != w.AccountEmail ||
		g.ConnectedBy != w.ConnectedBy || string(g.Access.Ciphertext) != string(w.Access.Ciphertext) || g.Access.KeyID != w.Access.KeyID ||
		string(g.Refresh.Ciphertext) != string(w.Refresh.Ciphertext) || g.Refresh.KeyID != w.Refresh.KeyID {
		t.Errorf("connection = %+v, want %+v", g, w)
	}
	if !g.AccessExpires.Equal(w.AccessExpires) || !g.RefreshExpires.Equal(w.RefreshExpires) || !g.ConnectedAt.Equal(w.ConnectedAt) {
		t.Errorf("times = %v %v %v, want %v %v %v", g.AccessExpires, g.RefreshExpires, g.ConnectedAt, w.AccessExpires, w.RefreshExpires, w.ConnectedAt)
	}
}

func connectionVersion(t *testing.T, h Harness) {
	s := h.NewStore(t)
	h.connect(t, s, 30*24*time.Hour)
	c, _ := h.getConnection(t, s)
	stale, _ := h.getConnection(t, s)
	c.RefreshRefused(h.Now())
	h.must(t, s.Staff(), func(ctx context.Context) error { return h.Connections.Save(ctx, c) })
	got, _ := h.getConnection(t, s)
	if got.State() != shipping.ConnectionNeedsReconnect || got.Version() != c.Version()+1 {
		t.Errorf("after the save: %s version %d, want needs_reconnect version %d", got.State(), got.Version(), c.Version()+1)
	}
	stale.RefreshRefused(h.Now())
	if err := h.in(s.Staff(), func(ctx context.Context) error { return h.Connections.Save(ctx, stale) }); !isConflict(err) {
		t.Errorf("a stale save = %v, want a version conflict", err)
	}
}

func connectionDelete(t *testing.T, h Harness) {
	s := h.NewStore(t)
	h.connect(t, s, 30*24*time.Hour)
	h.must(t, s.Staff(), func(ctx context.Context) error { return h.Connections.Delete(ctx) })
	if _, found := h.getConnection(t, s); found {
		t.Error("the connection is still there")
	}
	h.must(t, s.Staff(), func(ctx context.Context) error { return h.Connections.Delete(ctx) })
	h.connect(t, s, 30*24*time.Hour) // a store may connect again
}

func connectionIsolation(t *testing.T, h Harness) {
	a, b := h.NewStore(t), h.NewStore(t)
	h.connect(t, a, 30*24*time.Hour)
	if _, found := h.getConnection(t, b); found {
		t.Error("store B sees store A's connection")
	}
	h.must(t, b.Staff(), func(ctx context.Context) error { return h.Connections.Delete(ctx) })
	if _, found := h.getConnection(t, a); !found {
		t.Error("store B's delete removed store A's connection")
	}
}

func connectionSystem(t *testing.T, h Harness) {
	s := h.NewStore(t)
	h.connect(t, s, 3*24*time.Hour)
	h.must(t, s.System(), func(ctx context.Context) error {
		c, found, err := h.Connections.Get(ctx)
		if err != nil || !found {
			t.Errorf("the worker reads %v, %v", found, err)
			return err
		}
		if !c.DueForRefresh(h.Now()) {
			t.Error("a link expiring in three days is not due for refresh")
		}
		access, refresh := h.sealed("access2"), h.sealed("refresh2")
		if err := c.Refreshed(access, refresh, h.Now().Add(30*24*time.Hour), h.Now()); err != nil {
			return err
		}
		return h.Connections.Save(ctx, c)
	})
	got, _ := h.getConnection(t, s)
	if got.DueForRefresh(h.Now()) || got.State() != shipping.ConnectionConnected {
		t.Errorf("after the worker's refresh: %s, due %v", got.State(), got.DueForRefresh(h.Now()))
	}
}

func connectionScopes(t *testing.T, h Harness) {
	s := h.NewStore(t)
	h.connect(t, s, 30*24*time.Hour)
	if err := h.in(s.Page(), func(ctx context.Context) error { _, _, err := h.Connections.Get(ctx); return err }); err == nil {
		t.Error("the store page read the connection")
	}
	if err := h.in(s.Page(), func(ctx context.Context) error { return h.Connections.Delete(ctx) }); err == nil {
		t.Error("the store page deleted the connection")
	}
	if _, _, err := h.Connections.Get(context.Background()); err == nil {
		t.Error("Get outside a transaction succeeded")
	}
}

// The store page's function returns the sealed access token only while the
// link is connected and the token unexpired (security review, L2).
func connectionStoreSource(t *testing.T, h Harness) {
	live, expired, reconnect := h.NewStore(t), h.NewStore(t), h.NewStore(t)
	c := h.connect(t, live, 30*24*time.Hour)
	h.connect(t, expired, time.Hour)
	h.connect(t, reconnect, 30*24*time.Hour)
	source := func(s Store) (facts struct {
		connected  bool
		ciphertext string
	}) {
		h.must(t, s.Page(), func(ctx context.Context) error {
			f, err := h.StoreSource.Get(ctx)
			facts.connected, facts.ciphertext = f.Connected, string(f.Access.Ciphertext)
			return err
		})
		return facts
	}
	if f := source(live); !f.connected || f.ciphertext != string(c.Access().Ciphertext) {
		t.Errorf("a live connection: %+v", f)
	}
	h.must(t, reconnect.Staff(), func(ctx context.Context) error {
		got, _, err := h.Connections.Get(ctx)
		if err != nil {
			return err
		}
		got.RefreshRefused(h.Now())
		return h.Connections.Save(ctx, got)
	})
	if f := source(reconnect); f.connected || f.ciphertext != "" {
		t.Errorf("a connection that needs reconnecting gave the page %+v", f)
	}
	if f := source(h.NewStore(t)); f.connected || f.ciphertext != "" {
		t.Errorf("a store that never connected gave the page %+v", f)
	}
	h.expire(t, expired)
	if f := source(expired); f.connected || f.ciphertext != "" {
		t.Errorf("an expired token gave the page %+v", f)
	}
}
