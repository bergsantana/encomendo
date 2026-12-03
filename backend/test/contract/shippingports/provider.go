package shippingports

import (
	"context"
	"errors"
	"net/url"
	"slices"
	"strings"
	"testing"
	"time"

	appshipping "github.com/bergsantana/encomendo/backend/internal/app/shipping"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
	"github.com/bergsantana/encomendo/backend/internal/domain/shipping"
)

// ProviderHarness is a Provider under test, with the levers the suite pulls
// to play what only Melhor Envio does: a posted label, a spent balance, a
// revoked app, an outage. The fake (app/shipping/fake), the adapter over
// recorded answers (adapter/melhorenvio) and the adapter over mefake each
// build one.
type ProviderHarness struct {
	Provider appshipping.Provider
	// Code is an OAuth code Exchange accepts, and BadCode one it refuses.
	Code, BadCode string
	// Expected is what Calculate must return for CalcInput, matched by
	// option id; nil checks the invariants only (the fake server prices by
	// its own rules).
	Expected []shipping.Option
	// ErroredService is the service id of an entry Melhor Envio answers with
	// an error, which Calculate must drop; empty skips the check.
	ErroredService string
	// BalanceCents is the balance before anything is bought. BalanceMoves is
	// true when Checkout and Cancel change it.
	BalanceCents int64
	BalanceMoves bool
	// Post marks the label posted with the tracking code and returns the
	// time; Deliver marks it delivered and returns the time.
	Post    func(t *testing.T, providerID, code string) time.Time
	Deliver func(t *testing.T, providerID string) time.Time
	// SetBalance sets the account's balance, in cents.
	SetBalance func(t *testing.T, cents int64)
	// Revoke makes every token fail as the owner revoking the app does.
	Revoke func(t *testing.T)
	// Break makes Melhor Envio answer 503 (on) or heals it (off).
	Break func(t *testing.T, on bool)
}

type providerCase struct {
	name string
	run  func(*testing.T, ProviderHarness)
}

// ProviderCases are the contract of appshipping.Provider.
var ProviderCases = []providerCase{
	{"AuthorizeURL carries the state", providerAuthorizeURL},
	{"Exchange gives tokens that work, and Refresh gives new ones", providerTokens},
	{"Exchange refuses a bad code with a refusal that names no token", providerBadCode},
	{"Account and Balance read the account", providerAccount},
	{"Calculate returns the priced options with their packing and drops the errored", providerCalculate},
	{"Calculate with a service id returns that service only", providerCalculateOne},
	{"the cart keeps a label by its tag until it is removed", providerCart},
	{"checkout, generate and print take a label to its PDF", providerLabel},
	{"a checkout the balance cannot pay is ErrInsufficientBalance and leaves the cart as it was", providerBalance},
	{"Cancel returns a paid label's price, and a posted label is refused", providerCancel},
	{"OrderStatus and Track follow a label to posted and delivered", providerTrack},
	{"a label that does not exist is ErrProviderNotFound", providerNotFound},
	{"a revoked token is ErrProviderUnauthorized on every call", providerRevoked},
	{"an outage is ErrProviderUnavailable and carries no token", providerOutage},
}

// RunProvider runs every case of the Provider's contract; fresh makes a new
// harness for each.
func RunProvider(t *testing.T, fresh func(t *testing.T) ProviderHarness) {
	t.Helper()
	for _, c := range ProviderCases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			c.run(t, fresh(t))
		})
	}
}

var providerBG = context.Background()

// connected exchanges the harness's code and returns the access token.
func (h ProviderHarness) connected(t *testing.T) (appshipping.Secret, appshipping.Tokens) {
	t.Helper()
	tokens, err := h.Provider.Exchange(providerBG, h.Code)
	if err != nil {
		t.Fatalf("Exchange: %v", err)
	}
	return tokens.Access, tokens
}

// calcInput is a quote of two units of one parcel with a package.
func calcInput(t *testing.T) appshipping.CalcInput {
	t.Helper()
	p := pkg(t)
	return appshipping.CalcInput{
		From: "04538132", To: "20040020", Declare: true,
		Parcels: []shipping.Parcel{{Ref: "item:aaaa", Name: "Retrovisor", Package: &p, Quantity: 2, Value: brl(t, 10000)}},
	}
}

// cartInput is a PAC label of one volume with the tag.
func cartInput(t *testing.T, tag string) appshipping.CartInput {
	t.Helper()
	origin, err := shipping.NewOrigin(originInput())
	if err != nil {
		t.Fatal(err)
	}
	doc, err := shipping.ParseRecipientDocument("529.982.247-25")
	if err != nil {
		t.Fatal(err)
	}
	in := calcInput(t)
	return appshipping.CartInput{
		ServiceID: "1", From: origin, Declare: true, Tag: tag, OrderNumber: "P-0231",
		To: shipping.Recipient{
			Name: "Ana Souza", Phone: "21987654321", Email: "ana@exemplo.com.br", Document: doc,
			Address: shipping.Address{
				PostalCode: "20040020", Street: "Rua da Assembleia", Number: "10", District: "Centro", City: "Rio de Janeiro", State: "RJ",
			},
		},
		Plan: shipping.LabelPlan{
			Volume: 1, Parcels: in.Parcels,
			Volumes: []shipping.Volume{{Package: *in.Parcels[0].Package, Products: []shipping.VolumeProduct{{Ref: "item:aaaa", Quantity: 2}}}},
		},
	}
}

// addLabel puts a label in the cart and fails the test otherwise.
func addLabel(t *testing.T, h ProviderHarness, access appshipping.Secret, tag string) appshipping.CartItem {
	t.Helper()
	item, err := h.Provider.AddToCart(providerBG, access, cartInput(t, tag))
	if err != nil {
		t.Fatalf("AddToCart: %v", err)
	}
	if item.ID == "" || item.Price.Cents() <= 0 || item.Price.Currency() != shipping.Currency {
		t.Fatalf("AddToCart = %+v, want an id and a price in BRL", item)
	}
	return item
}

// paid takes a label through checkout and generate.
func paid(t *testing.T, h ProviderHarness, access appshipping.Secret, id string) {
	t.Helper()
	if err := h.Provider.Checkout(providerBG, access, []string{id}); err != nil {
		t.Fatalf("Checkout: %v", err)
	}
	if err := h.Provider.Generate(providerBG, access, []string{id}); err != nil {
		t.Fatalf("Generate: %v", err)
	}
}

func balanceOf(t *testing.T, h ProviderHarness, access appshipping.Secret) int64 {
	t.Helper()
	m, err := h.Provider.Balance(providerBG, access)
	if err != nil {
		t.Fatalf("Balance: %v", err)
	}
	return m.Cents()
}

func providerAuthorizeURL(t *testing.T, h ProviderHarness) {
	u, err := url.Parse(h.Provider.AuthorizeURL("state-123"))
	if err != nil {
		t.Fatal(err)
	}
	if got := u.Query().Get("state"); got != "state-123" {
		t.Errorf("state = %q, want state-123 (%s)", got, u.Redacted())
	}
}

func providerTokens(t *testing.T, h ProviderHarness) {
	access, tokens := h.connected(t)
	if access.IsZero() || tokens.Refresh.IsZero() || tokens.AccessExpiresIn <= 0 {
		t.Fatalf("Exchange = %+v, want both tokens and a lifetime", tokens)
	}
	again, err := h.Provider.Refresh(providerBG, tokens.Refresh)
	if err != nil {
		t.Fatalf("Refresh: %v", err)
	}
	if again.Access.IsZero() || again.Refresh.IsZero() || again.AccessExpiresIn <= 0 {
		t.Fatalf("Refresh = %+v, want both tokens and a lifetime", again)
	}
	if _, err := h.Provider.Balance(providerBG, again.Access); err != nil {
		t.Errorf("the refreshed access token does not work: %v", err)
	}
}

func providerBadCode(t *testing.T, h ProviderHarness) {
	_, err := h.Provider.Exchange(providerBG, h.BadCode)
	if !errors.Is(err, appshipping.ErrProviderRefused) {
		t.Fatalf("Exchange(bad code) error = %v, want ErrProviderRefused", err)
	}
	var refused *appshipping.RefusedError
	if !errors.As(err, &refused) || len(refused.Reasons) == 0 {
		t.Errorf("the refusal has no reason: %v", err)
	}
}

func providerAccount(t *testing.T, h ProviderHarness) {
	access, _ := h.connected(t)
	acc, err := h.Provider.Account(providerBG, access)
	if err != nil || acc.Name == "" || !strings.Contains(acc.Email, "@") {
		t.Errorf("Account = %+v, %v; want a name and an email", acc, err)
	}
	bal, err := h.Provider.Balance(providerBG, access)
	if err != nil || bal.Cents() != h.BalanceCents || bal.Currency() != shipping.Currency {
		t.Errorf("Balance = %v, %v; want %d BRL", bal, err, h.BalanceCents)
	}
}

func providerCalculate(t *testing.T, h ProviderHarness) {
	access, _ := h.connected(t)
	got, err := h.Provider.Calculate(providerBG, access, calcInput(t))
	if err != nil {
		t.Fatalf("Calculate: %v", err)
	}
	if len(got) == 0 {
		t.Fatal("Calculate returned no option")
	}
	for _, o := range got {
		if o.Source != shipping.SourceMelhorEnvio || o.ID != shipping.MelhorEnvioOptionID(o.Service) || o.Price.Cents() <= 0 ||
			o.Price.Currency() != shipping.Currency || o.CarrierName == "" || o.ServiceName == "" || len(o.Packed) == 0 {
			t.Errorf("option %+v is not a priced Melhor Envio option with its packing", o)
		}
		if o.Service == h.ErroredService && h.ErroredService != "" {
			t.Errorf("the errored service %s was returned", o.Service)
		}
	}
	if h.Expected != nil {
		sameOptions(t, got, h.Expected)
	}
}

// sameOptions fails unless got and want hold the same options by id.
func sameOptions(t *testing.T, got, want []shipping.Option) {
	t.Helper()
	if len(got) != len(want) {
		t.Fatalf("Calculate returned %d options, want %d", len(got), len(want))
	}
	byID := map[shipping.OptionID]shipping.Option{}
	for _, o := range got {
		byID[o.ID] = o
	}
	for _, w := range want {
		g, ok := byID[w.ID]
		if !ok {
			t.Errorf("option %s is missing", w.ID)
			continue
		}
		if g.Service != w.Service || g.Carrier != w.Carrier || g.CarrierName != w.CarrierName || g.ServiceName != w.ServiceName ||
			g.Price != w.Price || g.Days != w.Days {
			t.Errorf("option %s = %+v, want %+v", w.ID, g, w)
		}
		if len(w.Packed) > 0 && !samePacking(g.Packed, w.Packed) {
			t.Errorf("option %s packed %+v, want %+v", w.ID, g.Packed, w.Packed)
		}
	}
}

func samePacking(a, b []shipping.Volume) bool {
	return slices.EqualFunc(a, b, func(x, y shipping.Volume) bool {
		return x.Package == y.Package && slices.Equal(x.Products, y.Products)
	})
}

func providerCalculateOne(t *testing.T, h ProviderHarness) {
	access, _ := h.connected(t)
	all, err := h.Provider.Calculate(providerBG, access, calcInput(t))
	if err != nil || len(all) == 0 {
		t.Fatalf("Calculate: %v, %d options", err, len(all))
	}
	in := calcInput(t)
	in.ServiceID = all[0].Service
	one, err := h.Provider.Calculate(providerBG, access, in)
	if err != nil || len(one) != 1 || one[0].Service != all[0].Service {
		t.Errorf("Calculate(service %s) = %+v, %v; want that service only", in.ServiceID, one, err)
	}
}

func providerCart(t *testing.T, h ProviderHarness) {
	access, _ := h.connected(t)
	item := addLabel(t, h, access, "11111111-1111-4111-8111-111111111111")
	found, ok, err := h.Provider.FindInCart(providerBG, access, "11111111-1111-4111-8111-111111111111")
	if err != nil || !ok || found.ID != item.ID {
		t.Fatalf("FindInCart = %+v, %v, %v; want the item %s", found, ok, err, item.ID)
	}
	if _, ok, err := h.Provider.FindInCart(providerBG, access, "no-such-tag"); err != nil || ok {
		t.Errorf("FindInCart(no-such-tag) = %v, %v; want not found", ok, err)
	}
	if err := h.Provider.RemoveFromCart(providerBG, access, item.ID); err != nil {
		t.Fatalf("RemoveFromCart: %v", err)
	}
	if _, ok, err := h.Provider.FindInCart(providerBG, access, "11111111-1111-4111-8111-111111111111"); err != nil || ok {
		t.Errorf("FindInCart after removal = %v, %v; want not found", ok, err)
	}
	if err := h.Provider.RemoveFromCart(providerBG, access, item.ID); !errors.Is(err, appshipping.ErrProviderNotFound) {
		t.Errorf("RemoveFromCart twice error = %v, want ErrProviderNotFound", err)
	}
}

func providerLabel(t *testing.T, h ProviderHarness) {
	access, _ := h.connected(t)
	item := addLabel(t, h, access, "22222222-2222-4222-8222-222222222222")
	before := balanceOf(t, h, access)
	if err := h.Provider.Checkout(providerBG, access, []string{item.ID}); err != nil {
		t.Fatalf("Checkout: %v", err)
	}
	if po := orderOf(t, h, access, item.ID); po.Status != "released" {
		t.Errorf("status after checkout = %q, want released", po.Status)
	}
	if h.BalanceMoves {
		if after := balanceOf(t, h, access); after != before-item.Price.Cents() {
			t.Errorf("balance after checkout = %d, want %d", after, before-item.Price.Cents())
		}
	}
	if _, err := h.Provider.Print(providerBG, access, []string{item.ID}); err == nil {
		t.Error("Print of a label that is not generated succeeded")
	}
	if err := h.Provider.Generate(providerBG, access, []string{item.ID}); err != nil {
		t.Fatalf("Generate: %v", err)
	}
	if po := orderOf(t, h, access, item.ID); po.Status != "generated" {
		t.Errorf("status after generate = %q, want generated", po.Status)
	}
	address, err := h.Provider.Print(providerBG, access, []string{item.ID})
	if u, perr := url.Parse(address); err != nil || perr != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Host == "" {
		t.Errorf("Print = %q, %v; want an http(s) address", address, err)
	}
}

func orderOf(t *testing.T, h ProviderHarness, access appshipping.Secret, id string) appshipping.ProviderOrder {
	t.Helper()
	po, err := h.Provider.OrderStatus(providerBG, access, id)
	if err != nil {
		t.Fatalf("OrderStatus(%s): %v", id, err)
	}
	return po
}

func providerBalance(t *testing.T, h ProviderHarness) {
	access, _ := h.connected(t)
	item := addLabel(t, h, access, "33333333-3333-4333-8333-333333333333")
	h.SetBalance(t, 0)
	err := h.Provider.Checkout(providerBG, access, []string{item.ID})
	if !errors.Is(err, appshipping.ErrInsufficientBalance) {
		t.Fatalf("Checkout with no balance error = %v, want ErrInsufficientBalance", err)
	}
	if _, ok, err := h.Provider.FindInCart(providerBG, access, "33333333-3333-4333-8333-333333333333"); err != nil || !ok {
		t.Errorf("the label left the cart after the refused checkout: %v, %v", ok, err)
	}
	if po := orderOf(t, h, access, item.ID); po.Status != "pending" {
		t.Errorf("status after the refused checkout = %q, want pending", po.Status)
	}
	h.SetBalance(t, h.BalanceCents)
	if err := h.Provider.Checkout(providerBG, access, []string{item.ID}); err != nil {
		t.Errorf("Checkout after adding balance: %v", err)
	}
}

func providerCancel(t *testing.T, h ProviderHarness) {
	access, _ := h.connected(t)
	first := addLabel(t, h, access, "44444444-4444-4444-8444-444444444444")
	paid(t, h, access, first.ID)
	before := balanceOf(t, h, access)
	if err := h.Provider.Cancel(providerBG, access, first.ID, "Cliente desistiu"); err != nil {
		t.Fatalf("Cancel: %v", err)
	}
	if po := orderOf(t, h, access, first.ID); po.Status != "canceled" {
		t.Errorf("status after cancel = %q, want canceled", po.Status)
	}
	if h.BalanceMoves {
		if after := balanceOf(t, h, access); after != before+first.Price.Cents() {
			t.Errorf("balance after cancel = %d, want %d", after, before+first.Price.Cents())
		}
	}
	second := addLabel(t, h, access, "55555555-5555-4555-8555-555555555555")
	paid(t, h, access, second.ID)
	h.Post(t, second.ID, "AA123456789BR")
	if err := h.Provider.Cancel(providerBG, access, second.ID, "tarde demais"); !errors.Is(err, appshipping.ErrProviderRefused) {
		t.Errorf("Cancel of a posted label error = %v, want ErrProviderRefused", err)
	}
}

func providerTrack(t *testing.T, h ProviderHarness) {
	access, _ := h.connected(t)
	item := addLabel(t, h, access, "66666666-6666-4666-8666-666666666666")
	paid(t, h, access, item.ID)
	postedAt := h.Post(t, item.ID, "AA123456789BR")
	got, err := h.Provider.Track(providerBG, access, []string{item.ID, "unknown-label"})
	if err != nil {
		t.Fatalf("Track: %v", err)
	}
	if _, ok := got["unknown-label"]; ok || len(got) != 1 {
		t.Errorf("Track = %+v, want only %s", got, item.ID)
	}
	po := got[item.ID]
	if po.Status != "posted" || po.Tracking != "AA123456789BR" || !po.PostedAt.Equal(postedAt) {
		t.Errorf("tracked label = %+v, want posted at %v with its code", po, postedAt)
	}
	if one := orderOf(t, h, access, item.ID); one.Status != po.Status || one.Tracking != po.Tracking || !one.PostedAt.Equal(po.PostedAt) {
		t.Errorf("OrderStatus = %+v disagrees with Track %+v", one, po)
	}
	deliveredAt := h.Deliver(t, item.ID)
	if one := orderOf(t, h, access, item.ID); one.Status != "delivered" || !one.DeliveredAt.Equal(deliveredAt) {
		t.Errorf("OrderStatus after delivery = %+v, want delivered at %v", one, deliveredAt)
	}
}

func providerNotFound(t *testing.T, h ProviderHarness) {
	access, _ := h.connected(t)
	if _, err := h.Provider.OrderStatus(providerBG, access, "no-such-label"); !errors.Is(err, appshipping.ErrProviderNotFound) ||
		!errors.Is(err, shared.ErrNotFound) {
		t.Errorf("OrderStatus(unknown) error = %v, want ErrProviderNotFound", err)
	}
	if err := h.Provider.Cancel(providerBG, access, "no-such-label", "x"); !errors.Is(err, appshipping.ErrProviderNotFound) {
		t.Errorf("Cancel(unknown) error = %v, want ErrProviderNotFound", err)
	}
}

func providerRevoked(t *testing.T, h ProviderHarness) {
	access, tokens := h.connected(t)
	h.Revoke(t)
	p := h.Provider
	calls := map[string]func() error{
		"Account":   func() error { _, err := p.Account(providerBG, access); return err },
		"Balance":   func() error { _, err := p.Balance(providerBG, access); return err },
		"Calculate": func() error { _, err := p.Calculate(providerBG, access, calcInput(t)); return err },
		"AddToCart": func() error { _, err := p.AddToCart(providerBG, access, cartInput(t, "tag")); return err },
		"Find":      func() error { _, _, err := p.FindInCart(providerBG, access, "tag"); return err },
		"Status":    func() error { _, err := p.OrderStatus(providerBG, access, "x"); return err },
		"Checkout":  func() error { return p.Checkout(providerBG, access, []string{"x"}) },
		"Generate":  func() error { return p.Generate(providerBG, access, []string{"x"}) },
		"Print":     func() error { _, err := p.Print(providerBG, access, []string{"x"}); return err },
		"Track":     func() error { _, err := p.Track(providerBG, access, []string{"x"}); return err },
		"Cancel":    func() error { return p.Cancel(providerBG, access, "x", "x") },
		"Remove":    func() error { return p.RemoveFromCart(providerBG, access, "x") },
	}
	for name, call := range calls {
		err := call()
		if !errors.Is(err, appshipping.ErrProviderUnauthorized) {
			t.Errorf("%s with a revoked token error = %v, want ErrProviderUnauthorized", name, err)
		} else if strings.Contains(err.Error(), access.Reveal()) {
			t.Errorf("%s: the error carries the token", name)
		}
	}
	_, err := p.Refresh(providerBG, tokens.Refresh)
	if !errors.Is(err, appshipping.ErrProviderUnauthorized) && !errors.Is(err, appshipping.ErrProviderRefused) {
		t.Errorf("Refresh of a revoked token error = %v, want unauthorized or refused", err)
	}
}

func providerOutage(t *testing.T, h ProviderHarness) {
	access, tokens := h.connected(t)
	h.Break(t, true)
	_, err := h.Provider.Calculate(providerBG, access, calcInput(t))
	if !errors.Is(err, appshipping.ErrProviderUnavailable) || !errors.Is(err, shared.ErrUnavailable) {
		t.Fatalf("Calculate during an outage error = %v, want ErrProviderUnavailable", err)
	}
	for _, secret := range []string{access.Reveal(), tokens.Refresh.Reveal()} {
		if strings.Contains(err.Error(), secret) {
			t.Error("the error carries a token")
		}
	}
	h.Break(t, false)
	if _, err := h.Provider.Calculate(providerBG, access, calcInput(t)); err != nil {
		t.Errorf("Calculate after the outage: %v", err)
	}
}
