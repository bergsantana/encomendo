package charge

import (
	"context"
	"errors"
	"fmt"
	"time"

	appshared "github.com/bergsantana/encomendo/backend/internal/app/shared"
	"github.com/bergsantana/encomendo/backend/internal/domain/charge"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// TermsVersion is the version of the payment terms an owner accepts: 2 is
// docs/legal/termos-pagamento-asaas.md, "Versão: 2026-12-05", whose 3.1 and
// 3.5 name the rate of the store's plan (ADR 0049 C18). A new version of the
// text raises it, and every owner is asked to accept again (the user's
// answer 19). Asking never blocks: an account that accepted an older
// version keeps receiving, and its view says NeedsTerms, which Pagamento
// shows as a prompt (C18: no plan rate exceeds version 1's 1%).
const TermsVersion = 2 // TermsLabel(2) is "2026-12-05"

// termsLabels names each version of the terms by its date, as the document
// and the database write it (payment_accounts.terms_version). Every label
// ever accepted stays here, so an account that accepted it still reads.
var termsLabels = map[int]string{1: "2026-12-02", 2: "2026-12-05"}

// TermsLabel returns the text a repository stores for a terms version, such
// as "2026-12-02", and false for a version this build does not know.
func TermsLabel(version int) (string, bool) {
	l, ok := termsLabels[version]
	return l, ok
}

// TermsVersionOf is the inverse of TermsLabel.
func TermsVersionOf(label string) (int, bool) {
	for v, l := range termsLabels {
		if l == label {
			return v, true
		}
	}
	return 0, false
}

const (
	// idempotencyTTL is how long a key is remembered (ADR 0030).
	idempotencyTTL = 24 * time.Hour
	// feesTTL is how long a store's own card rates are kept: they change
	// when the store negotiates, which is rare.
	feesTTL = 10 * time.Minute
)

// Deps are the Service's ports. Every one is required but Cache and Limiter.
type Deps struct {
	Provider     Provider
	Vault        KeyVault
	Accounts     Accounts
	Charges      Charges
	StoreCharges StoreCharges
	Reports      Reports
	Orders       OrderPayments
	Store        Store
	Secrets      appshared.SecretGenerator
	Idempotency  appshared.Idempotency
	Tx           appshared.TxManager
	Clock        appshared.Clock
	IDs          appshared.IDGenerator
	Events       appshared.EventPublisher
	// Actors names the people in a Cobrança's events. Nil leaves the names
	// out.
	Actors Actors
	// Cache keeps a store's own card rates for a few minutes, so the store
	// page does not ask Asaas on every view. Nil reads them every time.
	Cache appshared.Cache
	// Limiter bounds the store page's read-backs. Nil allows them all (the
	// HTTP layer still rate-limits the route).
	Limiter CheckLimiter
	// OrderDocuments reads the CPF or CNPJ a store page order keeps, for
	// "Usar o CPF/CNPJ informado no pedido" (ADR 0042). Nil refuses it as
	// if the order had none.
	OrderDocuments OrderDocuments
	// FallbackRates is the configured card rates table (ADR 0039, answer
	// 21), used when Asaas does not give the store's own. The composition
	// converts the platform configuration into it.
	FallbackRates charge.Rates
	// FallbackAnticipation is the configured anticipation rates table
	// (ASAAS_ANTICIPATION_RATES, ADR 0048 choice F), from
	// charge.NewAnticipationTable: it prices anticipation when Asaas reports
	// no rate for the store, or one above 4% ao mês.
	FallbackAnticipation charge.AnticipationRates
	// WebhookBaseURL is the public base of the webhook URLs, with no
	// trailing slash: https://api.encomendo.com.br.
	WebhookBaseURL string
	// StoreOrigin returns the store page's origin for a slug, such as
	// https://motopecas.encomendo.com.br.
	StoreOrigin func(slug string) string
	// FeeWalletID is Encomendo's wallet, the receiver of the Taxa do
	// Encomendo split of every payment (ASAAS_WALLET_ID).
	FeeWalletID string
}

// Actors names store members by id (adapter/inproc over app/tenancy).
type Actors interface {
	Names(ctx context.Context, tenant shared.TenantID, ids []shared.UserID) (map[shared.UserID]string, error)
}

// Service implements the staff and system use cases of online payments. The
// store page's are on Storefront. Build it only when ASAAS_ENABLED is on.
type Service struct{ d Deps }

var _ UseCases = (*Service)(nil)

// UseCases is the driving port of the admin: the Pagamento section and the
// order's Cobranças. Owner use cases (UnlinkAccount among them, ADR 0047)
// need payment:account, creating and cancelling a Cobrança order:write,
// reading order:read and refunding order:override.
type UseCases interface {
	OpenAccount(ctx context.Context, in OpenAccountInput) (AccountView, error)
	Account(ctx context.Context) (AccountView, error)
	Status(ctx context.Context) (StatusView, error)
	RefreshAccount(ctx context.Context) (AccountView, error)
	SetAnticipation(ctx context.Context, on bool) (AccountView, error)
	SetInstallmentCost(ctx context.Context, cost charge.InstallmentCost) (AccountView, error)
	SetAnticipationPayer(ctx context.Context, in AnticipationPayerInput) (AccountView, error)
	AcceptTerms(ctx context.Context, version int) (AccountView, error)
	MonthFees(ctx context.Context, months int) ([]MonthFeeView, error)
	UnlinkAccount(ctx context.Context) error
	CreateCharge(ctx context.Context, in CreateChargeInput) (OrderCharge, error)
	CancelCharge(ctx context.Context, id shared.ChargeID) (OrderCharge, error)
	Charges(ctx context.Context, order shared.OrderID) ([]OrderCharge, error)
	ChargeToSend(ctx context.Context, order shared.OrderID, id shared.ChargeID) (OrderCharge, error)
	Refund(ctx context.Context, in RefundRequest) (OrderCharge, error)
	Attention(ctx context.Context) ([]AttentionView, error)
}

// NewService returns a Service over d, or an error naming the first
// dependency that is missing.
func NewService(d Deps) (*Service, error) {
	for _, dep := range []struct {
		name    string
		missing bool
	}{
		{"Provider", d.Provider == nil}, {"Vault", d.Vault == nil}, {"Accounts", d.Accounts == nil},
		{"Charges", d.Charges == nil}, {"StoreCharges", d.StoreCharges == nil}, {"Reports", d.Reports == nil},
		{"Orders", d.Orders == nil}, {"Store", d.Store == nil}, {"Secrets", d.Secrets == nil},
		{"Idempotency", d.Idempotency == nil}, {"Tx", d.Tx == nil}, {"Clock", d.Clock == nil},
		{"IDs", d.IDs == nil}, {"Events", d.Events == nil}, {"WebhookBaseURL", d.WebhookBaseURL == ""},
		{"StoreOrigin", d.StoreOrigin == nil}, {"FeeWalletID", d.FeeWalletID == ""}, {"FallbackRates", len(d.FallbackRates.Bands()) == 0},
		{"FallbackAnticipation", d.FallbackAnticipation.Source() != charge.AnticipationFromTable},
	} {
		if dep.missing {
			return nil, fmt.Errorf("charge service: %s is required", dep.name)
		}
	}
	return &Service{d: d}, nil
}

// openKey decrypts the account's API key. Call it right before a Provider
// call and let the Secret go: it is never stored, logged or returned.
func (s *Service) openKey(tenant shared.TenantID, a *charge.Account, sec AccountSecrets) (Secret, error) {
	plain, err := s.d.Vault.Open(sec.KeyCiphertext, sec.KeyID, AccountBind(tenant, a.ID()))
	if err != nil {
		return Secret{}, fmt.Errorf("open the account key: %w", err)
	}
	return NewSecret(string(plain)), nil
}

// keyOf reads the store's account and opens its key in a short
// transaction, so the Provider call that follows holds no connection.
func (s *Service) keyOf(ctx context.Context, tenant shared.TenantID) (*charge.Account, Secret, error) {
	var (
		acc *charge.Account
		key Secret
	)
	err := s.d.Tx.WithinTx(ctx, func(ctx context.Context) error {
		a, sec, err := s.d.Accounts.ByTenant(ctx, tenant)
		if err != nil {
			return err
		}
		k, err := s.openKey(tenant, a, sec)
		if err != nil {
			return err
		}
		acc, key = a, k
		return nil
	})
	return acc, key, err
}

// providerError turns an outage into the pt-BR message text and leaves every
// other provider error as it is: a refusal carries the reasons the owner
// reads (RefusedError.Message), and an unauthorized key is handled by the
// caller.
func providerError(doing, text string, err error) error {
	if errors.Is(err, ErrProviderUnavailable) {
		return messageFor(text, fmt.Errorf("%s: %w", doing, err))
	}
	return fmt.Errorf("%s: %w", doing, err)
}

// fees returns the card rates for the store, its own from Asaas when it
// answers, else the configured table, with the account's own fees as Asaas
// gave them (zero Fees with the configured table) and whether they are the
// store's own. It never fails: a provider that cannot say falls back, and
// the owner's screen notes it.
func (s *Service) fees(ctx context.Context, tenant shared.TenantID, key Secret) (charge.Rates, Fees, bool) {
	ck, ckErr := feesKey(tenant)
	if s.d.Cache != nil && ckErr == nil {
		var cached Fees
		if ok, err := s.d.Cache.Get(ctx, ck, &cached); err == nil && ok {
			if r, err := ratesOf(cached); err == nil {
				return r, cached, true
			}
		}
	}
	fees, err := s.d.Provider.AccountFees(ctx, key)
	if err != nil {
		return s.d.FallbackRates, Fees{}, false
	}
	r, err := ratesOf(fees)
	if err != nil {
		return s.d.FallbackRates, Fees{}, false
	}
	if s.d.Cache != nil && ckErr == nil {
		_ = s.d.Cache.Set(ctx, ck, fees, feesTTL) // a cache that is down only costs another read
	}
	return r, fees, true
}

// cardTerms returns the terms the store prices a card with now: its own
// card rates from Asaas, or the configured table, and its anticipation
// rates as Asaas reports them, resolved against the configured table
// (ADR 0048 choice F). Every card price of the store page, its own or a
// staff Cobrança's, comes from here. It never fails, as fees.
func (s *Service) cardTerms(ctx context.Context, tenant shared.TenantID, settings StoreSettings, key Secret) charge.CardTerms {
	rates, fees, _ := s.fees(ctx, tenant, key)
	return settings.cardTerms(rates, s.anticipationRates(fees))
}

// fallbackTerms is cardTerms from the configured tables alone, for when the
// store's key can't be opened.
func (s *Service) fallbackTerms(settings StoreSettings) charge.CardTerms {
	return settings.cardTerms(s.d.FallbackRates, s.d.FallbackAnticipation)
}

// anticipationRates resolves the anticipation rates Asaas reported for the
// store (zero when it gave none) against the configured table.
func (s *Service) anticipationRates(f Fees) charge.AnticipationRates {
	reported := charge.ReportedAnticipation{OneBP: f.AnticipationOneBP, InstallmentBP: f.AnticipationInstallmentBP}
	return charge.ResolveAnticipation(reported, s.d.FallbackAnticipation)
}

// ratesOf builds the domain's Rates from Asaas's three bands.
func ratesOf(f Fees) (charge.Rates, error) {
	return charge.NewRates([]charge.RateBand{
		{UpTo: 1, BasisPoints: f.CardOneBP},
		{UpTo: 6, BasisPoints: f.CardUpToSixBP},
		{UpTo: charge.MaxInstallments, BasisPoints: f.CardUpToTwelveBP},
	}, f.CardFixedCents)
}

func money(cents int64, currency string) shared.Money {
	m, err := shared.NewMoney(cents, currency)
	if err != nil {
		return shared.Money{}
	}
	return m
}
