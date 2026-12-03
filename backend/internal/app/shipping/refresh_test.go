package shipping_test

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"strings"
	"testing"
	"time"

	appshipping "github.com/bergsantana/encomendo/backend/internal/app/shipping"
	"github.com/bergsantana/encomendo/backend/internal/app/shipping/fake"
	"github.com/bergsantana/encomendo/backend/internal/domain/identity"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
	"github.com/bergsantana/encomendo/backend/internal/domain/shipping"
)

// ring is a Vault whose current key a test can rotate.
type ring struct{ id string }

func (r *ring) Seal(plain, bind []byte) ([]byte, string, error) {
	return fake.Vault{KeyID: r.id}.Seal(plain, bind)
}

func (r *ring) Open(ct []byte, id string, bind []byte) ([]byte, error) {
	return fake.Vault{}.Open(ct, id, bind)
}

func (w *world) connection() *shipping.Connection {
	w.t.Helper()
	var c *shipping.Connection
	err := w.inTx(w.owner, func(ctx context.Context) error {
		var err error
		c, _, err = w.store.Connections().Get(ctx)
		return err
	})
	if err != nil {
		w.t.Fatal(err)
	}
	return c
}

func (w *world) refresh() error { return w.svc.RefreshDue(w.as(w.system), w.tenant) }

func TestRefreshDue_RenewsAndReseals(t *testing.T) {
	t.Parallel()
	keys := &ring{id: "fake-1"}
	w := newWorldWith(t, func(d *appshipping.Deps) { d.Vault = keys })
	w.setup()
	if err := w.refresh(); err != nil || w.provider.Calls("Refresh") != 0 {
		t.Fatalf("a fresh connection was refreshed: %v, %d calls", err, w.provider.Calls("Refresh"))
	}
	w.clock.Advance(24 * 24 * time.Hour) // the access token expires in 6 days
	keys.id = "fake-2"                   // the ring rotated
	if err := w.refresh(); err != nil {
		t.Fatal(err)
	}
	if w.provider.Calls("Refresh") != 1 {
		t.Errorf("Refresh calls = %d, want 1", w.provider.Calls("Refresh"))
	}
	c := w.connection()
	if c.Access().KeyID != "fake-2" || c.Refresh().KeyID != "fake-2" {
		t.Errorf("tokens sealed under %s and %s, want the current key fake-2", c.Access().KeyID, c.Refresh().KeyID)
	}
	if want := w.clock.Now().Add(30 * 24 * time.Hour); !c.AccessExpires().Equal(want) || c.State() != shipping.ConnectionConnected {
		t.Errorf("connection = %v until %v", c.State(), c.AccessExpires())
	}
	plain, err := fake.Vault{}.Open(c.Refresh().Ciphertext, "fake-2", appshipping.TokenBind(w.tenant, appshipping.SlotRefresh))
	if err != nil || !strings.HasPrefix(string(plain), "refresh-") {
		t.Errorf("refresh token = %q, %v", plain, err)
	}
	if err := w.refresh(); err != nil || w.provider.Calls("Refresh") != 1 {
		t.Errorf("a renewed connection was refreshed again: %v", err)
	}
}

func TestRefreshDue_RefusedMarksReconnect(t *testing.T) {
	t.Parallel()
	for name, refusal := range map[string]error{
		"unauthorized": appshipping.ErrProviderUnauthorized,
		"refused":      appshipping.NewRefusedError([]string{"invalid_grant"}, nil),
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			w := newWorld(t)
			w.setup()
			w.clock.Advance(25 * 24 * time.Hour)
			w.provider.Fail("Refresh", refusal)
			if err := w.refresh(); err != nil {
				t.Fatalf("a refused refresh is an outcome, not an error: %v", err)
			}
			if got := w.connection().State(); got != shipping.ConnectionNeedsReconnect {
				t.Errorf("state = %s, want needs_reconnect", got)
			}
		})
	}
}

func TestRefreshDue_OutageLeavesTheConnectionAlone(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.setup()
	before := w.connection().Record()
	w.clock.Advance(25 * 24 * time.Hour)
	w.provider.Fail("Refresh", appshipping.ErrProviderUnavailable)
	if err := w.refresh(); !isMatch(err, appshipping.ErrProviderUnavailable) {
		t.Errorf("RefreshDue = %v, want unavailable", err)
	}
	after := w.connection().Record()
	if after.State != shipping.ConnectionConnected || string(after.Access.Ciphertext) != string(before.Access.Ciphertext) || after.Version != before.Version {
		t.Errorf("an outage changed the connection: %+v", after)
	}
}

func TestRefreshDue_NothingToDo(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	if err := w.refresh(); err != nil {
		t.Errorf("no connection: %v", err)
	}
	w.setup()
	w.clock.Advance(50 * 24 * time.Hour) // the refresh token is past its 45 days: only a new OAuth helps
	if err := w.refresh(); err != nil || w.provider.Calls("Refresh") != 0 {
		t.Errorf("a connection with a dead refresh token was refreshed: %v", err)
	}
	off := newWorldWith(t, func(d *appshipping.Deps) { d.Provider = nil })
	if err := off.refresh(); err != nil {
		t.Errorf("provider off: %v", err)
	}
}

func TestSecret_IsRedactedEverywhere(t *testing.T) {
	t.Parallel()
	s := appshipping.NewSecret("tok-abc-123")
	type holder struct{ Token appshipping.Secret }
	var out strings.Builder
	h := slog.New(slog.NewJSONHandler(&out, nil))
	h.Info("call", "token", s, "holder", holder{Token: s})
	j, _ := json.Marshal(holder{Token: s})
	for _, text := range []string{
		fmt.Sprint(s), fmt.Sprintf("%v %+v %#v %s %q %x", s, s, s, s, s, s), fmt.Sprint(holder{Token: s}), string(j), out.String(),
	} {
		if strings.Contains(text, "tok-abc-123") || strings.Contains(text, "abc") {
			t.Errorf("a secret printed: %s", text)
		}
	}
	if s.Reveal() != "tok-abc-123" || s.IsZero() || !(appshipping.Secret{}).IsZero() {
		t.Error("Reveal or IsZero is wrong")
	}
}

func TestRefusedError_MasksDocumentsAndMatchesTheSentinel(t *testing.T) {
	t.Parallel()
	e := appshipping.NewRefusedError([]string{
		"CPF 123.456.789-09 inválido", "CNPJ 12.345.678/0001-90 inválido", "documento 12345678909 inválido", "peso 800 g",
	}, []string{"x"})
	msg := e.Message()
	for _, leak := range []string{"123.456.789-09", "12.345.678/0001-90", "12345678909"} {
		if strings.Contains(msg, leak) || strings.Contains(e.Error(), leak) {
			t.Errorf("the refusal prints %s: %s", leak, msg)
		}
	}
	if !strings.Contains(msg, "peso 800 g") || !strings.HasPrefix(msg, "O Melhor Envio recusou: ") || !strings.HasSuffix(msg, ".") {
		t.Errorf("message = %q", msg)
	}
	wrapped := fmt.Errorf("add to cart: %w", e)
	if !isMatch(wrapped, appshipping.ErrProviderRefused) {
		t.Error("the refusal does not match ErrProviderRefused")
	}
}

// The CNPJ may carry letters from 2026 (12 alphanumeric characters and two
// check digits); the refusal must not echo one, formatted or not, and must
// leave ordinary words alone.
func TestMaskDocuments_AlphanumericCNPJ(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct{ in, want string }{
		"raw":               {"CNPJ 12ABC34501DE35 inválido", "CNPJ [redacted] inválido"},
		"formatted":         {"CNPJ 12.ABC.345/01DE-35 inválido", "CNPJ [redacted] inválido"},
		"formatted, digits": {"CNPJ 12.345.678/0001-90 inválido", "CNPJ [redacted] inválido"},
		"at the edges":      {"12ABC34501DE35", "[redacted]"},
		"in parentheses":    {"(12ABC34501DE35)", "([redacted])"},
		"ordinary words":    {"PESO MAXIMO EXCEDIDO PARA SEDEX CEP 01310100 ok", "PESO MAXIMO EXCEDIDO PARA SEDEX CEP 01310100 ok"},
		"a label code":      {"etiqueta AB123456789BR e ORDER12", "etiqueta AB123456789BR e ORDER12"},
		"a long word":       {"ABCDEFGHIJKLMNOPQRSTUV12", "ABCDEFGHIJKLMNOPQRSTUV12"},
		"too short":         {"12ABC34501DE3", "12ABC34501DE3"},
		"raw, lowercase":    {"cnpj 12abc34501de35 inválido", "cnpj [redacted] inválido"},
		"formatted, lower":  {"CNPJ 12.abc.345/01de-35 inválido", "CNPJ [redacted] inválido"},
		"raw, mixed case":   {"CNPJ 12aBc34501De35", "CNPJ [redacted]"},
		"a lowercase word":  {"peso maximo excedido para sedex", "peso maximo excedido para sedex"},
	} {
		if got := appshipping.MaskDocuments(c.in); got != c.want {
			t.Errorf("%s: %q, want %q", name, got, c.want)
		}
	}
	e := appshipping.NewRefusedError([]string{"CNPJ 12.ABC.345/01DE-35 e 12ABC34501DE35 e 12abc34501de35"}, nil)
	if strings.Contains(strings.ToUpper(e.Message()), "ABC") {
		t.Errorf("the refusal prints the CNPJ: %s", e.Message())
	}
}

func TestAccess_AllowsOnlyAnActiveMember(t *testing.T) {
	t.Parallel()
	good := appshipping.Access{Role: shared.RoleOwner, StoreActive: true, UserActive: true, Member: true}
	if !good.Allows(identity.PermShippingConnect) {
		t.Fatal("an active owner may not connect")
	}
	for name, a := range map[string]appshipping.Access{
		"store suspended": {Role: shared.RoleOwner, UserActive: true, Member: true},
		"user inactive":   {Role: shared.RoleOwner, StoreActive: true, Member: true},
		"not a member":    {Role: shared.RoleOwner, StoreActive: true, UserActive: true},
		"admin":           {Role: shared.RoleAdmin, StoreActive: true, UserActive: true, Member: true},
		"no role":         {StoreActive: true, UserActive: true, Member: true},
	} {
		if a.Allows(identity.PermShippingConnect) {
			t.Errorf("%s may connect", name)
		}
	}
}

func TestTokenBind_SeparatesStoresAndSlots(t *testing.T) {
	t.Parallel()
	a, b := shared.TenantID{1}, shared.TenantID{2}
	binds := [][]byte{
		appshipping.TokenBind(a, appshipping.SlotAccess), appshipping.TokenBind(a, appshipping.SlotRefresh),
		appshipping.TokenBind(b, appshipping.SlotAccess), appshipping.TokenBind(b, appshipping.SlotRefresh),
	}
	seen := map[string]bool{}
	for _, bind := range binds {
		if seen[string(bind)] {
			t.Errorf("two binds are equal: %q", bind)
		}
		seen[string(bind)] = true
	}
}

func TestShipmentPosted_NamesItselfAndLeadsWithTheOrder(t *testing.T) {
	t.Parallel()
	ev := appshipping.ShipmentPosted{Order: shared.OrderID{1}, Shipment: shared.ShipmentID{2}, Carrier: shipping.CarrierCorreios, Code: "AA123456789BR", PostedAt: start, Confirmed: true}
	if ev.EventName() != "shipping.shipment_posted" {
		t.Errorf("name = %q", ev.EventName())
	}
	b, err := json.Marshal(ev)
	if err != nil || !strings.HasPrefix(string(b), `{"order":`) {
		t.Errorf("payload = %s, %v: the relay reads the order key first", b, err)
	}
}
