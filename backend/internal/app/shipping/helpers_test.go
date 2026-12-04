package shipping_test

import (
	"context"
	"errors"
	"testing"
	"time"

	appshared "github.com/bergsantana/encomendo/backend/internal/app/shared"
	"github.com/bergsantana/encomendo/backend/internal/app/shared/authz"
	sharedfake "github.com/bergsantana/encomendo/backend/internal/app/shared/fake"
	appshipping "github.com/bergsantana/encomendo/backend/internal/app/shipping"
	"github.com/bergsantana/encomendo/backend/internal/app/shipping/fake"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
	"github.com/bergsantana/encomendo/backend/internal/domain/shipping"
)

// start is the fixed clock.
var start = time.Date(2026, 12, 3, 15, 0, 0, 0, time.UTC)

// world is the shipping service over fakes, with a store and one principal
// per role.
type world struct {
	t        *testing.T
	clock    *sharedfake.Clock
	ids      *sharedfake.IDs
	tenant   shared.TenantID
	store    *fake.Store
	provider *fake.Provider
	oauth    *fake.OAuthStates
	budget   *fake.Budget
	access   *fake.Access
	cache    *sharedfake.Cache
	events   *sharedfake.Events
	secrets  *sharedfake.Secrets
	tx       *sharedfake.TxManager
	svc      *appshipping.Service
	deps     appshipping.Deps

	owner, admin, staff, viewer, system shared.Principal
}

func newWorld(t *testing.T) *world {
	t.Helper()
	return newWorldWith(t, func(*appshipping.Deps) {})
}

// newWorldWith builds the world and lets edit change the service's
// dependencies before it is made.
func newWorldWith(t *testing.T, edit func(*appshipping.Deps)) *world {
	t.Helper()
	clock := sharedfake.NewClock(start)
	ids := sharedfake.NewIDs(clock)
	w := &world{
		t: t, clock: clock, ids: ids, tenant: shared.TenantID(ids.NewID()),
		store: fake.NewStore(clock, ids), provider: fake.NewProvider(clock), oauth: fake.NewOAuthStates(clock),
		budget: fake.NewBudget(100), access: fake.NewAccess(), cache: sharedfake.NewCache(clock),
		events: sharedfake.NewEvents(), secrets: sharedfake.NewSecrets(), tx: sharedfake.NewTxManager(),
	}
	w.deps = appshipping.Deps{
		Provider: w.provider, Vault: fake.Vault{}, Settings: w.store.Settings(), Connections: w.store.Connections(),
		Shipments: w.store.Shipments(), Events: w.store.Events(), StoreSource: w.store.StoreSource(),
		StoreRules: w.store.StoreRules(), ClientReads: w.store.ClientReads(), Freights: w.store.Freights(), OAuth: w.oauth, Budget: w.budget,
		Access: w.access, Secrets: w.secrets, Tx: w.tx, Clock: clock, IDs: ids, Publisher: w.events, Cache: w.cache,
		QuoteTimeout: 30 * time.Millisecond,
	}
	t.Cleanup(func() {
		if got := w.provider.CallsInTx(); len(got) > 0 {
			t.Errorf("Melhor Envio was called inside a database transaction: %v", got)
		}
	})
	edit(&w.deps)
	svc, err := appshipping.NewService(w.deps)
	if err != nil {
		t.Fatal(err)
	}
	w.svc = svc
	w.owner = w.principal(shared.RoleOwner)
	w.admin = w.principal(shared.RoleAdmin)
	w.staff = w.principal(shared.RoleStaff)
	w.viewer = w.principal(shared.RoleViewer)
	w.system, err = shared.NewSystemPrincipal(w.tenant)
	if err != nil {
		t.Fatal(err)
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

// as returns a context for the principal, with the scope it brings.
func (w *world) as(p shared.Principal) context.Context {
	return authz.WithPrincipal(context.Background(), p)
}

// page returns a store page context.
func (w *world) page() context.Context {
	return appshared.WithScope(context.Background(), appshared.Scope{TenantID: w.tenant, Store: true})
}

func brl(cents int64) shared.Money {
	m, err := shared.NewMoney(cents, "BRL")
	if err != nil {
		panic(err)
	}
	return m
}

func ptr[T any](v T) *T { return &v }

func mustPackage(t *testing.T) *shipping.Package {
	t.Helper()
	p, err := shipping.ParsePackage(shipping.PackageInput{WeightGrams: ptr(800), HeightCm: ptr(10), WidthCm: ptr(20), LengthCm: ptr(30)}, "package")
	if err != nil || p == nil {
		t.Fatalf("ParsePackage = %v, %v", p, err)
	}
	return p
}

// cartOf is a cart of one parcel with a package, worth R$ 200,00.
func (w *world) cartOf() shipping.Cart {
	return shipping.Cart{
		Parcels: []shipping.Parcel{{Ref: "item:00000000-0000-7000-8000-000000000001", Name: "Painel", Package: mustPackage(w.t), Quantity: 2, Value: brl(20000)}},
		Value:   brl(20000),
	}
}

const cep = "01310-100"

// originInput is a valid sender, with the CEP the quotes start from.
func originInput() *shipping.OriginInput {
	return &shipping.OriginInput{
		Name: "Moto Peças Ltda", Document: "529.982.247-25", Phone: "11987654321", Email: "loja@exemplo.com.br",
		PostalCode: "04538-132", Street: "Av. Brigadeiro Faria Lima", Number: "1000", District: "Itaim Bibi", City: "São Paulo", State: "SP",
	}
}

// setup saves the sender and a one-rule table, and connects Melhor Envio, so a
// quote or a label can go through. It returns the rule's option id.
func (w *world) setup() shipping.OptionID {
	w.t.Helper()
	ctx := w.as(w.owner)
	v, err := w.svc.SaveSettings(ctx, appshipping.SaveSettingsInput{Origin: originInput(), DeclareValue: true, Version: 1})
	if err != nil {
		w.t.Fatalf("SaveSettings: %v", err)
	}
	v, err = w.svc.SaveRules(ctx, appshipping.SaveRulesInput{Version: v.Version, Rules: []shipping.RuleInput{
		{Label: "Entrega local", Region: shipping.RegionAll, PriceCents: 2500, Days: 4},
	}})
	if err != nil {
		w.t.Fatalf("SaveRules: %v", err)
	}
	w.connect()
	w.provider.SetOptions(w.pac(), w.sedex())
	return shipping.RuleOptionID(v.Rules[0].ID())
}

// connect links an account through the real OAuth flow.
func (w *world) connect() {
	w.t.Helper()
	w.access.Set(w.tenant, w.owner.UserID(), appshipping.Access{Role: shared.RoleOwner, StoreActive: true, UserActive: true, Member: true})
	start, err := w.svc.StartConnect(w.as(w.owner))
	if err != nil {
		w.t.Fatalf("StartConnect: %v", err)
	}
	out, err := w.svc.CompleteConnect(context.Background(), appshipping.CallbackInput{
		State: stateOf(start.AuthorizeURL), Code: "code-1", Binding: start.Binding,
	})
	if err != nil || out != appshipping.OutcomeConnected {
		w.t.Fatalf("CompleteConnect = %v, %v", out, err)
	}
}

// stateOf reads the state out of the fake's authorize address.
func stateOf(url string) string {
	const marker = "state="
	for i := 0; i+len(marker) <= len(url); i++ {
		if url[i:i+len(marker)] == marker {
			return url[i+len(marker):]
		}
	}
	return ""
}

// pac is a Correios option that packs the test cart into two volumes.
func (w *world) pac() shipping.Option {
	return w.meOption("1", "PAC", shipping.CarrierCorreios, "Correios", 3000, 6, 2)
}

// sedex is a faster, dearer Correios option in one volume.
func (w *world) sedex() shipping.Option {
	return w.meOption("2", "SEDEX", shipping.CarrierCorreios, "Correios", 5500, 2, 1)
}

// meOption makes a Melhor Envio option packing the test parcel into volumes
// boxes, one unit of it in all but the last.
func (w *world) meOption(service, name string, carrier shipping.Carrier, company string, cents int64, days, volumes int) shipping.Option {
	ref := w.cartOf().Parcels[0].Ref
	pkg := *mustPackage(w.t)
	var packed []shipping.Volume
	left := 2
	for i := range volumes {
		n := 1
		if i == volumes-1 {
			n = left
		}
		left -= n
		packed = append(packed, shipping.Volume{Package: pkg, Products: []shipping.VolumeProduct{{Ref: ref, Quantity: n}}})
	}
	return shipping.Option{
		ID: shipping.MelhorEnvioOptionID(service), Source: shipping.SourceMelhorEnvio, Service: service,
		Carrier: carrier, CarrierName: company, ServiceName: name, Price: brl(cents), Days: days, Packed: packed,
	}
}

// labelRequest is a purchase of the PAC option for the test cart.
func (w *world) labelRequest(opt shipping.Option) shipping.LabelRequest {
	c, err := shipping.NewChoice(opt, "01310100", start, "00000000000000000000000000000000000000000000000000000000000000ab")
	if err != nil {
		w.t.Fatal(err)
	}
	return shipping.LabelRequest{
		Order: shared.OrderID(w.ids.NewID()), OrderNumber: "P-0231", Choice: c,
		Recipient: shipping.Recipient{
			Name: "Ana Souza", Phone: "11999990000", Email: "ana@exemplo.com.br",
			Address: shipping.Address{PostalCode: "01310100", Street: "Av. Paulista", Number: "1578", District: "Bela Vista", City: "São Paulo", State: "SP"},
		},
		Parcels: w.cartOf().Parcels, Value: brl(20000), By: w.admin.UserID(),
	}
}

// inTx runs fn in a fake transaction in the store's staff scope, for tests
// that seed the repositories directly.
func (w *world) inTx(p shared.Principal, fn func(ctx context.Context) error) error {
	return w.tx.WithinTx(w.as(p), fn)
}

func isErr(t *testing.T, err, target error) {
	t.Helper()
	if !errors.Is(err, target) {
		t.Errorf("error = %v, want one matching %v", err, target)
	}
}

// assertField fails unless err is a ValidationError that has message on field.
func assertField(t *testing.T, err error, field, message string) {
	t.Helper()
	var ve *shared.ValidationError
	if !errors.As(err, &ve) {
		t.Fatalf("error = %v, want a *shared.ValidationError", err)
	}
	for _, f := range ve.Fields {
		if f.Field == field {
			if f.Message != message {
				t.Errorf("field %q = %q, want %q", field, f.Message, message)
			}
			return
		}
	}
	t.Errorf("no error on field %q: %v", field, ve.Fields)
}

func isMatch(err, target error) bool { return errors.Is(err, target) }
