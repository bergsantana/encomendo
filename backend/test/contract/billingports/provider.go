package billingports

import (
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	appbilling "github.com/bergsantana/encomendo/backend/internal/app/billing"
	"github.com/bergsantana/encomendo/backend/internal/domain/billing"
	domcustomer "github.com/bergsantana/encomendo/backend/internal/domain/customer"
)

// ProviderHarness is one fresh Asaas parent account under test.
type ProviderHarness struct {
	Provider appbilling.Provider
	// Now is the day the provider believes it is.
	Now time.Time
	// WebhookToken is the token the Provider was built to register.
	WebhookToken string
	// Generate makes the subscription generate its next payment, as Asaas
	// does before each cycle, and returns the payment's Asaas id.
	Generate func(t *testing.T, subscriptionID string) string
	// Pay makes the provider receive the money of a payment, and of its
	// installment when it has one, paid by method.
	Pay func(t *testing.T, paymentID string, method billing.Method)
	// Overdue makes a pending payment overdue.
	Overdue func(t *testing.T, paymentID string)
	// ChargeBack opens a chargeback on a paid payment; lost says the store
	// lost it, so the money went back.
	ChargeBack func(t *testing.T, paymentID string, lost bool)
	// Webhooks returns the webhooks registered on the parent account.
	Webhooks func(t *testing.T) []RegisteredWebhook
	// RatesAvailable says whether the parent's /myAccount/fees answers card
	// rates; when not, the suite expects ErrProviderUnsupported.
	RatesAvailable bool
}

// RegisteredWebhook is a webhook as the provider holds it.
type RegisteredWebhook struct {
	URL, Token string
	Events     []string
}

// The references and amounts the suite uses. The fixtures of adapter/asaas
// carry the same ones, so a canned provider and the fake answer alike.
const (
	SubscriptionRef = "01956b0c-0000-7000-8000-00000000a001"
	PaymentRef      = "01956b0c-0000-7000-8000-00000000a002"
	InstallmentRef  = "01956b0c-0000-7000-8000-00000000a003"
	// MonthlyCents is a monthly plan's price, R$ 99,00.
	MonthlyCents = 9900
	// YearlyInstallmentsCents is a yearly plan in 12x with the surcharge,
	// R$ 808,34: eleven installments of R$ 67,36 and a last of R$ 67,38.
	YearlyInstallmentsCents = 80834
	FirstInstallmentCents   = 6736
	Installments            = 12
	tooLowCents             = 200
	suiteDocument           = "52998224725"
	suiteHookURL            = "https://api.encomendo.com.br/api/v1/webhooks/asaas-billing"
)

// RunProviderContract runs every case of the Provider contract; fresh makes
// a new ProviderHarness for each. A fake that fails it is a bug, and so is
// an adapter that drifts from the fixtures.
func RunProviderContract(t *testing.T, fresh func(t *testing.T) ProviderHarness) {
	t.Helper()
	cases := map[string]func(*testing.T, ProviderHarness){
		"a customer is made, updated, and unknown ones are not found":       func(t *testing.T, h ProviderHarness) { provCustomer(t, h) },
		"a subscription is made, found, read, changed and deleted":          provSubscription,
		"a subscription's payments are listed and paid":                     provSubscriptionPayments,
		"a one-off payment is made, read back and found by its reference":   provOneOff,
		"a payment paid by Pix, boleto or card reports how":                 provPaidMethods,
		"a card in 12x makes an installment that is paid whole":             provInstallments,
		"an unpaid payment and installment are cancelled once":              provCancel,
		"a paid payment and installment are refunded, an unpaid one is not": provRefund,
		"an overdue payment is other until it is paid":                      provOverdue,
		"a lost chargeback is charged back, one in dispute is still paid":   provChargeback,
		"a refusal carries Asaas's reasons and no document":                 provRefusal,
		"the parent's card rates are read or unsupported":                   provCardRates,
		"the webhook is registered once, with the token and the events":     provWebhook,
		"unknown payments, subscriptions and references are not found":      provNotFound,
	}
	for name, fn := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			defer func() {
				if r := recover(); r != nil {
					f, ok := r.(provFailed)
					if !ok {
						panic(r)
					}
					t.Fatal(f.err)
				}
			}()
			fn(t, fresh(t))
		})
	}
}

// provFailed carries an unexpected error out of a case: pmust panics with it
// and the runner turns it into t.Fatal, so a case reads straight down.
type provFailed struct{ err error }

func pmust[T any](v T, err error) T {
	if err != nil {
		panic(provFailed{err})
	}
	return v
}

func provCustomerInput(t *testing.T) appbilling.CustomerInput {
	t.Helper()
	doc, err := domcustomer.ParseDocument("document", "cpf", suiteDocument)
	if err != nil {
		t.Fatal(err)
	}
	return appbilling.CustomerInput{
		ExternalReference: SubscriptionRef, Name: "Moto Peças do Zé", Document: doc, Email: "ze@motopecas.com.br",
	}
}

func provCustomer(t *testing.T, h ProviderHarness) string {
	in := provCustomerInput(t)
	id := pmust(h.Provider.CreateCustomer(t.Context(), in))
	if id == "" {
		t.Fatal("CreateCustomer returned no id")
	}
	in.Name = "Moto Peças do José"
	if err := h.Provider.UpdateCustomer(t.Context(), id, in); err != nil {
		t.Errorf("UpdateCustomer: %v", err)
	}
	if err := h.Provider.UpdateCustomer(t.Context(), "cus_does_not_exist", in); !errors.Is(err, appbilling.ErrProviderNotFound) {
		t.Errorf("UpdateCustomer of an unknown id = %v, want ErrProviderNotFound", err)
	}
	return id
}

func provSubscriptionInput(h ProviderHarness, customerID string) appbilling.SubscriptionInput {
	return appbilling.SubscriptionInput{
		CustomerID: customerID, ExternalReference: SubscriptionRef, Cycle: billing.CycleMonthly, AmountCents: MonthlyCents,
		NextDueDate: billing.Today(h.Now).AddDays(8), Description: "Encomendo, plano Profissional (mensal)",
	}
}

func provNewSubscription(t *testing.T, h ProviderHarness) (customerID, subscriptionID string) {
	t.Helper()
	customerID = provCustomer(t, h)
	return customerID, pmust(h.Provider.CreateSubscription(t.Context(), provSubscriptionInput(h, customerID)))
}

func provSubscription(t *testing.T, h ProviderHarness) {
	cus, id := provNewSubscription(t, h)
	in := provSubscriptionInput(h, cus)
	if id == "" {
		t.Fatal("CreateSubscription returned no id")
	}
	got := pmust(h.Provider.GetSubscription(t.Context(), id))
	if got.ID != id || got.Cycle != billing.CycleMonthly || got.AmountCents != MonthlyCents || got.NextDueDate != in.NextDueDate {
		t.Errorf("GetSubscription = %+v, want %s monthly of %d due %v", got, id, MonthlyCents, in.NextDueDate)
	}
	if found := pmust(h.Provider.FindSubscription(t.Context(), SubscriptionRef)); found.ID != id {
		t.Errorf("FindSubscription = %+v, want %s", found, id)
	}
	if _, err := h.Provider.FindSubscription(t.Context(), "01956b0c-0000-7000-8000-0000000000ff"); !errors.Is(err, appbilling.ErrProviderNotFound) {
		t.Errorf("FindSubscription of another reference = %v, want ErrProviderNotFound", err)
	}

	in.Cycle, in.AmountCents = billing.CycleYearly, 80000
	if err := h.Provider.UpdateSubscription(t.Context(), id, in); err != nil {
		t.Fatalf("UpdateSubscription: %v", err)
	}
	if got := pmust(h.Provider.GetSubscription(t.Context(), id)); got.Cycle != billing.CycleYearly || got.AmountCents != 80000 {
		t.Errorf("after the update: %+v, want yearly of 80000", got)
	}

	if err := h.Provider.DeleteSubscription(t.Context(), id); err != nil {
		t.Fatalf("DeleteSubscription: %v", err)
	}
	for what, err := range map[string]error{
		"GetSubscription":    errOf(h.Provider.GetSubscription(t.Context(), id)),
		"FindSubscription":   errOf(h.Provider.FindSubscription(t.Context(), SubscriptionRef)),
		"DeleteSubscription": h.Provider.DeleteSubscription(t.Context(), id),
		"UpdateSubscription": h.Provider.UpdateSubscription(t.Context(), id, in),
	} {
		if !errors.Is(err, appbilling.ErrProviderNotFound) {
			t.Errorf("%s of a deleted subscription = %v, want ErrProviderNotFound", what, err)
		}
	}
}

func errOf[T any](_ T, err error) error { return err }

func provSubscriptionPayments(t *testing.T, h ProviderHarness) {
	cus, id := provNewSubscription(t, h)
	pid := h.Generate(t, id)
	list := pmust(h.Provider.SubscriptionPayments(t.Context(), id))
	i := slices.IndexFunc(list, func(p appbilling.ProviderPayment) bool { return p.ID == pid })
	if i < 0 {
		t.Fatalf("SubscriptionPayments = %+v, want the generated payment %s", list, pid)
	}
	p := list[i]
	if p.SubscriptionID != id || p.CustomerID != cus || p.Status != appbilling.StatusPending || p.AmountCents != MonthlyCents ||
		p.InvoiceURL == "" || p.Method != "" || p.DueDate.IsZero() {
		t.Errorf("generated payment = %+v, want pending of %d for subscription %s, customer %s, with an invoice page", p, MonthlyCents, id, cus)
	}
	h.Pay(t, pid, billing.MethodPix)
	paid := pmust(h.Provider.GetPayment(t.Context(), pid))
	if paid.Status != appbilling.StatusPaid || paid.Method != billing.MethodPix || paid.PaidAt.IsZero() || paid.SubscriptionID != id {
		t.Errorf("after paying: %+v, want paid by pix, with a paid date, still the subscription's", paid)
	}
}

func provPaymentInput(h ProviderHarness, cus string) appbilling.PaymentInput {
	return appbilling.PaymentInput{
		CustomerID: cus, ExternalReference: PaymentRef, AmountCents: MonthlyCents, Installments: 1,
		DueDate: billing.Today(h.Now), Description: "Encomendo, fatura do plano Profissional (mensal)",
	}
}

func provOneOff(t *testing.T, h ProviderHarness) {
	cus := provCustomer(t, h)
	in := provPaymentInput(h, cus)
	p := pmust(h.Provider.CreatePayment(t.Context(), in))
	if p.ID == "" || p.Status != appbilling.StatusPending || p.AmountCents != MonthlyCents || p.InstallmentID != "" ||
		p.SubscriptionID != "" || p.ExternalReference != PaymentRef || p.CustomerID != cus || p.InvoiceURL == "" || p.Method != "" {
		t.Fatalf("CreatePayment = %+v, want a pending single payment of %d for %s with its reference, a page and no method", p, MonthlyCents, cus)
	}
	if p.DueDate != in.DueDate {
		t.Errorf("DueDate = %v, want %v", p.DueDate, in.DueDate)
	}
	if got := pmust(h.Provider.GetPayment(t.Context(), p.ID)); got.ID != p.ID || got.Status != appbilling.StatusPending {
		t.Errorf("GetPayment = %+v", got)
	}
	found := pmust(h.Provider.PaymentsByReference(t.Context(), PaymentRef))
	if len(found) != 1 || found[0].ID != p.ID {
		t.Errorf("PaymentsByReference = %+v, want only %s", found, p.ID)
	}
	if none := pmust(h.Provider.PaymentsByReference(t.Context(), "01956b0c-0000-7000-8000-0000000000fe")); len(none) != 0 {
		t.Errorf("PaymentsByReference of an unused reference = %+v, want none", none)
	}
}

func provPaidMethods(t *testing.T, h ProviderHarness) {
	cus := provCustomer(t, h)
	for _, m := range []billing.Method{billing.MethodPix, billing.MethodBoleto, billing.MethodCard} {
		in := provPaymentInput(h, cus)
		in.ExternalReference = ""
		p := pmust(h.Provider.CreatePayment(t.Context(), in))
		h.Pay(t, p.ID, m)
		got := pmust(h.Provider.GetPayment(t.Context(), p.ID))
		if got.Status != appbilling.StatusPaid || got.Method != m || got.PaidAt.IsZero() {
			t.Errorf("paid by %s: %+v, want paid by that method with a paid date", m, got)
		}
	}
}

func provInstallmentInput(h ProviderHarness, cus string) appbilling.PaymentInput {
	return appbilling.PaymentInput{
		CustomerID: cus, ExternalReference: InstallmentRef, AmountCents: YearlyInstallmentsCents, Installments: Installments,
		CardInstallments: true, DueDate: billing.Today(h.Now), Description: "Encomendo, fatura do plano Profissional (anual)",
	}
}

func provNewInstallments(t *testing.T, h ProviderHarness) appbilling.ProviderPayment {
	t.Helper()
	return pmust(h.Provider.CreatePayment(t.Context(), provInstallmentInput(h, provCustomer(t, h))))
}

func provInstallments(t *testing.T, h ProviderHarness) {
	first := provNewInstallments(t, h)
	if first.InstallmentID == "" || first.Status != appbilling.StatusPending || first.AmountCents != FirstInstallmentCents ||
		first.ExternalReference != InstallmentRef {
		t.Fatalf("first installment = %+v, want a pending one of %d in an installment", first, FirstInstallmentCents)
	}
	all := pmust(h.Provider.PaymentsByReference(t.Context(), InstallmentRef))
	if len(all) != Installments {
		t.Fatalf("PaymentsByReference = %d payments, want %d", len(all), Installments)
	}
	var total int64
	for _, p := range all {
		total += p.AmountCents
		if p.InstallmentID != first.InstallmentID || p.Status != appbilling.StatusPending {
			t.Errorf("payment %+v, want pending in installment %s", p, first.InstallmentID)
		}
	}
	if total != YearlyInstallmentsCents {
		t.Errorf("the installments add up to %d, want %d", total, YearlyInstallmentsCents)
	}
	h.Pay(t, first.ID, billing.MethodCard)
	for _, p := range pmust(h.Provider.PaymentsByReference(t.Context(), InstallmentRef)) {
		if p.Status != appbilling.StatusPaid || p.Method != billing.MethodCard {
			t.Errorf("after paying the card: %+v, want paid by card", p)
		}
	}
}

func provCancel(t *testing.T, h ProviderHarness) {
	cus := provCustomer(t, h)
	p := pmust(h.Provider.CreatePayment(t.Context(), provPaymentInput(h, cus)))
	if err := h.Provider.CancelPayment(t.Context(), p.ID); err != nil {
		t.Fatalf("CancelPayment: %v", err)
	}
	if got := pmust(h.Provider.GetPayment(t.Context(), p.ID)); got.Status != appbilling.StatusDeleted {
		t.Errorf("a cancelled payment reads %+v, want deleted", got)
	}
	if err := h.Provider.CancelPayment(t.Context(), p.ID); !errors.Is(err, appbilling.ErrProviderNotFound) {
		t.Errorf("CancelPayment twice = %v, want ErrProviderNotFound the second time", err)
	}

	first := pmust(h.Provider.CreatePayment(t.Context(), provInstallmentInput(h, cus)))
	if err := h.Provider.CancelInstallment(t.Context(), first.InstallmentID); err != nil {
		t.Fatalf("CancelInstallment: %v", err)
	}
	for _, q := range pmust(h.Provider.PaymentsByReference(t.Context(), InstallmentRef)) {
		if q.Status != appbilling.StatusDeleted {
			t.Errorf("installment payment %+v is not deleted after CancelInstallment", q)
		}
	}
	if err := h.Provider.CancelInstallment(t.Context(), first.InstallmentID); !errors.Is(err, appbilling.ErrProviderNotFound) {
		t.Errorf("CancelInstallment twice = %v, want ErrProviderNotFound the second time", err)
	}

	paid := pmust(h.Provider.CreatePayment(t.Context(), func() appbilling.PaymentInput {
		in := provPaymentInput(h, cus)
		in.ExternalReference = ""
		return in
	}()))
	h.Pay(t, paid.ID, billing.MethodPix)
	if err := h.Provider.CancelPayment(t.Context(), paid.ID); !errors.Is(err, appbilling.ErrProviderRefused) {
		t.Errorf("CancelPayment of a paid payment = %v, want ErrProviderRefused", err)
	}
}

func provRefund(t *testing.T, h ProviderHarness) {
	cus := provCustomer(t, h)
	p := pmust(h.Provider.CreatePayment(t.Context(), provPaymentInput(h, cus)))
	if err := h.Provider.RefundPayment(t.Context(), p.ID); !errors.Is(err, appbilling.ErrProviderRefused) {
		t.Errorf("RefundPayment of an unpaid payment = %v, want ErrProviderRefused", err)
	}
	h.Pay(t, p.ID, billing.MethodPix)
	if err := h.Provider.RefundPayment(t.Context(), p.ID); err != nil {
		t.Fatalf("RefundPayment: %v", err)
	}
	if got := pmust(h.Provider.GetPayment(t.Context(), p.ID)); got.Status != appbilling.StatusRefunded {
		t.Errorf("a refunded payment reads %+v, want refunded", got)
	}

	first := pmust(h.Provider.CreatePayment(t.Context(), provInstallmentInput(h, cus)))
	h.Pay(t, first.ID, billing.MethodCard)
	if err := h.Provider.RefundInstallment(t.Context(), first.InstallmentID); err != nil {
		t.Fatalf("RefundInstallment: %v", err)
	}
	for _, q := range pmust(h.Provider.PaymentsByReference(t.Context(), InstallmentRef)) {
		if q.Status != appbilling.StatusRefunded {
			t.Errorf("installment payment %+v is not refunded", q)
		}
	}
}

func provOverdue(t *testing.T, h ProviderHarness) {
	cus := provCustomer(t, h)
	p := pmust(h.Provider.CreatePayment(t.Context(), provPaymentInput(h, cus)))
	h.Overdue(t, p.ID)
	if got := pmust(h.Provider.GetPayment(t.Context(), p.ID)); got.Status != appbilling.StatusOther {
		t.Errorf("an overdue payment reads %+v, want other", got)
	}
	h.Pay(t, p.ID, billing.MethodBoleto)
	if got := pmust(h.Provider.GetPayment(t.Context(), p.ID)); got.Status != appbilling.StatusPaid || got.Method != billing.MethodBoleto {
		t.Errorf("an overdue payment paid reads %+v, want paid by boleto", got)
	}
}

func provChargeback(t *testing.T, h ProviderHarness) {
	cus := provCustomer(t, h)
	for _, lost := range []bool{false, true} {
		in := provPaymentInput(h, cus)
		in.ExternalReference = ""
		p := pmust(h.Provider.CreatePayment(t.Context(), in))
		h.Pay(t, p.ID, billing.MethodCard)
		h.ChargeBack(t, p.ID, lost)
		got := pmust(h.Provider.GetPayment(t.Context(), p.ID))
		want := appbilling.StatusPaid
		if lost {
			want = appbilling.StatusChargedBack
		}
		if got.Status != want || got.Method != billing.MethodCard {
			t.Errorf("chargeback (lost %v): %+v, want status %q and the card method", lost, got, want)
		}
	}
}

func provRefusal(t *testing.T, h ProviderHarness) {
	cus := provCustomer(t, h)
	in := provPaymentInput(h, cus)
	in.AmountCents = tooLowCents
	_, err := h.Provider.CreatePayment(t.Context(), in)
	var refused *appbilling.RefusedError
	if !errors.Is(err, appbilling.ErrProviderRefused) || !errors.As(err, &refused) || len(refused.Reasons) == 0 {
		t.Fatalf("CreatePayment below the minimum = %v, want a refusal with its reasons", err)
	}
	if !strings.HasPrefix(refused.Message(), "O Asaas recusou estes dados: ") || !strings.Contains(strings.ToLower(refused.Message()), "valor") {
		t.Errorf("Message() = %q, want Asaas's reason about the value", refused.Message())
	}
	if strings.Contains(err.Error(), suiteDocument) {
		t.Errorf("the error shows a document: %v", err)
	}
}

func provCardRates(t *testing.T, h ProviderHarness) {
	rates, err := h.Provider.CardRates(t.Context())
	if !h.RatesAvailable {
		if !errors.Is(err, appbilling.ErrProviderUnsupported) {
			t.Fatalf("CardRates = %+v, %v; want ErrProviderUnsupported", rates, err)
		}
		return
	}
	if err != nil {
		t.Fatalf("CardRates: %v", err)
	}
	one, ok1 := rates.BasisPoints(1)
	six, ok6 := rates.BasisPoints(6)
	twelve, ok12 := rates.BasisPoints(Installments)
	if !ok1 || !ok6 || !ok12 || one <= 0 || six < one || twelve < six || rates.FixedCents() <= 0 {
		t.Errorf("CardRates = bands %+v, fixed %d; want rates that do not fall with the installments, and a fixed fee", rates.Bands(), rates.FixedCents())
	}
}

func provWebhook(t *testing.T, h ProviderHarness) {
	in := appbilling.WebhookInput{URL: suiteHookURL, Email: "ops@encomendo.com.br"}
	for range 2 {
		if err := h.Provider.EnsureWebhook(t.Context(), in); err != nil {
			t.Fatalf("EnsureWebhook: %v", err)
		}
	}
	hooks := h.Webhooks(t)
	if len(hooks) != 1 || hooks[0].URL != suiteHookURL || hooks[0].Token != h.WebhookToken {
		t.Fatalf("webhooks = %+v, want one at %s with the adapter's token", hooks, suiteHookURL)
	}
	for _, event := range []string{"PAYMENT_CONFIRMED", "PAYMENT_RECEIVED", "PAYMENT_OVERDUE", "PAYMENT_DELETED", "PAYMENT_REFUNDED", "PAYMENT_CHARGEBACK_DISPUTE"} {
		if !slices.Contains(hooks[0].Events, event) {
			t.Errorf("the webhook does not ask for %s: %v", event, hooks[0].Events)
		}
	}
}

func provNotFound(t *testing.T, h ProviderHarness) {
	if _, err := h.Provider.GetPayment(t.Context(), "pay_does_not_exist"); !errors.Is(err, appbilling.ErrProviderNotFound) {
		t.Errorf("GetPayment of an unknown id = %v, want ErrProviderNotFound", err)
	}
	if _, err := h.Provider.GetSubscription(t.Context(), "sub_does_not_exist"); !errors.Is(err, appbilling.ErrProviderNotFound) {
		t.Errorf("GetSubscription of an unknown id = %v, want ErrProviderNotFound", err)
	}
	if _, err := h.Provider.SubscriptionPayments(t.Context(), "sub_does_not_exist"); !errors.Is(err, appbilling.ErrProviderNotFound) {
		t.Errorf("SubscriptionPayments of an unknown id = %v, want ErrProviderNotFound", err)
	}
	if err := h.Provider.CancelPayment(t.Context(), "pay_does_not_exist"); !errors.Is(err, appbilling.ErrProviderNotFound) {
		t.Errorf("CancelPayment of an unknown id = %v, want ErrProviderNotFound", err)
	}
}
