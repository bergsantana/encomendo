package charge

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/bergsantana/encomendo/backend/internal/app/shared/authz"
	"github.com/bergsantana/encomendo/backend/internal/domain/charge"
	"github.com/bergsantana/encomendo/backend/internal/domain/identity"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// keyRejectedReason is what the owner reads when Asaas stopped accepting the
// account's key (unused for 3 months, or revoked): the account can no longer
// charge, and only support can fix it (ADR 0039 section 1).
const keyRejectedReason = "O Asaas deixou de aceitar a chave de acesso da conta."

// webhookPath is the route Asaas posts to; the opaque reference follows.
const webhookPath = "/api/v1/webhooks/asaas/"

// OpenAccount opens the store's Asaas account (ADR 0039 section 1), for the
// owner. The owner accepts the terms (TermsVersion); Asaas creates the
// subaccount, registers the webhook URL with a token made for this store
// and sets the site to the store page's address; the key Asaas returns once
// is sealed with the KeyVault and stored in the same call, and only the
// SHA-256 of the token is kept. It returns a ValidationError for what the
// form got wrong, ErrAccountExists, a *RefusedError with Asaas's reasons
// (shown as "O Asaas recusou estes dados: …"), and an error carrying
// MsgAsaasUnavailable when Asaas can't be reached.
//
// If the store fails after Asaas answered, the key is lost, since Asaas
// shows it only once: the owner asks support. The window is one insert.
func (s *Service) OpenAccount(ctx context.Context, in OpenAccountInput) (AccountView, error) {
	by, err := authz.Require(ctx, identity.PermPaymentAccount)
	if err != nil {
		return AccountView{}, err
	}
	now := s.d.Clock.Now()
	if err := validateOpen(in, now); err != nil {
		return AccountView{}, err
	}
	tenant := by.TenantID()
	facts, err := s.freshStore(ctx, tenant)
	if err != nil {
		return AccountView{}, err
	}
	ref, token, err := s.newWebhook(ctx)
	if err != nil {
		return AccountView{}, err
	}
	created, err := s.d.Provider.CreateAccount(ctx, accountInput(in, s.d.StoreOrigin(facts.Slug), s.d.WebhookBaseURL+webhookPath+ref, token))
	if err != nil {
		return AccountView{}, providerError("create the account at the provider", MsgAsaasUnavailable, err)
	}
	var out *charge.Account
	err = s.d.Tx.WithinTx(ctx, func(ctx context.Context) error {
		a, err := charge.OpenAccount(charge.OpenAccountSpec{
			Tenant: tenant, ID: shared.PaymentAccountID(s.d.IDs.NewID()), ProviderAccount: created.ProviderAccountID,
			Wallet: created.WalletID, Terms: charge.TermsAcceptance{Version: in.Terms, By: by.UserID(), At: now}, Now: now,
		})
		if err != nil {
			return err
		}
		sealed, keyID, err := s.d.Vault.Seal([]byte(created.APIKey.Reveal()), AccountBind(tenant, a.ID()))
		if err != nil {
			return fmt.Errorf("seal the account key: %w", err)
		}
		sec := AccountSecrets{Ref: ref, WebhookTokenHash: sha256.Sum256([]byte(token.Reveal())), KeyCiphertext: sealed, KeyID: keyID}
		if err := s.d.Accounts.Create(ctx, a, sec); err != nil {
			if errors.Is(err, shared.ErrConflict) {
				return fmt.Errorf("%w: %w", ErrAccountExists, err)
			}
			return fmt.Errorf("store the account: %w", err)
		}
		out = a
		return nil
	})
	if err != nil {
		return AccountView{}, err
	}
	return s.accountView(out, facts.FeeRate), nil
}

// freshStore reads the store's facts and checks that it has no account yet.
func (s *Service) freshStore(ctx context.Context, tenant shared.TenantID) (StoreFacts, error) {
	var facts StoreFacts
	err := s.d.Tx.WithinTx(ctx, func(ctx context.Context) error {
		if _, _, err := s.d.Accounts.ByTenant(ctx, tenant); err == nil {
			return ErrAccountExists
		} else if !errors.Is(err, ErrAccountNotFound) {
			return fmt.Errorf("read the account: %w", err)
		}
		f, err := s.d.Store.Facts(ctx)
		if err != nil {
			return fmt.Errorf("read the store: %w", err)
		}
		facts = f
		return nil
	})
	return facts, err
}

// newWebhook draws the webhook's opaque reference and token: 256 random bits
// each (shared.Secret from the SecretGenerator, which is crypto/rand),
// written in URL-safe base64, 43 characters.
func (s *Service) newWebhook(ctx context.Context) (ref string, token Secret, err error) {
	r, err := s.d.Secrets.NewSecret(ctx)
	if err != nil {
		return "", Secret{}, fmt.Errorf("draw the webhook reference: %w", err)
	}
	t, err := s.d.Secrets.NewSecret(ctx)
	if err != nil {
		return "", Secret{}, fmt.Errorf("draw the webhook token: %w", err)
	}
	return r.Reveal(), NewSecret(t.Reveal()), nil
}

func accountInput(in OpenAccountInput, site, webhook string, token Secret) AccountInput {
	return AccountInput{
		Name: strings.TrimSpace(in.Name), Email: strings.TrimSpace(in.Email), CPFCNPJ: NewSecret(digitsOf(in.CPFCNPJ.Reveal())),
		BirthDate: in.BirthDate, CompanyType: in.CompanyType, Phone: in.Phone, MobilePhone: in.MobilePhone,
		IncomeCents: in.IncomeCents, Street: in.Street, Number: in.Number, Complement: in.Complement, District: in.District,
		PostalCode: digitsOf(in.PostalCode), Site: site, WebhookURL: webhook, WebhookToken: token, WebhookEmail: strings.TrimSpace(in.Email),
	}
}

// validateOpen checks the form, answering every field at once in the
// pt-BR messages of the design document.
func validateOpen(in OpenAccountInput, now time.Time) error {
	var errs []error
	add := func(field, msg string) { errs = append(errs, invalid(field, msg)) }
	if in.Terms != TermsVersion {
		add("terms", "Leia e aceite os termos para continuar.")
	}
	if n := utf8.RuneCountInString(strings.TrimSpace(in.Name)); n < 2 || n > 200 {
		add("name", "Informe o nome ou a razão social.")
	}
	if e := strings.TrimSpace(in.Email); !strings.Contains(e, "@") || len(e) > 254 {
		add("email", "Informe um e-mail válido.")
	}
	errs = append(errs, validateDocument(in, now)...)
	if len(digitsOf(in.MobilePhone)) < 10 {
		add("mobilePhone", "Informe o celular com DDD.")
	}
	if in.IncomeCents <= 0 {
		add("incomeCents", "Informe a renda ou o faturamento mensal.")
	}
	if strings.TrimSpace(in.Street) == "" || strings.TrimSpace(in.Number) == "" || len(digitsOf(in.PostalCode)) != 8 {
		add("address", "Informe o endereço completo.")
	}
	return shared.MergeValidation(errs...)
}

var companyTypes = map[string]bool{"MEI": true, "LIMITED": true, "INDIVIDUAL": true, "ASSOCIATION": true}

func validateDocument(in OpenAccountInput, now time.Time) []error {
	doc := digitsOf(in.CPFCNPJ.Reveal())
	switch len(doc) {
	case 11:
		var errs []error
		if !validCPF(doc) {
			errs = append(errs, invalid("cpfCnpj", "Confira o CPF."))
		}
		if in.BirthDate.IsZero() || in.BirthDate.After(now) {
			errs = append(errs, invalid("birthDate", "Informe a data de nascimento."))
		}
		return errs
	case 14:
		var errs []error
		if !validCNPJ(doc) {
			errs = append(errs, invalid("cpfCnpj", "Confira o CNPJ."))
		}
		if !companyTypes[in.CompanyType] {
			errs = append(errs, invalid("companyType", "Escolha o tipo de empresa."))
		}
		return errs
	}
	return []error{invalid("cpfCnpj", "Confira o CPF ou o CNPJ.")}
}

// Account reads the store's account for the Pagamento screen, for the
// owner. A store with no account gets a view with Exists false. For an
// approved account it also asks Asaas whether anticipation is available and
// whether the store's own card rates are known; neither failure fails the
// read.
func (s *Service) Account(ctx context.Context) (AccountView, error) {
	by, err := authz.Require(ctx, identity.PermPaymentAccount)
	if err != nil {
		return AccountView{}, err
	}
	rate, err := s.feeRate(ctx)
	if err != nil {
		return AccountView{}, err
	}
	acc, key, err := s.keyOf(ctx, by.TenantID())
	if errors.Is(err, ErrAccountNotFound) {
		return s.accountView(nil, rate), nil
	}
	if err != nil {
		return AccountView{}, err
	}
	return s.enrich(ctx, by.TenantID(), acc, key, rate), nil
}

// feeRate reads the store's Taxa do Encomendo in a transaction of its own.
func (s *Service) feeRate(ctx context.Context) (charge.FeeRate, error) {
	var rate charge.FeeRate
	err := s.d.Tx.WithinTx(ctx, func(ctx context.Context) error {
		f, err := s.d.Store.Facts(ctx)
		rate = f.FeeRate
		return err
	})
	if err != nil {
		return 0, fmt.Errorf("read the store: %w", err)
	}
	return rate, nil
}

// Status says whether the store takes online payments and the online
// minimum (order:read, so every role that reads or writes orders, and the
// page builder's owner and admin, may ask). It is the one thing the order
// screen and Página da loja need of the account, and it carries no detail
// of it.
func (s *Service) Status(ctx context.Context) (StatusView, error) {
	by, err := authz.Require(ctx, identity.PermOrderRead)
	if err != nil {
		return StatusView{}, err
	}
	out := StatusView{Minimum: money(charge.MinOnlineCents, Currency)}
	err = s.d.Tx.WithinTx(ctx, func(ctx context.Context) error {
		a, _, err := s.d.Accounts.ByTenant(ctx, by.TenantID())
		if errors.Is(err, ErrAccountNotFound) {
			return nil
		}
		if err != nil {
			return err
		}
		out.Approved = a.Approved()
		return nil
	})
	if err != nil {
		return StatusView{}, fmt.Errorf("read the payment account status: %w", err)
	}
	return out, nil
}

// enrich adds what only Asaas knows to the view of an approved account:
// whether anticipation is available, the card rates and what anticipation
// costs, resolved against the configured table as a card is priced.
func (s *Service) enrich(ctx context.Context, tenant shared.TenantID, a *charge.Account, key Secret, rate charge.FeeRate) AccountView {
	v := s.accountView(a, rate)
	if !a.Approved() {
		return v
	}
	if _, err := s.d.Provider.Anticipation(ctx, key); err == nil {
		v.AnticipationAvailable = true
	}
	var fees Fees
	v.Rates, fees, v.OwnRates = s.fees(ctx, tenant, key)
	if fees.AnticipationOneBP > 0 || fees.AnticipationInstallmentBP > 0 {
		v.AnticipationCost = &AnticipationCost{OneBP: fees.AnticipationOneBP, InstallmentBP: fees.AnticipationInstallmentBP}
	}
	v.AnticipationEstimate = estimateOf(s.anticipationRates(fees), fees)
	return v
}

func (s *Service) accountView(a *charge.Account, rate charge.FeeRate) AccountView {
	v := AccountView{TermsCurrent: TermsVersion, Minimum: money(charge.MinOnlineCents, Currency), FeeRate: rate}
	if a == nil {
		return v
	}
	state, reason := a.State()
	v.Exists, v.ID, v.State, v.Reason, v.Approved = true, a.ID(), state, reason, a.Approved()
	v.Anticipation, v.InstallmentCost, v.AnticipationPayer = a.Anticipation(), a.InstallmentCost(), a.AnticipationPayer()
	v.TermsAccepted, v.NeedsTerms = a.Terms().Version, a.NeedsTerms(TermsVersion)
	return v
}

// RefreshAccount reads the account's state from Asaas with the store's own
// key ("Atualizar situação"), for the owner. Using the key also keeps it
// alive, which Asaas disables after 3 months unused. An account whose key
// Asaas no longer accepts is marked rejected with that reason and the call
// returns an error matching ErrProviderUnauthorized. The worker's daily
// round reads the account again, and a key Asaas accepts again brings it
// back to the state Asaas gives.
func (s *Service) RefreshAccount(ctx context.Context) (AccountView, error) {
	by, err := authz.Require(ctx, identity.PermPaymentAccount)
	if err != nil {
		return AccountView{}, err
	}
	return s.refreshView(ctx, by.TenantID())
}

func (s *Service) refreshView(ctx context.Context, tenant shared.TenantID) (AccountView, error) {
	if err := s.refresh(ctx, tenant); err != nil {
		return AccountView{}, err
	}
	rate, err := s.feeRate(ctx)
	if err != nil {
		return AccountView{}, err
	}
	acc, key, err := s.keyOf(ctx, tenant)
	if err != nil {
		return AccountView{}, err
	}
	return s.enrich(ctx, tenant, acc, key, rate), nil
}

// refresh reads the provider's state and anticipation and saves what
// changed, the one shared by the owner's button and the worker's daily job.
func (s *Service) refresh(ctx context.Context, tenant shared.TenantID) error {
	_, key, err := s.keyOf(ctx, tenant)
	if err != nil {
		return err
	}
	status, err := s.d.Provider.AccountStatus(ctx, key)
	if err != nil {
		return s.keyFailure(ctx, tenant, "read the account state", err)
	}
	anticipation, anticipationErr := s.d.Provider.Anticipation(ctx, key)
	return s.d.Tx.WithinTx(ctx, func(ctx context.Context) error {
		a, _, err := s.d.Accounts.ByTenant(ctx, tenant)
		if err != nil {
			return err
		}
		changed, err := a.UpdateState(charge.AccountState(status.State), rejectionReason(status))
		if err != nil {
			return err
		}
		if anticipationErr == nil && a.Approved() && a.Anticipation() != anticipation {
			if err := a.SetAnticipation(anticipation); err != nil {
				return err
			}
			changed = true
		}
		if changed {
			if err := s.d.Accounts.Save(ctx, a); err != nil {
				return fmt.Errorf("save the account: %w", err)
			}
		}
		return s.d.Accounts.Refreshed(ctx, tenant, s.d.Clock.Now())
	})
}

// keyFailure marks the account when Asaas does not accept its key, and
// returns the failure with the doing. An outage gets the pt-BR text.
func (s *Service) keyFailure(ctx context.Context, tenant shared.TenantID, doing string, err error) error {
	if errors.Is(err, ErrProviderUnauthorized) {
		if markErr := s.markKeyRejected(ctx, tenant); markErr != nil {
			return fmt.Errorf("%s: %w (and marking the account failed: %w)", doing, err, markErr)
		}
	}
	return providerError(doing, MsgAsaasUnavailable, err)
}

// markKeyRejected makes the account's state rejected with a reason, so it
// stops charging. The owner's calls and the worker's reads (RefreshStore,
// which the charge.key_rejected event also runs) mark it only when Asaas
// itself refused the key just now; the worker's daily round reads every
// account again, so a key Asaas accepts again brings the account back.
func (s *Service) markKeyRejected(ctx context.Context, tenant shared.TenantID) error {
	return s.d.Tx.WithinTx(ctx, func(ctx context.Context) error {
		a, _, err := s.d.Accounts.ByTenant(ctx, tenant)
		if err != nil {
			return err
		}
		changed, err := a.UpdateState(charge.AccountRejected, keyRejectedReason)
		if err != nil || !changed {
			return err
		}
		return s.d.Accounts.Save(ctx, a)
	})
}

// rejectionReason words, in pt-BR, which part of the account Asaas refused.
func rejectionReason(st AccountStatus) string {
	if st.State != AccountRejected {
		return ""
	}
	var parts []string
	for _, p := range []struct{ status, label string }{
		{st.Commercial, "dados comerciais"}, {st.BankAccount, "dados bancários"}, {st.Documentation, "documentos"},
	} {
		if p.status == "REJECTED" {
			parts = append(parts, p.label)
		}
	}
	if len(parts) == 0 {
		return "O Asaas recusou a conta."
	}
	return "O Asaas recusou: " + strings.Join(parts, ", ") + "."
}

// SetAnticipation turns "Antecipação automática do cartão" on or off at
// Asaas, for the owner, and keeps the state Asaas reports. It returns
// charge.ErrAccountNotApproved before approval, and an error carrying
// MsgAnticipationOff when the account does not answer for it
// (ErrUnsupported).
func (s *Service) SetAnticipation(ctx context.Context, on bool) (AccountView, error) {
	by, err := authz.Require(ctx, identity.PermPaymentAccount)
	if err != nil {
		return AccountView{}, err
	}
	tenant := by.TenantID()
	acc, key, err := s.keyOf(ctx, tenant)
	if err != nil {
		return AccountView{}, err
	}
	if !acc.Approved() {
		return AccountView{}, charge.ErrAccountNotApproved
	}
	state, err := s.d.Provider.SetAnticipation(ctx, key, on)
	if errors.Is(err, ErrUnsupported) {
		return AccountView{}, messageFor(MsgAnticipationOff, err)
	}
	if err != nil {
		return AccountView{}, s.keyFailure(ctx, tenant, "set anticipation", err)
	}
	return s.saveAccount(ctx, tenant, func(_ context.Context, a *charge.Account) error { return a.SetAnticipation(state) })
}

// SetInstallmentCost chooses who pays the card installment cost ("Juros do
// parcelamento"), for the owner. It returns charge.ErrAccountNotApproved
// before approval and a ValidationError on "installmentCost".
func (s *Service) SetInstallmentCost(ctx context.Context, cost charge.InstallmentCost) (AccountView, error) {
	by, err := authz.Require(ctx, identity.PermPaymentAccount)
	if err != nil {
		return AccountView{}, err
	}
	return s.saveAccount(ctx, by.TenantID(), func(_ context.Context, a *charge.Account) error { return a.SetInstallmentCost(cost) })
}

// SetAnticipationPayer chooses who pays card anticipation ("Taxa de
// antecipação: a loja paga / o cliente paga", ADR 0048 choice H), for the
// owner. It may be chosen while anticipation is off, and acts only once it
// is on. A retry with the same Idempotency-Key changes nothing and answers
// the account as it is now. It returns ErrIdempotencyKeyRequired, a
// ValidationError on "anticipationPayer", charge.ErrAccountNotApproved
// before approval, ErrAccountNotFound for a store with no account and
// shared.ErrIdempotencyKeyReused for a key sent with another body.
func (s *Service) SetAnticipationPayer(ctx context.Context, in AnticipationPayerInput) (AccountView, error) {
	by, err := authz.Require(ctx, identity.PermPaymentAccount)
	if err != nil {
		return AccountView{}, err
	}
	if in.Key.IsZero() {
		return AccountView{}, ErrIdempotencyKeyRequired
	}
	return s.saveAccount(ctx, by.TenantID(), func(ctx context.Context, a *charge.Account) error {
		if _, replay, err := s.d.Idempotency.Recall(ctx, in.Key); err != nil {
			return err
		} else if replay {
			return errReplayed
		}
		if err := a.SetAnticipationPayer(in.Payer); err != nil {
			return err
		}
		return s.d.Idempotency.Remember(ctx, in.Key, a.ID().String(), idempotencyTTL)
	})
}

// errReplayed tells saveAccount that an Idempotency-Key already made the
// change: nothing is saved, and the account is answered as it is.
var errReplayed = errors.New("charge: the change was already made with this key")

// AcceptTerms records that the owner accepted the current terms, when
// Asaas changed them ("Ler e aceitar"). version must be TermsVersion.
func (s *Service) AcceptTerms(ctx context.Context, version int) (AccountView, error) {
	by, err := authz.Require(ctx, identity.PermPaymentAccount)
	if err != nil {
		return AccountView{}, err
	}
	if version != TermsVersion {
		return AccountView{}, invalid("terms", "Leia e aceite os termos para continuar.")
	}
	now := s.d.Clock.Now()
	return s.saveAccount(ctx, by.TenantID(), func(_ context.Context, a *charge.Account) error {
		return a.AcceptTerms(charge.TermsAcceptance{Version: version, By: by.UserID(), At: now})
	})
}

// saveAccount changes the store's account with change and saves it, then
// answers the account as Account does, with what only Asaas knows: the
// screen replaces its account with the answer, so a leaner view would hide
// the anticipation switch, the rates and the cost note. A change that
// returns errReplayed saves nothing.
func (s *Service) saveAccount(ctx context.Context, tenant shared.TenantID, change func(context.Context, *charge.Account) error) (AccountView, error) {
	var (
		out   *charge.Account
		facts StoreFacts
	)
	err := s.d.Tx.WithinTx(ctx, func(ctx context.Context) error {
		a, _, err := s.d.Accounts.ByTenant(ctx, tenant)
		if err != nil {
			return err
		}
		if facts, err = s.d.Store.Facts(ctx); err != nil {
			return fmt.Errorf("read the store: %w", err)
		}
		out = a
		switch err := change(ctx, a); {
		case errors.Is(err, errReplayed):
			return nil
		case err != nil:
			return err
		}
		if err := s.d.Accounts.Save(ctx, a); err != nil {
			return fmt.Errorf("save the account: %w", err)
		}
		return nil
	})
	if err != nil {
		return AccountView{}, err
	}
	// The key only enriches the answer, after the write: a vault that cannot
	// open it never undoes or fails a saved change, it answers the plain view.
	acc, key, err := s.keyOf(ctx, tenant)
	if err != nil {
		return s.accountView(out, facts.FeeRate), nil //nolint:nilerr // the write committed; only the enrichment is lost
	}
	return s.enrich(ctx, tenant, acc, key, facts.FeeRate), nil
}

// MonthFees returns the Taxa do Encomendo per month for the last months
// months (1 to 36, this one included), newest first, for the owner. Only the
// owner sees the fee (ADR 0039 section 4).
func (s *Service) MonthFees(ctx context.Context, months int) ([]MonthFeeView, error) {
	by, err := authz.Require(ctx, identity.PermPaymentAccount)
	if err != nil {
		return nil, err
	}
	if months < 1 || months > 36 {
		return nil, invalid("months", "Escolha de 1 a 36 meses.")
	}
	var rows []MonthFee
	err = s.d.Tx.WithinTx(ctx, func(ctx context.Context) error {
		facts, err := s.d.Store.Facts(ctx)
		if err != nil {
			return fmt.Errorf("read the store: %w", err)
		}
		zone := facts.Zone
		if zone == nil {
			zone = time.UTC
		}
		first := s.d.Clock.Now().In(zone)
		first = time.Date(first.Year(), first.Month()-time.Month(months-1), 1, 0, 0, 0, 0, zone)
		rows, err = s.d.Reports.MonthFees(ctx, by.TenantID(), first, zone)
		return err
	})
	if err != nil {
		return nil, fmt.Errorf("read the monthly fees: %w", err)
	}
	out := make([]MonthFeeView, len(rows))
	for i, r := range rows {
		out[i] = MonthFeeView(r)
	}
	return out, nil
}

// requireSystem checks that the caller is the system principal of tenant,
// in that store's system scope.
func (s *Service) requireSystem(ctx context.Context, tenant shared.TenantID) error {
	return requireStoreSystem(ctx, tenant)
}
