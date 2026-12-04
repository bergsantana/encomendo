package ads

import (
	"errors"
	"testing"
	"time"

	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

var (
	testUser   = shared.UserID{9}
	testSealed = Sealed{Ciphertext: []byte("ciphertext"), KeyID: "k1"}
)

func goodChoice() Choice {
	return Choice{
		Page:      Asset{ID: "100200300", Name: "Alta RPM"},
		AdAccount: AdAccount{ID: "act_555", Name: "Alta RPM Anúncios", Currency: "BRL"},
		Dataset:   Asset{ID: "777888", Name: "Alta RPM conjunto"},
	}
}

func goodSpec() ConnectSpec {
	return ConnectSpec{Tenant: testTenant, Token: testSealed, BusinessID: "4242", By: testUser, Now: testNow}
}

func TestConnect_StartsChoosing(t *testing.T) {
	t.Parallel()
	c, err := Connect(goodSpec())
	if err != nil {
		t.Fatal(err)
	}
	if c.State() != ConnectionChoosing || c.Version() != 0 || !c.Choice().IsZero() || c.BusinessID() != "4242" ||
		c.ConnectedBy() != testUser || !c.ConnectedAt().Equal(testNow) || c.Tenant() != testTenant || !c.TokenExpires().IsZero() {
		t.Errorf("connection = %+v", c.Record())
	}
	if !c.Usable(testNow.Add(10 * 365 * 24 * time.Hour)) {
		t.Error("a token without expiry stops being usable")
	}
}

func TestConnect_Refuses(t *testing.T) {
	t.Parallel()
	tests := map[string]func(*ConnectSpec){
		"no tenant":             func(s *ConnectSpec) { s.Tenant = shared.TenantID{} },
		"no user":               func(s *ConnectSpec) { s.By = shared.UserID{} },
		"no time":               func(s *ConnectSpec) { s.Now = time.Time{} },
		"an unsealed token":     func(s *ConnectSpec) { s.Token = Sealed{Ciphertext: []byte("x")} },
		"no business":           func(s *ConnectSpec) { s.BusinessID = "" },
		"a named business":      func(s *ConnectSpec) { s.BusinessID = "loja" },
		"an expiry in the past": func(s *ConnectSpec) { s.TokenExpires = testNow.Add(-time.Second) },
	}
	for name, mutate := range tests {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			s := goodSpec()
			mutate(&s)
			if _, err := Connect(s); !errors.Is(err, ErrInvalidConnection) || !errors.Is(err, shared.ErrInvalid) {
				t.Errorf("Connect() error = %v, want ErrInvalidConnection", err)
			}
		})
	}
}

func TestConnection_Choose(t *testing.T) {
	t.Parallel()
	c, _ := Connect(goodSpec())
	if err := c.Choose(goodChoice(), testNow); err != nil {
		t.Fatal(err)
	}
	if c.State() != ConnectionConnected || c.Choice() != goodChoice() || c.StateAt(testNow) != ConnectionConnected {
		t.Errorf("after Choose: %s %+v", c.State(), c.Choice())
	}
	// The Dono may pick again while connected.
	other := goodChoice()
	other.Page = Asset{ID: "9", Name: "Outra"}
	if err := c.Choose(other, testNow); err != nil || c.Choice().Page.ID != "9" {
		t.Errorf("a second Choose = %v, page %s", err, c.Choice().Page.ID)
	}
}

func TestConnection_Choose_RefusesBadPicks(t *testing.T) {
	t.Parallel()
	long := string(make([]rune, MaxAssetName+1))
	tests := []struct {
		name, field, message string
		mutate               func(*Choice)
	}{
		{"an ad account in dollars", "adAccountId", MsgAdAccountNotBRL, func(c *Choice) { c.AdAccount.Currency = "USD" }},
		{"an ad account without act_", "adAccountId", "Escolha uma conta de anúncios da lista.", func(c *Choice) { c.AdAccount.ID = "555" }},
		{"a page that is not Meta's", "pageId", "Escolha uma página da lista.", func(c *Choice) { c.Page.ID = "page-1" }},
		{"a page with no name", "pageId", "Escolha uma página da lista.", func(c *Choice) { c.Page.Name = "" }},
		{"a dataset name too long", "datasetId", "Escolha um conjunto de dados da lista.", func(c *Choice) { c.Dataset.Name = long }},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			c, _ := Connect(goodSpec())
			choice := goodChoice()
			tt.mutate(&choice)
			err := c.Choose(choice, testNow)
			var v *shared.ValidationError
			if !errors.As(err, &v) || len(v.Fields) != 1 || v.Fields[0].Field != tt.field || v.Fields[0].Message != tt.message {
				t.Fatalf("Choose() error = %v, want %s: %s", err, tt.field, tt.message)
			}
			if c.State() != ConnectionChoosing || !c.Choice().IsZero() {
				t.Error("a refused choice changed the connection")
			}
		})
	}
}

func TestConnection_RefusedAndExpiredNeedReconnect(t *testing.T) {
	t.Parallel()
	c, _ := Connect(goodSpec())
	_ = c.Choose(goodChoice(), testNow)
	c.Refused()
	if c.State() != ConnectionNeedsReconnect || c.Usable(testNow) || c.Choice() != goodChoice() {
		t.Errorf("after Refused: %s, usable %v, choice %+v", c.State(), c.Usable(testNow), c.Choice())
	}
	if err := c.Choose(goodChoice(), testNow); !errors.Is(err, ErrReconnectNeeded) || !errors.Is(err, shared.ErrConflict) {
		t.Errorf("Choose() on a refused token = %v", err)
	}

	spec := goodSpec()
	spec.TokenExpires = testNow.Add(time.Hour)
	e, _ := Connect(spec)
	later := testNow.Add(2 * time.Hour)
	if e.StateAt(testNow) != ConnectionChoosing || e.StateAt(later) != ConnectionNeedsReconnect {
		t.Errorf("states = %s then %s", e.StateAt(testNow), e.StateAt(later))
	}
	if err := e.Choose(goodChoice(), later); !errors.Is(err, ErrReconnectNeeded) {
		t.Errorf("Choose() on an expired token = %v", err)
	}
}

func TestConnection_ReconnectForgetsThePicks(t *testing.T) {
	t.Parallel()
	c, _ := Connect(goodSpec())
	_ = c.Choose(goodChoice(), testNow)
	c.Refused()
	spec := goodSpec()
	spec.BusinessID, spec.Token, spec.Now = "5151", Sealed{Ciphertext: []byte("new"), KeyID: "k2"}, testNow.Add(time.Hour)
	if err := c.Reconnect(spec); err != nil {
		t.Fatal(err)
	}
	if c.State() != ConnectionChoosing || !c.Choice().IsZero() || c.BusinessID() != "5151" || c.Token().KeyID != "k2" ||
		!c.ConnectedAt().Equal(spec.Now) {
		t.Errorf("after Reconnect: %+v", c.Record())
	}
	other := goodSpec()
	other.Tenant = shared.TenantID{7}
	if err := c.Reconnect(other); !errors.Is(err, ErrInvalidConnection) {
		t.Errorf("Reconnect() for another store = %v", err)
	}
	if err := c.Reconnect(ConnectSpec{}); !errors.Is(err, ErrInvalidConnection) {
		t.Errorf("Reconnect() with nothing = %v", err)
	}
}

func TestRestoreConnection(t *testing.T) {
	t.Parallel()
	c, _ := Connect(goodSpec())
	_ = c.Choose(goodChoice(), testNow)
	stored := c.Record()
	stored.Version = 1
	c, _ = RestoreConnection(stored)
	back, err := RestoreConnection(c.Record())
	if err != nil || back.Record().Choice != c.Choice() || back.State() != ConnectionConnected {
		t.Fatalf("round trip = %+v, %v", back, err)
	}
	tests := map[string]func(*ConnectionRecord){
		"no tenant":               func(r *ConnectionRecord) { r.Tenant = shared.TenantID{} },
		"no author":               func(r *ConnectionRecord) { r.ConnectedBy = shared.UserID{} },
		"version 0":               func(r *ConnectionRecord) { r.Version = 0 },
		"unsealed":                func(r *ConnectionRecord) { r.Token = Sealed{} },
		"a bad business":          func(r *ConnectionRecord) { r.BusinessID = "x" },
		"an unknown state":        func(r *ConnectionRecord) { r.State = "paused" },
		"connected without picks": func(r *ConnectionRecord) { r.Choice = Choice{} },
		"choosing with picks":     func(r *ConnectionRecord) { r.State = ConnectionChoosing },
		"picks in dollars":        func(r *ConnectionRecord) { r.Choice.AdAccount.Currency = "USD" },
	}
	for name, mutate := range tests {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			r := c.Record()
			mutate(&r)
			if _, err := RestoreConnection(r); !errors.Is(err, ErrInvalidConnection) {
				t.Errorf("RestoreConnection() = %v, want ErrInvalidConnection", err)
			}
		})
	}
	// A refused connection may hold its picks or none.
	r := c.Record()
	r.State = ConnectionNeedsReconnect
	if _, err := RestoreConnection(r); err != nil {
		t.Errorf("needs_reconnect with picks: %v", err)
	}
	r.Choice = Choice{}
	if _, err := RestoreConnection(r); err != nil {
		t.Errorf("needs_reconnect without picks: %v", err)
	}
}

func TestSealed_Valid(t *testing.T) {
	t.Parallel()
	if !testSealed.Valid() || (Sealed{KeyID: "k"}).Valid() || (Sealed{Ciphertext: []byte("x")}).Valid() {
		t.Error("Valid() is wrong")
	}
}
