package tenancy

import (
	"context"

	appshared "github.com/bergsantana/encomendo/backend/internal/app/shared"
	"github.com/bergsantana/encomendo/backend/internal/app/shared/authz"
	"github.com/bergsantana/encomendo/backend/internal/domain/tenancy"
)

// StoreDefaultsView is the part of a store's settings the catalog builds on:
// the currency of its prices, the default assembly days and safety margin of
// its kits, and which sourcing modes are on. The store page may compute
// with these values (a kit's total days), but never shows the safety margin
// on its own: it is the store's buffer. Orders build on the rest: the
// deposit percent, the time zone that decides "today", the store's name,
// address and WhatsApp number for the wa.me messages, the status workflow
// new orders take, and whether purchases may start before the deposit.
type StoreDefaultsView struct {
	Currency          string
	AssemblyDays      int
	SafetyMarginDays  int
	StockEnabled      bool
	ProductionEnabled bool
	// PurchaseBeforeDeposit is "Liberar compras antes do sinal" (ADR 0031).
	PurchaseBeforeDeposit bool
	// AsksDeposit is "Pedir sinal" (ADR 0039 section 9): off, no new order
	// asks for a sinal, whatever DepositPercent says.
	AsksDeposit    bool
	DepositPercent int
	// WeeklyCapacity is "Capacidade por semana", in units; 0 for no limit.
	WeeklyCapacity int
	TimeZone       tenancy.TimeZone
	Slug           string
	StoreName      string
	WhatsAppPhone  string
	Workflow       tenancy.WorkflowRef
	// PaysAtCheckout is "Pagar ao fazer o pedido" as stored (ADR 0046): nil
	// when the store never chose. The order context reads it with whether
	// the account is approved.
	PaysAtCheckout *bool
	// FeeBasisPoints is the store's Taxa do Encomendo (100 is 1%), set only
	// by the platform (ADR 0048 choice E). The charge context prices
	// online payments with it; it is never shown on the store page.
	FeeBasisPoints int
}

// StoreDefaults returns the defaults of the store in the request's scope. It
// needs only a tenant in the scope, not a principal, because the store page
// (a tenant and no user) prices kits with these days too; it is not on
// UseCases, and adapter/inproc wraps it for the catalog. It returns
// authz.ErrTenantRequired when the scope has no tenant, such as a client
// area request, without starting a transaction. Every store has settings, so
// a missing row is a bug (500).
func (s *Service) StoreDefaults(ctx context.Context) (StoreDefaultsView, error) {
	return storeDefaults(ctx, s.tenants, s.tx)
}

// Defaults answers StoreDefaults alone, over the stores repository: what
// cmd/worker builds instead of the whole Service, which needs the mailer
// and the identity directory it never uses (ADR 0032).
type Defaults struct {
	tenants Tenants
	tx      appshared.TxManager
}

// NewDefaults returns the store defaults reader over tenants and tx.
func NewDefaults(tenants Tenants, tx appshared.TxManager) *Defaults {
	return &Defaults{tenants: tenants, tx: tx}
}

// StoreDefaults works as Service.StoreDefaults.
func (d *Defaults) StoreDefaults(ctx context.Context) (StoreDefaultsView, error) {
	return storeDefaults(ctx, d.tenants, d.tx)
}

func storeDefaults(ctx context.Context, tenants Tenants, tx appshared.TxManager) (StoreDefaultsView, error) {
	tenant := appshared.ScopeFrom(ctx).TenantID
	if tenant.IsZero() {
		return StoreDefaultsView{}, authz.ErrTenantRequired
	}
	var st *tenancy.Settings
	var store *tenancy.Tenant
	err := tx.WithinTx(ctx, func(ctx context.Context) error {
		read, err := tenants.SettingsOf(ctx, tenant)
		if err != nil {
			return mustExist("read store defaults", err)
		}
		t, err := tenants.TenantByID(ctx, tenant)
		if err != nil {
			return mustExist("read store", err)
		}
		st, store = read, t
		return nil
	})
	if err != nil {
		return StoreDefaultsView{}, err
	}
	e := st.Editable()
	return StoreDefaultsView{
		Currency: st.Currency(), AssemblyDays: e.AssemblyDays, SafetyMarginDays: e.SafetyMarginDays,
		StockEnabled: e.StockEnabled, ProductionEnabled: e.ProductionEnabled, PurchaseBeforeDeposit: e.PurchaseBeforeDeposit,
		AsksDeposit: e.AsksDeposit, DepositPercent: e.DepositPercent, WeeklyCapacity: e.WeeklyCapacity, TimeZone: e.TimeZone, Slug: store.Slug().String(), StoreName: store.Name().String(),
		WhatsAppPhone: e.WhatsAppPhone, Workflow: st.Workflow(), PaysAtCheckout: e.PaysAtCheckout, FeeBasisPoints: store.FeeBasisPoints(),
	}, nil
}
