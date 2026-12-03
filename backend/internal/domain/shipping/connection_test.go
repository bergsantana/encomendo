package shipping

import (
	"errors"
	"testing"
	"time"

	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

func sealed(s string) Sealed { return Sealed{Ciphertext: []byte(s), KeyID: "k1"} }

func goodSpec() ConnectSpec {
	return ConnectSpec{
		Tenant: testTenant, Access: sealed("access"), Refresh: sealed("refresh"),
		AccessExpires: testNow.Add(30 * 24 * time.Hour), RefreshExpires: testNow.Add(RefreshTokenLife),
		AccountName: "Alta RPM", AccountEmail: "dono@altarpm.com.br", By: testUser, Now: testNow,
	}
}

func TestConnect_Refuses(t *testing.T) {
	t.Parallel()

	tests := map[string]func(*ConnectSpec){
		"no tenant":        func(s *ConnectSpec) { s.Tenant = shared.TenantID{} },
		"no user":          func(s *ConnectSpec) { s.By = shared.UserID{} },
		"no time":          func(s *ConnectSpec) { s.Now = time.Time{} },
		"unsealed access":  func(s *ConnectSpec) { s.Access = Sealed{} },
		"no key id":        func(s *ConnectSpec) { s.Refresh = Sealed{Ciphertext: []byte("x")} },
		"expired access":   func(s *ConnectSpec) { s.AccessExpires = testNow },
		"expired refresh":  func(s *ConnectSpec) { s.RefreshExpires = testNow.Add(-time.Hour) },
		"no access expiry": func(s *ConnectSpec) { s.AccessExpires = time.Time{} },
	}
	for name, mutate := range tests {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			s := goodSpec()
			mutate(&s)
			if _, err := Connect(s); !errors.Is(err, ErrInvalidConnection) {
				t.Errorf("error = %v, want ErrInvalidConnection", err)
			}
		})
	}
}

func TestConnection_Lifecycle(t *testing.T) {
	t.Parallel()

	c, err := Connect(goodSpec())
	if err != nil {
		t.Fatal(err)
	}
	if c.State() != ConnectionConnected || !c.Usable(testNow) || c.Version() != 1 || c.AccountEmail() != "dono@altarpm.com.br" || c.Tenant() != testTenant {
		t.Fatalf("new connection = %+v", c.Record())
	}
	if c.DueForRefresh(testNow) {
		t.Error("a fresh connection is due")
	}
	// Not usable once the access token has expired, though the state is still connected.
	if c.Usable(testNow.Add(31 * 24 * time.Hour)) {
		t.Error("usable after the access token expired")
	}
	// Due 7 days before the access token ends, and at its edge.
	edge := c.AccessExpires().Add(-RefreshWindow)
	if c.DueForRefresh(edge.Add(-time.Second)) || !c.DueForRefresh(edge) || !c.DueForRefresh(edge.Add(time.Hour)) {
		t.Error("DueForRefresh does not follow the 7 day window")
	}
	// Past the refresh token's life nothing helps but a new OAuth.
	if c.DueForRefresh(c.RefreshExpires()) {
		t.Error("due after the refresh token expired")
	}

	later := testNow.Add(24 * 24 * time.Hour)
	if err := c.Refreshed(sealed("access2"), sealed("refresh2"), later.Add(30*24*time.Hour), later); err != nil {
		t.Fatal(err)
	}
	if string(c.Access().Ciphertext) != "access2" || !c.RefreshExpires().Equal(later.Add(RefreshTokenLife)) || !c.RefreshedAt().Equal(later) || c.DueForRefresh(later) {
		t.Errorf("after Refreshed = %+v", c.Record())
	}
	if err := c.Refreshed(Sealed{}, sealed("r"), later.Add(time.Hour), later); !errors.Is(err, ErrInvalidConnection) {
		t.Errorf("Refreshed with an unsealed token = %v", err)
	}
	if err := c.Refreshed(sealed("a"), sealed("r"), later, later); !errors.Is(err, ErrInvalidConnection) {
		t.Errorf("Refreshed with an expired token = %v", err)
	}

	c.RefreshRefused(later)
	if c.State() != ConnectionNeedsReconnect || c.Usable(later) {
		t.Error("a refused refresh left the connection usable")
	}
	// needs_reconnect with a refresh token still valid may be retried when the access token nears its end.
	if !c.DueForRefresh(c.AccessExpires().Add(-time.Hour)) {
		t.Error("a needs_reconnect link with a valid refresh token is never retried")
	}

	spec := goodSpec()
	spec.Access, spec.AccountName = sealed("access3"), "Outra conta"
	if err := c.Reconnect(spec); err != nil {
		t.Fatal(err)
	}
	if c.State() != ConnectionConnected || string(c.Access().Ciphertext) != "access3" || c.AccountName() != "Outra conta" || c.ConnectedBy() != testUser || !c.ConnectedAt().Equal(testNow) {
		t.Errorf("after Reconnect = %+v", c.Record())
	}
	spec.Tenant = shared.TenantID(shared.NewV7(77, [10]byte{7}))
	if err := c.Reconnect(spec); !errors.Is(err, ErrInvalidConnection) {
		t.Errorf("Reconnect with another store's spec = %v", err)
	}
	bad := goodSpec()
	bad.Access = Sealed{}
	if err := c.Reconnect(bad); !errors.Is(err, ErrInvalidConnection) {
		t.Errorf("Reconnect with an unsealed token = %v", err)
	}
}

func TestConnection_RecordRoundTrip(t *testing.T) {
	t.Parallel()

	c, err := Connect(goodSpec())
	if err != nil {
		t.Fatal(err)
	}
	back, err := RestoreConnection(c.Record())
	if err != nil {
		t.Fatal(err)
	}
	if got, want := back.Record(), c.Record(); got.AccountName != want.AccountName || got.State != want.State || !got.AccessExpires.Equal(want.AccessExpires) || got.ConnectedBy != want.ConnectedBy {
		t.Errorf("round trip = %+v, want %+v", got, want)
	}
	for name, mutate := range map[string]func(*ConnectionRecord){
		"no tenant":     func(r *ConnectionRecord) { r.Tenant = shared.TenantID{} },
		"unknown state": func(r *ConnectionRecord) { r.State = "x" },
		"no key":        func(r *ConnectionRecord) { r.Access.KeyID = "" },
		"no expiry":     func(r *ConnectionRecord) { r.AccessExpires = time.Time{} },
		"version 0":     func(r *ConnectionRecord) { r.Version = 0 },
		"no user":       func(r *ConnectionRecord) { r.ConnectedBy = shared.UserID{} },
	} {
		r := c.Record()
		mutate(&r)
		if _, err := RestoreConnection(r); !errors.Is(err, ErrInvalidConnection) {
			t.Errorf("%s: error = %v", name, err)
		}
	}
}
