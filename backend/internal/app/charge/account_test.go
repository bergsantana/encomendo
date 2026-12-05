package charge_test

import (
	"bytes"
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"testing"

	appcharge "github.com/bergsantana/encomendo/backend/internal/app/charge"
	"github.com/bergsantana/encomendo/backend/internal/app/charge/fake"
	"github.com/bergsantana/encomendo/backend/internal/domain/charge"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

func TestOpenAccount_StoresTheSealedKeyAndTheHashedToken(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	v, err := w.svc.OpenAccount(w.as(w.owner), openInput())
	if err != nil {
		t.Fatal(err)
	}
	if !v.Exists || v.State != charge.AccountAwaitingDocuments || v.Approved || v.TermsAccepted != appcharge.TermsVersion || v.NeedsTerms {
		t.Fatalf("view = %+v", v)
	}
	in := w.provider.Accounts()
	if len(in) != 1 {
		t.Fatalf("provider got %d accounts", len(in))
	}
	got := in[0]
	ref := strings.TrimPrefix(got.WebhookURL, "https://api.encomendo.test/api/v1/webhooks/asaas/")
	if ref == got.WebhookURL || !regexp.MustCompile(`^[A-Za-z0-9_-]{22,64}$`).MatchString(ref) {
		t.Errorf("webhook URL %q must end with an opaque reference of 22 to 64 URL-safe characters", got.WebhookURL)
	}
	if got.Site != "https://motopecas.encomendo.test" {
		t.Errorf("site = %q", got.Site)
	}
	if len(got.WebhookToken.Reveal()) < 32 || strings.Contains(got.WebhookURL, got.WebhookToken.Reveal()) {
		t.Errorf("the webhook token must be 32 or more characters and not in the URL")
	}
	if got.CPFCNPJ.Reveal() != "52998224725" || got.PostalCode != "69000000" {
		t.Errorf("document and postal code must be digits only: %q %q", got.CPFCNPJ.Reveal(), got.PostalCode)
	}

	acc, sec := w.account()
	if sec.Ref != ref || sec.WebhookTokenHash != sha256.Sum256([]byte(got.WebhookToken.Reveal())) {
		t.Errorf("stored reference and token hash do not match what Asaas got")
	}
	if bytes.Contains(sec.KeyCiphertext, []byte("aact_key")) {
		t.Errorf("the key is stored in clear")
	}
	plain, err := fake.Vault{}.Open(sec.KeyCiphertext, sec.KeyID, appcharge.AccountBind(w.tenant, acc.ID()))
	if err != nil || !strings.HasPrefix(string(plain), "$aact_key") {
		t.Errorf("the sealed key does not open with the account's bind: %q, %v", plain, err)
	}
	if _, err := (fake.Vault{}).Open(sec.KeyCiphertext, sec.KeyID, appcharge.AccountBind(w.tenant, shared.PaymentAccountID(w.ids.NewID()))); err == nil {
		t.Errorf("the key opened for another account")
	}
}

func TestOpenAccount_Authorization(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	for name, ctx := range map[string]func() context.Context{
		"admin": func() context.Context { return w.as(w.admin) }, "staff": func() context.Context { return w.as(w.staff) },
		"viewer": func() context.Context { return w.as(w.viewer) }, "system": func() context.Context { return w.as(w.system) },
		"store page": func() context.Context { return w.page() }, "nobody": context.Background,
	} {
		if _, err := w.svc.OpenAccount(ctx(), openInput()); err == nil || errors.Is(err, appcharge.ErrAccountExists) {
			t.Errorf("%s: OpenAccount error = %v, want a refusal", name, err)
		}
	}
	if n := len(w.provider.Accounts()); n != 0 {
		t.Errorf("a refused call reached Asaas %d times", n)
	}
	for name, call := range map[string]func() error{
		"Account":         func() error { _, err := w.svc.Account(w.as(w.admin)); return err },
		"RefreshAccount":  func() error { _, err := w.svc.RefreshAccount(w.as(w.staff)); return err },
		"SetAnticipation": func() error { _, err := w.svc.SetAnticipation(w.as(w.admin), true); return err },
		"SetInstallmentCost": func() error {
			_, err := w.svc.SetInstallmentCost(w.as(w.admin), charge.InstallmentCostClient)
			return err
		},
		"AcceptTerms": func() error { _, err := w.svc.AcceptTerms(w.as(w.admin), 1); return err },
		"MonthFees":   func() error { _, err := w.svc.MonthFees(w.as(w.admin), 3); return err },
	} {
		errIs(t, call(), shared.ErrForbidden)
		_ = name
	}
}

func TestOpenAccount_ValidatesTheFormAndNeverEchoesTheDocument(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	bad := openInput()
	bad.Terms = 0
	bad.CPFCNPJ = appcharge.NewSecret("111.111.111-11")
	bad.BirthDate = start.AddDate(1, 0, 0)
	bad.IncomeCents = 0
	bad.Email = "nope"
	_, err := w.svc.OpenAccount(w.as(w.owner), bad)
	var ve *shared.ValidationError
	if !errors.As(err, &ve) {
		t.Fatalf("error = %v, want a ValidationError", err)
	}
	fields := map[string]string{}
	for _, f := range ve.Fields {
		fields[f.Field] = f.Message
	}
	for field, msg := range map[string]string{
		"terms": "Leia e aceite os termos para continuar.", "cpfCnpj": "Confira o CPF.", "birthDate": "Informe a data de nascimento.",
		"incomeCents": "Informe a renda ou o faturamento mensal.", "email": "Informe um e-mail válido.",
	} {
		if fields[field] != msg {
			t.Errorf("field %s = %q, want %q", field, fields[field], msg)
		}
	}
	if strings.Contains(err.Error(), "111") || strings.Contains(fmt.Sprint(fields), "111") {
		t.Errorf("the error shows the document")
	}
	company := openInput()
	company.CPFCNPJ = appcharge.NewSecret("11.222.333/0001-81")
	company.CompanyType = ""
	if _, err := w.svc.OpenAccount(w.as(w.owner), company); err == nil || !strings.Contains(fmt.Sprint(err), "invalid") {
		t.Errorf("a CNPJ with no company type: %v", err)
	}
	company.CPFCNPJ = appcharge.NewSecret("11.222.333/0001-80")
	if _, err := w.svc.OpenAccount(w.as(w.owner), company); !errors.As(err, &ve) {
		t.Errorf("a bad CNPJ: %v", err)
	}
	company.CPFCNPJ = appcharge.NewSecret("123")
	if _, err := w.svc.OpenAccount(w.as(w.owner), company); !errors.As(err, &ve) {
		t.Errorf("a short document: %v", err)
	}
	if n := len(w.provider.Accounts()); n != 0 {
		t.Errorf("an invalid form reached Asaas")
	}
}

func TestOpenAccount_AValidCNPJGoesThrough(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	in := openInput()
	in.CPFCNPJ = appcharge.NewSecret("11.222.333/0001-81")
	in.CompanyType = "LIMITED"
	in.BirthDate = start.AddDate(-40, 0, 0)
	if _, err := w.svc.OpenAccount(w.as(w.owner), in); err != nil {
		t.Fatal(err)
	}
}

func TestOpenAccount_ProviderFailuresStoreNothing(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.provider.FailWith("CreateAccount", &appcharge.RefusedError{Reasons: []string{"CPF já tem conta"}})
	_, err := w.svc.OpenAccount(w.as(w.owner), openInput())
	var refused *appcharge.RefusedError
	if !errors.As(err, &refused) || refused.Message() != "O Asaas recusou estes dados: CPF já tem conta." {
		t.Fatalf("refusal = %v", err)
	}
	w.provider.FailWith("CreateAccount", fmt.Errorf("timeout: %w", appcharge.ErrProviderUnavailable))
	_, err = w.svc.OpenAccount(w.as(w.owner), openInput())
	var msg *appcharge.MessageError
	if !errors.As(err, &msg) || msg.Message() != appcharge.MsgAsaasUnavailable || !errors.Is(err, shared.ErrUnavailable) {
		t.Fatalf("outage = %v", err)
	}
	v, err := w.svc.Account(w.as(w.owner))
	if err != nil || v.Exists {
		t.Errorf("an account exists after a failed open: %+v, %v", v, err)
	}
}

func TestOpenAccount_OneAccountPerStore(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.approvedAccount()
	_, err := w.svc.OpenAccount(w.as(w.owner), openInput())
	errIs(t, err, appcharge.ErrAccountExists)
	errIs(t, err, shared.ErrConflict)
	if n := len(w.provider.Accounts()); n != 1 {
		t.Errorf("Asaas opened %d accounts, want 1", n)
	}
}

func TestOpenAccount_FailsWhenTheKeyCannotBeSealedOrDrawn(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.secrets.Fail(errors.New("entropy"))
	if _, err := w.svc.OpenAccount(w.as(w.owner), openInput()); err == nil {
		t.Fatal("OpenAccount worked without randomness")
	}
}

func TestAccount_ReadsStateAndWhatAsaasCanDo(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	v, err := w.svc.Account(w.as(w.owner))
	if err != nil || v.Exists || v.TermsCurrent != appcharge.TermsVersion || v.Minimum.Cents() != 500 {
		t.Fatalf("no account: %+v, %v", v, err)
	}
	w.approvedAccount()
	on := true
	w.provider.SetAnticipationState(&on)
	w.provider.SetFees(&appcharge.Fees{
		CardFixedCents: 49, CardOneBP: 199, CardUpToSixBP: 249, CardUpToTwelveBP: 299, AnticipationOneBP: 249, AnticipationInstallmentBP: 200,
	})
	v, err = w.svc.Account(w.as(w.owner))
	if err != nil || !v.Approved || !v.AnticipationAvailable || !v.OwnRates {
		t.Fatalf("approved: %+v, %v", v, err)
	}
	if e := v.AnticipationEstimate; e == nil || e.Rates.OneBP() != 249 || e.Rates.InstallmentBP() != 200 || e.Rates.Source() != charge.AnticipationFromAsaas {
		t.Errorf("anticipation estimate = %+v, want what Asaas reports: 249 and 200 basis points a month", e)
	}
	// Fees with no anticipation part leave the estimate on the table.
	w.provider.SetFees(&appcharge.Fees{CardFixedCents: 49, CardOneBP: 199, CardUpToSixBP: 249, CardUpToTwelveBP: 299})
	w.cache.SetDown(true)
	if v, err = w.svc.Account(w.as(w.owner)); err != nil || v.AnticipationEstimate == nil || v.AnticipationEstimate.Rates.Source() != charge.AnticipationFromTable {
		t.Errorf("fees without an anticipation part: estimate %+v, %v; want the table's", v.AnticipationEstimate, err)
	}
	w.cache.SetDown(false)
	w.provider.SetFees(&appcharge.Fees{CardFixedCents: 49, CardOneBP: 199, CardUpToSixBP: 249, CardUpToTwelveBP: 299})
	w.provider.SetFees(nil)
	w.cache.SetDown(true)
	off := false
	w.provider.SetAnticipationState(nil)
	_ = off
	v, err = w.svc.Account(w.as(w.owner))
	if err != nil || v.AnticipationAvailable || v.OwnRates {
		t.Fatalf("without Asaas's answers: %+v, %v", v, err)
	}
}

func TestRefreshAccount_ReadsTheState(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	if _, err := w.svc.OpenAccount(w.as(w.owner), openInput()); err != nil {
		t.Fatal(err)
	}
	for _, tt := range []struct {
		status appcharge.AccountStatus
		want   charge.AccountState
		reason string
	}{
		{appcharge.AccountStatus{State: appcharge.AccountUnderReview}, charge.AccountUnderReview, ""},
		{appcharge.AccountStatus{State: appcharge.AccountRejected, Documentation: "REJECTED", BankAccount: "REJECTED"}, charge.AccountRejected, "O Asaas recusou: dados bancários, documentos."},
		{appcharge.AccountStatus{State: appcharge.AccountRejected}, charge.AccountRejected, "O Asaas recusou a conta."},
		{appcharge.AccountStatus{State: appcharge.AccountApproved}, charge.AccountApproved, ""},
	} {
		w.provider.SetStatus(tt.status)
		v, err := w.svc.RefreshAccount(w.as(w.owner))
		if err != nil || v.State != tt.want || v.Reason != tt.reason {
			t.Errorf("refresh to %s: %+v, %v", tt.want, v, err)
		}
	}
	if w.ledger.LastRefreshed(w.tenant).IsZero() {
		t.Error("the refresh time was not recorded")
	}
}

func TestRefreshAccount_ARejectedKeyMarksTheAccountOnce(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.approvedAccount()
	w.provider.RejectKey(w.provider.Calls()[len(w.provider.Calls())-1].Key)
	_, err := w.svc.RefreshAccount(w.as(w.owner))
	errIs(t, err, appcharge.ErrProviderUnauthorized)
	v, err := w.svc.Account(w.as(w.owner))
	if err != nil || v.Approved || v.State != charge.AccountRejected || v.Reason == "" {
		t.Fatalf("after a rejected key: %+v, %v", v, err)
	}
	// A store that cannot charge stops: no payment, no loop.
	if _, err := w.svc.CreateCharge(w.as(w.staff), appcharge.CreateChargeInput{Order: w.newOrder(10000, 5000).ID, Kind: "deposit", Key: key("k")}); !errors.Is(err, charge.ErrAccountNotApproved) {
		t.Errorf("a rejected account created a charge: %v", err)
	}
}

func TestSetAnticipation(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	if _, err := w.svc.OpenAccount(w.as(w.owner), openInput()); err != nil {
		t.Fatal(err)
	}
	if _, err := w.svc.SetAnticipation(w.as(w.owner), true); !errors.Is(err, charge.ErrAccountNotApproved) {
		t.Fatalf("before approval: %v", err)
	}
	w.approve()
	_, err := w.svc.SetAnticipation(w.as(w.owner), true)
	var msg *appcharge.MessageError
	if !errors.As(err, &msg) || msg.Message() != appcharge.MsgAnticipationOff {
		t.Fatalf("an account that does not answer: %v", err)
	}
	off := false
	w.provider.SetAnticipationState(&off)
	v, err := w.svc.SetAnticipation(w.as(w.owner), true)
	if err != nil || !v.Anticipation {
		t.Fatalf("turn on: %+v, %v", v, err)
	}
	v, err = w.svc.SetAnticipation(w.as(w.owner), false)
	if err != nil || v.Anticipation {
		t.Fatalf("turn off: %+v, %v", v, err)
	}
}

func TestSetInstallmentCostAndTerms(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	if _, err := w.svc.SetInstallmentCost(w.as(w.owner), charge.InstallmentCostClient); !errors.Is(err, appcharge.ErrAccountNotFound) {
		t.Fatalf("no account: %v", err)
	}
	w.approvedAccount()
	v, err := w.svc.SetInstallmentCost(w.as(w.owner), charge.InstallmentCostClient)
	if err != nil || v.InstallmentCost != charge.InstallmentCostClient {
		t.Fatalf("set: %+v, %v", v, err)
	}
	if _, err := w.svc.SetInstallmentCost(w.as(w.owner), "nobody"); !errors.Is(err, shared.ErrInvalid) {
		t.Errorf("an unknown setting: %v", err)
	}
	if _, err := w.svc.AcceptTerms(w.as(w.owner), appcharge.TermsVersion+1); !errors.Is(err, shared.ErrInvalid) {
		t.Errorf("a terms version that does not exist: %v", err)
	}
	if v, err := w.svc.AcceptTerms(w.as(w.owner), appcharge.TermsVersion); err != nil || v.NeedsTerms {
		t.Errorf("accept: %+v, %v", v, err)
	}
	if l, ok := appcharge.TermsLabel(appcharge.TermsVersion); !ok || l != "2026-12-05" {
		t.Errorf("TermsLabel = %q, %v", l, ok)
	}
	// Version 1 stays readable: accounts accepted it before version 2.
	for label, want := range map[string]int{"2026-12-05": 2, "2026-12-02": 1} {
		if v, ok := appcharge.TermsVersionOf(label); !ok || v != want {
			t.Errorf("TermsVersionOf(%s) = %d, %v; want %d", label, v, ok, want)
		}
	}
	if _, ok := appcharge.TermsVersionOf("2020-01-01"); ok {
		t.Error("an unknown terms label was accepted")
	}
}

// TestTermsV2_AnOlderAcceptanceAsksAgainAndKeepsReceiving: an owner who
// accepted version 1 sees "Os termos do pagamento online mudaram" (the view
// says NeedsTerms with both versions), and nothing stops meanwhile: the
// store page still takes a Pix (ADR 0049 C18). Accepting version 2 clears
// it; going back to version 1 is refused.
func TestTermsV2_AnOlderAcceptanceAsksAgainAndKeepsReceiving(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.approvedAccount()
	w.ledger.SetAcceptedTerms(w.tenant, charge.TermsAcceptance{Version: 1, By: w.owner.UserID(), At: start})

	v, err := w.svc.Account(w.as(w.owner))
	if err != nil || !v.NeedsTerms || v.TermsAccepted != 1 || v.TermsCurrent != 2 || !v.Approved {
		t.Fatalf("account after version 2 shipped: %+v, %v", v, err)
	}
	if _, err := w.svc.Storefront().PayPix(w.page(), w.pix(w.newOrder(100000, 0))); err != nil {
		t.Errorf("a Pix while the owner has not accepted version 2: %v", err)
	}
	if _, err := w.svc.AcceptTerms(w.as(w.owner), 1); !errors.Is(err, shared.ErrInvalid) {
		t.Errorf("accepting version 1 again: %v", err)
	}
	if v, err := w.svc.AcceptTerms(w.as(w.owner), appcharge.TermsVersion); err != nil || v.NeedsTerms || v.TermsAccepted != 2 {
		t.Errorf("accept version 2: %+v, %v", v, err)
	}
}

func TestMonthFees(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.approvedAccount()
	o := w.newOrder(20000, 10000)
	if _, err := w.svc.Storefront().PayPix(w.page(), w.pix(o)); err != nil {
		t.Fatal(err)
	}
	pay := w.firstPayment(o)
	w.provider.Pay(pay)
	if _, err := w.svc.ApplyPayment(w.as(w.system), w.tenant, pay); err != nil {
		t.Fatal(err)
	}
	if _, err := w.svc.MonthFees(w.as(w.owner), 0); !errors.Is(err, shared.ErrInvalid) {
		t.Errorf("0 months: %v", err)
	}
	rows, err := w.svc.MonthFees(w.as(w.owner), 3)
	if err != nil || len(rows) != 1 {
		t.Fatalf("rows = %+v, %v", rows, err)
	}
	r := rows[0]
	if r.Month.String() != "2026-12-01" || r.Payments != 1 || r.Fee.Cents() != 100 || r.Received.Cents() != 9900 || r.FeeReturned.Cents() != 0 {
		t.Errorf("row = %+v", r)
	}
}
