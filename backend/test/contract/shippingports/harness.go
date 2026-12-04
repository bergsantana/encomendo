// Package shippingports holds the contract suites of app/shipping's
// repositories (SettingsRepo, Connections, Shipments, Events, StoreSource,
// StoreRules, ClientReads and WebhookInbox), run against the in-memory fakes
// in make test and against Postgres in make test-integration (backend/CLAUDE.md,
// Testing). A fake that fails them is a bug. The Provider's suite is
// provider.go, run against the fake and an httptest server.
package shippingports

import (
	"context"
	"errors"
	"testing"
	"time"

	appshared "github.com/bergsantana/encomendo/backend/internal/app/shared"
	appshipping "github.com/bergsantana/encomendo/backend/internal/app/shipping"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
	"github.com/bergsantana/encomendo/backend/internal/domain/shipping"
)

// Store is one store of the suites, with a staff user.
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

// Harness is every shipping repository, with what the suites need to seed
// around them: stores, orders (shipments have a foreign key to their order)
// and client accounts that own an order.
type Harness struct {
	Settings    appshipping.SettingsRepo
	Connections appshipping.Connections
	Shipments   appshipping.Shipments
	Events      appshipping.Events
	StoreSource appshipping.StoreSource
	StoreRules  appshipping.StoreRules
	ClientReads appshipping.ClientReads
	Inbox       appshipping.WebhookInbox
	Tx          appshared.TxManager
	NewID       func() shared.ID
	// Now is the time the suites stamp rows with, and the time the
	// repositories judge expiry by (a connection's access token) at: the
	// fake's clock, or the database's now() for Postgres, so the suites
	// build expiries relative to the real time with Soon and Later.
	Now func() time.Time
	// Expire makes the access token of the store's connection past its
	// expiry as the repositories judge time (the fake's clock moves, the
	// database row's expiry moves back).
	Expire func(t *testing.T, s Store)
	// NewStore returns a new store with a staff user.
	NewStore func(t *testing.T) Store
	// NewOrder returns an order of the store.
	NewOrder func(t *testing.T, tenant shared.TenantID) shared.OrderID
	// LinkClient makes the order a client account's own, and returns the
	// account, so a client area scope may read the order's shipments.
	LinkClient func(t *testing.T, tenant shared.TenantID, order shared.OrderID) shared.ClientAccountID
	// Freights reads an order's frete and posting fee (ADR 0040).
	Freights appshipping.OrderFreights
	// ChooseMelhorEnvio gives the order a Melhor Envio frete of freightCents
	// in BRL with feeCents inside it; a nil fee is one stored before 0031.
	// A new order from NewOrder has no choice and a frete of zero.
	ChooseMelhorEnvio func(t *testing.T, tenant shared.TenantID, order shared.OrderID, freightCents int64, feeCents *int64)
}

type reposCase struct {
	name string
	run  func(*testing.T, Harness)
}

// Run runs every case of the shipping repositories' contract; fresh makes a
// new harness for each.
func Run(t *testing.T, fresh func(t *testing.T) Harness) {
	t.Helper()
	var all []reposCase
	for _, group := range [][]reposCase{SettingsCases, ConnectionCases, ShipmentCases, EventCases, FreightCases} {
		all = append(all, group...)
	}
	for _, c := range all {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			c.run(t, fresh(t))
		})
	}
}

// in runs fn in a transaction with the scope.
func (h Harness) in(s appshared.Scope, fn func(ctx context.Context) error) error {
	return h.Tx.WithinTx(appshared.WithScope(context.Background(), s), fn)
}

// must runs fn and fails the test on its error.
func (h Harness) must(t *testing.T, s appshared.Scope, fn func(ctx context.Context) error) {
	t.Helper()
	if err := h.in(s, fn); err != nil {
		t.Fatal(err)
	}
}

func brl(t *testing.T, cents int64) shared.Money {
	t.Helper()
	m, err := shared.NewMoney(cents, "BRL")
	if err != nil {
		t.Fatal(err)
	}
	return m
}

func isConflict(err error) bool { return errors.Is(err, shared.ErrConflict) }
func isNotFound(err error) bool { return errors.Is(err, shared.ErrNotFound) }

// sealed returns a token as stored: a ciphertext unique to the call.
func (h Harness) sealed(tag string) shipping.Sealed {
	return shipping.Sealed{Ciphertext: []byte("sealed-" + tag + "-" + h.NewID().String()), KeyID: "k1"}
}

// expire makes the store's access token expired.
func (h Harness) expire(t *testing.T, s Store) {
	t.Helper()
	h.Expire(t, s)
}

// connect stores a connected link of the store whose access token lasts for
// accessLife and whose refresh token for 45 days from now.
func (h Harness) connect(t *testing.T, s Store, accessLife time.Duration) *shipping.Connection {
	t.Helper()
	now := h.Now()
	c, err := shipping.Connect(shipping.ConnectSpec{
		Tenant: s.Tenant, Access: h.sealed("access"), Refresh: h.sealed("refresh"),
		AccessExpires: now.Add(accessLife), RefreshExpires: now.Add(shipping.RefreshTokenLife),
		AccountName: "Loja Teste", AccountEmail: "loja@exemplo.com.br", By: s.User, Now: now,
	})
	if err != nil {
		t.Fatal(err)
	}
	h.must(t, s.Staff(), func(ctx context.Context) error { return h.Connections.Save(ctx, c) })
	return c
}

// originInput is a valid sender.
func originInput() shipping.OriginInput {
	return shipping.OriginInput{
		Name: "Moto Peças Ltda", Document: "529.982.247-25", Phone: "11987654321", Email: "loja@exemplo.com.br",
		PostalCode: "04538-132", Street: "Av. Brigadeiro Faria Lima", Number: "1000", Complement: "sala 2",
		District: "Itaim Bibi", City: "São Paulo", State: "SP",
	}
}

func ptr[T any](v T) *T { return &v }

// pkg is a valid package.
func pkg(t *testing.T) shipping.Package {
	t.Helper()
	p, err := shipping.RestorePackage(800, 10, 20, 30)
	if err != nil {
		t.Fatal(err)
	}
	return p
}

// labelOption is a Correios option of one volume.
func labelOption(t *testing.T) shipping.Option {
	t.Helper()
	return shipping.Option{
		ID: shipping.MelhorEnvioOptionID("1"), Source: shipping.SourceMelhorEnvio, Service: "1",
		Carrier: shipping.CarrierCorreios, CarrierName: "Correios", ServiceName: "PAC", Price: brl(t, 3000), Days: 6,
		Packed: []shipping.Volume{{Package: pkg(t), Products: []shipping.VolumeProduct{{Ref: "item:1", Quantity: 1}}}},
	}
}

// newLabel stores a draft label of the order, volume v.
func (h Harness) newLabel(t *testing.T, s Store, order shared.OrderID, volume int) *shipping.Shipment {
	t.Helper()
	opt := labelOption(t)
	sh, err := shipping.NewLabel(s.Tenant, shared.ShipmentID(h.NewID()), order, opt,
		shipping.LabelPlan{Volume: volume, Volumes: opt.Packed}, s.User, h.Now())
	if err != nil {
		t.Fatal(err)
	}
	h.must(t, s.Staff(), func(ctx context.Context) error { return h.Shipments.Insert(ctx, sh) })
	return sh
}

// advance moves the stored label to the state, through the domain's steps,
// with a Melhor Envio order id unique to the call.
func (h Harness) advance(t *testing.T, s Store, id shared.ShipmentID, to shipping.ShipmentState) string {
	t.Helper()
	providerID := "ME-" + h.NewID().String()
	steps := map[shipping.ShipmentState]int{shipping.StateDraft: 0, shipping.StateCart: 1, shipping.StatePaid: 2, shipping.StateGenerated: 3}
	for n := 1; n <= steps[to]; n++ {
		h.must(t, s.Staff(), func(ctx context.Context) error {
			sh, err := h.Shipments.ByID(ctx, id)
			if err != nil {
				return err
			}
			switch n {
			case 1:
				err = sh.InCart(providerID, "ORD-1", brl(t, 1500))
			case 2:
				err = sh.Paid()
			case 3:
				err = sh.Generated()
			}
			if err != nil {
				return err
			}
			return h.Shipments.Update(ctx, sh)
		})
	}
	return providerID
}

// byID reads the shipment in the store's staff scope.
func (h Harness) byID(t *testing.T, s Store, id shared.ShipmentID) *shipping.Shipment {
	t.Helper()
	var sh *shipping.Shipment
	h.must(t, s.Staff(), func(ctx context.Context) error {
		var err error
		sh, err = h.Shipments.ByID(ctx, id)
		return err
	})
	return sh
}

// webhookEvent builds an event for the label.
func webhookEvent(t *testing.T, providerID string, kind shipping.EventKind, at time.Time, code string) shipping.WebhookEvent {
	t.Helper()
	e, err := shipping.NewTrackingEvent(kind, at, shipping.SourceWebhook, code)
	if err != nil {
		t.Fatal(err)
	}
	return shipping.WebhookEvent{ProviderOrderID: providerID, Event: e}
}

// scopeOfClient is the client area scope of an account.
func scopeOfClient(account shared.ClientAccountID) appshared.Scope {
	return appshared.Scope{ClientAccountID: account}
}
