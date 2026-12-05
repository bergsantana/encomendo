package charge_test

import (
	"context"
	"crypto/sha256"
	"errors"
	"testing"
	"time"

	appcharge "github.com/bergsantana/encomendo/backend/internal/app/charge"
	"github.com/bergsantana/encomendo/backend/internal/app/charge/fake"
	appshared "github.com/bergsantana/encomendo/backend/internal/app/shared"
	"github.com/bergsantana/encomendo/backend/internal/app/shared/authz"
	sharedfake "github.com/bergsantana/encomendo/backend/internal/app/shared/fake"
	"github.com/bergsantana/encomendo/backend/internal/domain/charge"
	"github.com/bergsantana/encomendo/backend/internal/domain/order"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// start is the fixed clock: noon in the store's zone (UTC-3).
var start = time.Date(2026, 12, 2, 15, 0, 0, 0, time.UTC)

var storeZone = time.FixedZone("BRT", -3*3600)

const (
	// ownerCPF is a valid CPF (the owner's own), payerCPF the client's.
	ownerCPF = "529.982.247-25"
	payerCPF = "249.715.637-92"
)

// world is the charge service over fakes, with a store and one principal per
// role.
type world struct {
	t        *testing.T
	clock    *sharedfake.Clock
	ids      *sharedfake.IDs
	tenant   shared.TenantID
	ledger   *fake.Ledger
	provider *fake.Provider
	orders   *fake.Orders
	events   *sharedfake.Events
	cache    *sharedfake.Cache
	limiter  *fake.Limiter
	secrets  *sharedfake.Secrets
	tx       *sharedfake.TxManager
	docs     *fake.OrderDocuments
	svc      *appcharge.Service
	// names are the team members the events name.
	names actorNames

	owner, admin, staff, viewer, system shared.Principal
}

func newWorld(t *testing.T) *world {
	t.Helper()
	return newWorldOf(t, appcharge.StoreFacts{Slug: "motopecas", Zone: storeZone, FeeRate: charge.DefaultFeeRate})
}

// newWorldOf is newWorld for a store with facts, such as its own fee rate.
func newWorldOf(t *testing.T, facts appcharge.StoreFacts) *world {
	t.Helper()
	return newWorldWith(t, fake.Store{Value: facts})
}

// newWorldWith is newWorld for a store read through store, such as one
// whose fee rate changes while a payment is being made.
func newWorldWith(t *testing.T, store fake.Store) *world {
	t.Helper()
	clock := sharedfake.NewClock(start)
	ids := sharedfake.NewIDs(clock)
	w := &world{
		t: t, clock: clock, ids: ids, tenant: shared.TenantID(ids.NewID()),
		ledger: fake.NewLedger().WithClock(clock), provider: fake.NewProvider(clock), orders: fake.NewOrders(ids),
		names: actorNames{}, events: sharedfake.NewEvents(), cache: sharedfake.NewCache(clock), limiter: fake.NewLimiter(2), secrets: sharedfake.NewSecrets(), tx: sharedfake.NewTxManager(),
		docs: fake.NewOrderDocuments(),
	}
	rates, err := charge.NewRates([]charge.RateBand{{UpTo: 1, BasisPoints: 299}, {UpTo: 6, BasisPoints: 349}, {UpTo: 12, BasisPoints: 399}}, 49)
	if err != nil {
		t.Fatal(err)
	}
	anticipation, err := charge.NewAnticipationTable(200, 249)
	if err != nil {
		t.Fatal(err)
	}
	w.svc, err = appcharge.NewService(appcharge.Deps{
		Provider: w.provider, Vault: fake.Vault{}, Accounts: w.ledger.Accounts(), Charges: w.ledger.Charges(),
		StoreCharges: w.ledger.StoreCharges(), Reports: w.ledger.Reports(), Orders: w.orders,
		Store:  store,
		Actors: w.names, Secrets: w.secrets, Idempotency: sharedfake.NewIdempotency(clock), Tx: w.tx, Clock: clock, IDs: ids,
		Events: w.events, Cache: w.cache, Limiter: w.limiter, FallbackRates: rates, FallbackAnticipation: anticipation, WebhookBaseURL: "https://api.encomendo.test",
		OrderDocuments: w.docs,
		StoreOrigin:    func(slug string) string { return "https://" + slug + ".encomendo.test" }, FeeWalletID: "wallet-encomendo",
	})
	if err != nil {
		t.Fatal(err)
	}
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
	w.names[p.UserID()] = "Ana " + string(role)
	return p
}

// actorNames is appcharge.Actors over a map.
type actorNames map[shared.UserID]string

func (a actorNames) Names(_ context.Context, _ shared.TenantID, ids []shared.UserID) (map[shared.UserID]string, error) {
	out := map[shared.UserID]string{}
	for _, id := range ids {
		if n, ok := a[id]; ok {
			out[id] = n
		}
	}
	return out, nil
}

// as returns a context for the principal, with the scope it brings.
func (w *world) as(p shared.Principal) context.Context {
	return authz.WithPrincipal(context.Background(), p)
}

// page returns a store page context.
func (w *world) page() context.Context {
	return appshared.WithScope(context.Background(), appshared.Scope{TenantID: w.tenant, Store: true})
}

// openInput is a valid account form.
func openInput() appcharge.OpenAccountInput {
	return appcharge.OpenAccountInput{
		Terms: appcharge.TermsVersion, Name: "Moto Peças Ltda", Email: "dono@motopecas.example", CPFCNPJ: appcharge.NewSecret(ownerCPF),
		BirthDate: time.Date(1985, 3, 4, 0, 0, 0, 0, time.UTC), Phone: "9232345678", MobilePhone: "92981234567", IncomeCents: 500000,
		Street: "Rua das Flores", Number: "123", District: "Centro", PostalCode: "69000-000",
	}
}

// approvedAccount opens the store's account as the owner and approves it.
func (w *world) approvedAccount() {
	w.t.Helper()
	if _, err := w.svc.OpenAccount(w.as(w.owner), openInput()); err != nil {
		w.t.Fatalf("open account: %v", err)
	}
	v, err := w.svc.RefreshAccount(w.as(w.owner))
	if err != nil || !v.Approved {
		w.t.Fatalf("refresh account: approved %v, %v", v.Approved, err)
	}
}

// storeOrder is an order the store page knows by token and the order side
// knows by id.
type storeOrder struct {
	ID    shared.OrderID
	Token shared.Secret
}

// newOrder makes an order of total cents with deposit owed (0 for none),
// nothing paid, known to the store page by a token.
func (w *world) newOrder(total, deposit int64) storeOrder {
	w.t.Helper()
	id := shared.OrderID(w.ids.NewID())
	oid := w.ids.NewID()
	token := shared.Secret(sha256.Sum256(oid[:]))
	w.orders.SetDue(appcharge.OrderDue{
		Order: id, Number: "P-0231", CustomerName: "Maria Souza", Currency: "BRL", DepositOwed: brl(deposit), BalanceDue: brl(total), Total: brl(total), AwaitingDeposit: deposit > 0,
	})
	w.ledger.AddOrder(w.tenant, id, token, total)
	return storeOrder{ID: id, Token: token}
}

func brl(cents int64) shared.Money {
	m, err := shared.NewMoney(cents, "BRL")
	if err != nil {
		panic(err)
	}
	return m
}

func payer() appcharge.Payer {
	return appcharge.Payer{Name: "Maria Souza", CPFCNPJ: appcharge.NewSecret(payerCPF), Email: "maria@example.com"}
}

func (w *world) pix(o storeOrder) appcharge.PixInput {
	return appcharge.PixInput{Token: o.Token, Payer: payer()}
}

// key returns an idempotency key.
func key(s string) appshared.IdempotencyKey {
	return appshared.IdempotencyKey{Key: s, RequestHash: [32]byte{1}}
}

func (w *world) eventNames() []string { return w.events.Names() }

func errIs(t *testing.T, err, want error) {
	t.Helper()
	if !errors.Is(err, want) {
		t.Fatalf("error = %v, want one matching %v", err, want)
	}
}

// staffCharge makes a staff Cobrança of kind for the order.
func (w *world) staffCharge(o storeOrder, kind order.PaymentKind, k string) appcharge.OrderCharge {
	w.t.Helper()
	v, err := w.svc.CreateCharge(w.as(w.staff), appcharge.CreateChargeInput{Order: o.ID, Kind: kind, Key: key(k)})
	if err != nil {
		w.t.Fatalf("create charge: %v", err)
	}
	return v
}

// approve moves the store's open account to approved.
func (w *world) approve() {
	w.t.Helper()
	w.provider.SetStatus(appcharge.AccountStatus{State: appcharge.AccountApproved})
	if v, err := w.svc.RefreshAccount(w.as(w.owner)); err != nil || !v.Approved {
		w.t.Fatalf("approve: %+v, %v", v, err)
	}
}

// account reads the stored account and its secrets.
func (w *world) account() (*charge.Account, appcharge.AccountSecrets) {
	w.t.Helper()
	var (
		acc *charge.Account
		sec appcharge.AccountSecrets
	)
	err := w.tx.WithinTx(w.as(w.owner), func(ctx context.Context) error {
		var err error
		acc, sec, err = w.ledger.Accounts().ByTenant(ctx, w.tenant)
		return err
	})
	if err != nil {
		w.t.Fatal(err)
	}
	return acc, sec
}

// charges reads the order's stored charges, newest first.
func (w *world) charges(o storeOrder) []*charge.Charge {
	w.t.Helper()
	var list []*charge.Charge
	err := w.tx.WithinTx(w.as(w.owner), func(ctx context.Context) error {
		var err error
		list, err = w.ledger.Charges().ByOrder(ctx, w.tenant, o.ID)
		return err
	})
	if err != nil {
		w.t.Fatal(err)
	}
	return list
}

// firstPayment returns the provider payment id of the order's newest attempt.
func (w *world) firstPayment(o storeOrder) string {
	w.t.Helper()
	list := w.charges(o)
	if len(list) == 0 || len(list[0].Attempts()) == 0 {
		w.t.Fatal("the order has no attempt")
	}
	atts := list[0].Attempts()
	return atts[len(atts)-1].Provider().Payment
}

// appKey is an idempotency key with request hash byte b.
func appKey(k string, b byte) appshared.IdempotencyKey {
	return appshared.IdempotencyKey{Key: k, RequestHash: [32]byte{b}}
}

func errKeyReused() error { return appshared.ErrIdempotencyKeyReused }

// fieldMessage returns the first field message of a ValidationError in err.
func fieldMessage(err error) string {
	var ve *shared.ValidationError
	if errors.As(err, &ve) && len(ve.Fields) > 0 {
		return ve.Fields[0].Message
	}
	return ""
}

// accountKey returns the store's plain Asaas key, as the use cases open it.
func (w *world) accountKey() appcharge.Secret {
	w.t.Helper()
	acc, sec := w.account()
	plain, err := fake.Vault{}.Open(sec.KeyCiphertext, sec.KeyID, appcharge.AccountBind(w.tenant, acc.ID()))
	if err != nil {
		w.t.Fatal(err)
	}
	return appcharge.NewSecret(string(plain))
}
