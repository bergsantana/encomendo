package asaasfake_test

import (
	"errors"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"github.com/bergsantana/encomendo/backend/internal/adapter/asaas"
	"github.com/bergsantana/encomendo/backend/internal/adapter/asaas/asaasfake"
	appbilling "github.com/bergsantana/encomendo/backend/internal/app/billing"
	"github.com/bergsantana/encomendo/backend/internal/app/charge"
	"github.com/bergsantana/encomendo/backend/internal/domain/billing"
	domcustomer "github.com/bergsantana/encomendo/backend/internal/domain/customer"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

const hookToken = "parent-webhook-token-0123456789-abcdefgh"

// parent is the billing provider over a fresh fake, with a customer.
type parent struct {
	*env
	b        *asaas.Billing
	customer string
}

func newParent(t *testing.T, opts asaasfake.Options) parent {
	t.Helper()
	e := newEnv(t, opts)
	b, err := asaas.NewBilling(e.client, asaas.BillingConfig{WebhookToken: charge.NewSecret(hookToken)})
	if err != nil {
		t.Fatal(err)
	}
	doc, err := domcustomer.ParseDocument("document", "cpf", "52998224725")
	if err != nil {
		t.Fatal(err)
	}
	cus, err := b.CreateCustomer(t.Context(), appbilling.CustomerInput{ExternalReference: "sub-1", Name: "Moto Peças", Document: doc, Email: "ze@motopecas.com.br"})
	if err != nil {
		t.Fatal(err)
	}
	return parent{env: e, b: b, customer: cus}
}

func civil(t *testing.T, s string) shared.CivilDate {
	t.Helper()
	d, err := shared.ParseCivilDate(s)
	if err != nil {
		t.Fatal(err)
	}
	return d
}

func (p parent) subscribe(t *testing.T, due string, cycle billing.Cycle) string {
	t.Helper()
	id, err := p.b.CreateSubscription(t.Context(), appbilling.SubscriptionInput{
		CustomerID: p.customer, ExternalReference: "sub-1", Cycle: cycle, AmountCents: 9900, NextDueDate: civil(t, due), Description: "Encomendo, plano Profissional (mensal)",
	})
	if err != nil {
		t.Fatal(err)
	}
	return id
}

func TestFake_ParentCustomersKeepTheirReferenceAndNoNotifications(t *testing.T) {
	t.Parallel()
	p := newParent(t, asaasfake.Options{})
	got := p.fake.ParentCustomers()
	if len(got) != 1 || got[0].ID != p.customer || got[0].ExternalReference != "sub-1" || !got[0].NotificationDisabled || got[0].Email != "ze@motopecas.com.br" {
		t.Errorf("customers = %+v", got)
	}
	// The customer is the parent's: no subaccount sees it, nor can use it.
	acc, _ := account(t, p.env)
	if _, err := p.e().client.CreatePayment(t.Context(), acc.APIKey, input(p.customer, charge.MethodPix, 10000, 1, "")); !errors.Is(err, charge.ErrProviderRefused) {
		t.Errorf("a subaccount paying the parent's customer = %v, want a refusal", err)
	}
	if _, err := p.b.CreatePayment(t.Context(), appbilling.PaymentInput{CustomerID: "cus_nobody", AmountCents: 9900, Installments: 1}); !errors.Is(err, appbilling.ErrProviderRefused) {
		t.Errorf("a payment for an unknown customer = %v, want a refusal", err)
	}
}

func (p parent) e() *env { return p.env }

func TestFake_TheParentKeyIsTheParentAndAnUnknownKeyIsNobody(t *testing.T) {
	t.Parallel()
	p := newParent(t, asaasfake.Options{})
	for _, path := range []string{"/v3/subscriptions", "/v3/payments", "/v3/webhooks", "/v3/myAccount/fees"} {
		for key, want := range map[string]int{parentKey: http.StatusOK, "nope": http.StatusUnauthorized, "": http.StatusUnauthorized} {
			req, _ := http.NewRequestWithContext(t.Context(), http.MethodGet, p.srv.URL+path, nil)
			req.Header.Set("User-Agent", "test")
			req.Header.Set("access_token", key)
			resp, err := http.DefaultClient.Do(req)
			if err != nil {
				t.Fatal(err)
			}
			_ = resp.Body.Close()
			if resp.StatusCode != want {
				t.Errorf("GET %s with key %q = %d, want %d", path, key, resp.StatusCode, want)
			}
		}
	}
	// A subaccount may not register webhooks through the parent's API.
	acc, _ := account(t, p.env)
	req, _ := http.NewRequestWithContext(t.Context(), http.MethodGet, p.srv.URL+"/v3/webhooks", nil)
	req.Header.Set("User-Agent", "test")
	req.Header.Set("access_token", acc.APIKey.Reveal())
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusForbidden {
		t.Errorf("a subaccount reading /webhooks = %d, want 403", resp.StatusCode)
	}
}

func TestFake_SubscriptionsGeneratePaymentsOnDemand(t *testing.T) {
	t.Parallel()
	p := newParent(t, asaasfake.Options{})
	sub := p.subscribe(t, "2026-12-31", billing.CycleMonthly)
	if got, _ := p.b.SubscriptionPayments(t.Context(), sub); len(got) != 0 {
		t.Fatalf("a new subscription already has payments: %+v", got)
	}
	var due []string
	for range 3 {
		id, err := p.fake.GenerateNext(sub)
		if err != nil {
			t.Fatal(err)
		}
		pay, err := p.b.GetPayment(t.Context(), id)
		if err != nil || pay.SubscriptionID != sub || pay.AmountCents != 9900 || pay.Status != appbilling.StatusPending {
			t.Fatalf("generated payment = %+v, %v", pay, err)
		}
		due = append(due, pay.DueDate.String())
	}
	// A month with no 31st ends on its last day, and the next goes back to the 31st? No: it counts from the previous due date.
	if strings.Join(due, ",") != "2026-12-31,2027-01-31,2027-02-28" {
		t.Errorf("due dates = %v", due)
	}
	got, err := p.b.GetSubscription(t.Context(), sub)
	if err != nil || got.NextDueDate.String() != "2027-03-28" {
		t.Errorf("next due date = %v, %v; want 2027-03-28", got.NextDueDate, err)
	}
	if all, _ := p.b.SubscriptionPayments(t.Context(), sub); len(all) != 3 {
		t.Errorf("SubscriptionPayments = %d, want 3", len(all))
	}
	if _, err := p.fake.GenerateNext("sub_nobody"); !errors.Is(err, asaasfake.ErrNotFound) {
		t.Errorf("GenerateNext of an unknown subscription = %v", err)
	}
	// Each cycle moves the due date on by its own length.
	for _, c := range []struct {
		cycle billing.Cycle
		next  string
	}{{billing.CycleYearly, "2027-12-10"}, {billing.CycleMonthly, "2027-01-10"}} {
		s := p.subscribe(t, "2026-12-10", c.cycle)
		if _, err := p.fake.GenerateNext(s); err != nil {
			t.Fatal(err)
		}
		if got, _ := p.b.GetSubscription(t.Context(), s); got.NextDueDate.String() != c.next {
			t.Errorf("%s: next due date = %v, want %s", c.cycle, got.NextDueDate, c.next)
		}
	}
}

func TestFake_SubscriptionRules(t *testing.T) {
	t.Parallel()
	p := newParent(t, asaasfake.Options{})
	ok := appbilling.SubscriptionInput{CustomerID: p.customer, Cycle: billing.CycleMonthly, AmountCents: 9900, NextDueDate: civil(t, "2026-12-10")}
	bad := map[string]func(*appbilling.SubscriptionInput){
		"an unknown customer": func(in *appbilling.SubscriptionInput) { in.CustomerID = "cus_nobody" },
		"below the minimum":   func(in *appbilling.SubscriptionInput) { in.AmountCents = 200 },
		"a past due date":     func(in *appbilling.SubscriptionInput) { in.NextDueDate = civil(t, "2026-11-01") },
	}
	for name, mutate := range bad {
		in := ok
		mutate(&in)
		if _, err := p.b.CreateSubscription(t.Context(), in); !errors.Is(err, appbilling.ErrProviderRefused) {
			t.Errorf("%s: error = %v, want a refusal", name, err)
		}
	}
	id, err := p.b.CreateSubscription(t.Context(), ok)
	if err != nil {
		t.Fatal(err)
	}
	// Another account's subscription is not found, and the parent's is not the subaccount's.
	acc, _ := account(t, p.env)
	if _, err := p.e().client.GetPayment(t.Context(), acc.APIKey, id); !errors.Is(err, charge.ErrNotFound) {
		t.Errorf("subaccount reading a parent id = %v", err)
	}
	in := ok
	in.AmountCents = 200
	if err := p.b.UpdateSubscription(t.Context(), id, in); !errors.Is(err, appbilling.ErrProviderRefused) {
		t.Errorf("updating below the minimum = %v, want a refusal", err)
	}
}

func TestFake_UpdatingASubscriptionReachesItsPendingPaymentsOnly(t *testing.T) {
	t.Parallel()
	p := newParent(t, asaasfake.Options{})
	sub := p.subscribe(t, "2026-12-10", billing.CycleMonthly)
	pending, _ := p.fake.GenerateNext(sub)
	paid, _ := p.fake.GenerateNext(sub)
	if err := p.fake.PayWith(paid, "PIX"); err != nil {
		t.Fatal(err)
	}
	err := p.b.UpdateSubscription(t.Context(), sub, appbilling.SubscriptionInput{
		CustomerID: p.customer, Cycle: billing.CycleMonthly, AmountCents: 12900, NextDueDate: civil(t, "2027-02-10"), Description: "Encomendo, plano Empresarial",
	})
	if err != nil {
		t.Fatal(err)
	}
	if got, _ := p.b.GetPayment(t.Context(), pending); got.AmountCents != 12900 {
		t.Errorf("the pending payment = %+v, want the new value", got)
	}
	if got, _ := p.b.GetPayment(t.Context(), paid); got.AmountCents != 9900 {
		t.Errorf("the paid payment = %+v, want its old value", got)
	}
}

func TestFake_DeletingASubscriptionDeletesItsPendingPaymentsUnlessAsked(t *testing.T) {
	t.Parallel()
	for _, keep := range []bool{false, true} {
		p := newParent(t, asaasfake.Options{KeepPaymentsOnSubscriptionDelete: keep})
		sub := p.subscribe(t, "2026-12-10", billing.CycleMonthly)
		pending, _ := p.fake.GenerateNext(sub)
		paid, _ := p.fake.GenerateNext(sub)
		if err := p.fake.PayWith(paid, "PIX"); err != nil {
			t.Fatal(err)
		}
		if err := p.b.DeleteSubscription(t.Context(), sub); err != nil {
			t.Fatal(err)
		}
		gotPending, _ := p.b.GetPayment(t.Context(), pending)
		gotPaid, _ := p.b.GetPayment(t.Context(), paid)
		if wantDeleted := !keep; (gotPending.Status == appbilling.StatusDeleted) != wantDeleted {
			t.Errorf("keep=%v: the pending payment is %q", keep, gotPending.Status)
		}
		if gotPaid.Status != appbilling.StatusPaid {
			t.Errorf("keep=%v: the paid payment is %q, want paid", keep, gotPaid.Status)
		}
		if _, err := p.fake.GenerateNext(sub); !errors.Is(err, asaasfake.ErrNotFound) {
			t.Errorf("a deleted subscription still generates: %v", err)
		}
		if subs := p.fake.Subscriptions(); len(subs) != 1 || !subs[0].Deleted {
			t.Errorf("Subscriptions() = %+v", subs)
		}
	}
}

func TestFake_ParentWebhooksAreDeliveredWithTheirTokenAndOnlyTheEventsAskedFor(t *testing.T) {
	t.Parallel()
	p := newParent(t, asaasfake.Options{})
	if err := p.b.EnsureWebhook(t.Context(), appbilling.WebhookInput{URL: "https://api.encomendo.com.br/hook", Email: "ops@encomendo.com.br"}); err != nil {
		t.Fatal(err)
	}
	hooks := p.fake.ParentWebhooks()
	if len(hooks) != 1 || hooks[0].Token != hookToken || !hooks[0].Enabled || hooks[0].Email != "ops@encomendo.com.br" || len(hooks[0].Events) != len(asaas.BillingEvents()) {
		t.Fatalf("webhooks = %+v", hooks)
	}
	sub := p.subscribe(t, "2026-12-10", billing.CycleMonthly)
	id, _ := p.fake.GenerateNext(sub)
	if err := p.fake.PayWith(id, "CREDIT_CARD"); err != nil {
		t.Fatal(err)
	}
	if err := p.fake.Overdue(id); err == nil {
		t.Error("a paid payment went overdue")
	}
	if err := p.fake.Chargeback(id); err != nil {
		t.Fatal(err)
	}
	if err := p.fake.ChargebackLost(id); err != nil {
		t.Fatal(err)
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	var kinds []string
	for _, h := range p.hooks {
		if h.URL != "https://api.encomendo.com.br/hook" || h.Token != hookToken {
			t.Errorf("a delivery went to %q with token %q", h.URL, h.Token)
		}
		env, err := asaas.ParseBillingEnvelope(h.Body)
		if err != nil || env.CustomerID != p.customer {
			t.Errorf("delivery envelope = %+v, %v; want the parent's customer", env, err)
		}
		ev, err := asaas.ParseBillingWebhook(h.Body)
		if err != nil || ev.Kind != appbilling.WebhookPayment || ev.PaymentID != id {
			t.Errorf("billing parser on a delivery = %+v, %v", ev, err)
		}
		kinds = append(kinds, env.Type)
	}
	want := "PAYMENT_CREATED,PAYMENT_CONFIRMED,PAYMENT_CHARGEBACK_REQUESTED,PAYMENT_REFUNDED"
	if strings.Join(kinds, ",") != want {
		t.Errorf("events = %v, want %s", kinds, want)
	}
}

func TestFake_ParentWebhooksAreChecked(t *testing.T) {
	t.Parallel()
	p := newParent(t, asaasfake.Options{})
	weak, _ := asaas.NewBilling(p.client, asaas.BillingConfig{WebhookToken: charge.NewSecret(strings.Repeat("x", 31))})
	// The adapter refuses a short token before asking; the fake refuses it too when asked directly.
	if err := weak.EnsureWebhook(t.Context(), appbilling.WebhookInput{URL: "https://x/hook"}); err == nil {
		t.Error("a 31 character token was accepted by the adapter")
	}
	body := `{"name":"x","url":"ftp://x","enabled":true,"authToken":"` + strings.Repeat("x", 40) + `","events":[]}`
	for what, payload := range map[string]string{
		"a URL that is not http": body,
		"a short token":          `{"url":"https://x/hook","enabled":true,"authToken":"short"}`,
	} {
		req, _ := http.NewRequestWithContext(t.Context(), http.MethodPost, p.srv.URL+"/v3/webhooks", strings.NewReader(payload))
		req.Header.Set("User-Agent", "test")
		req.Header.Set("access_token", parentKey)
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		_ = resp.Body.Close()
		if resp.StatusCode != http.StatusBadRequest {
			t.Errorf("%s answered %d, want 400", what, resp.StatusCode)
		}
	}
	if len(p.fake.ParentWebhooks()) != 0 {
		t.Error("a refused webhook was kept")
	}
}

func TestFake_UndefinedPaymentsAreChosenOnTheInvoicePage(t *testing.T) {
	t.Parallel()
	p := newParent(t, asaasfake.Options{})
	noRedirect := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	newPay := func(n int) appbilling.ProviderPayment {
		in := appbilling.PaymentInput{CustomerID: p.customer, AmountCents: 80834, Installments: n, DueDate: civil(t, "2026-12-02")}
		pay, err := p.b.CreatePayment(t.Context(), in)
		if err != nil {
			t.Fatal(err)
		}
		return pay
	}
	one := newPay(1)
	page := get(t, one.InvoiceURL)
	for _, want := range []string{"Pagar com Pix (fake)", "Pagar com boleto (fake)", "Pagar com cartão (fake)", "R$ 808,34"} {
		if !strings.Contains(page, want) {
			t.Errorf("the UNDEFINED invoice page lacks %q:\n%s", want, page)
		}
	}
	if r := postForm(t, noRedirect, one.InvoiceURL+"/pay", url.Values{"method": {"BOLETO"}}); r.Status != http.StatusSeeOther {
		t.Fatalf("paying by boleto answered %d", r.Status)
	}
	got, _ := p.b.GetPayment(t.Context(), one.ID)
	if got.Status != appbilling.StatusPaid || got.Method != billing.MethodBoleto {
		t.Errorf("after choosing boleto: %+v", got)
	}
	if !strings.Contains(get(t, one.InvoiceURL), "Pagamento recebido") {
		t.Error("a paid invoice page does not say so")
	}
	// No pick pays by Pix; a card payment cannot be paid by Pix.
	two := newPay(1)
	if err := p.fake.Pay(two.ID); err != nil {
		t.Fatal(err)
	}
	if got, _ := p.b.GetPayment(t.Context(), two.ID); got.Method != billing.MethodPix {
		t.Errorf("an unchosen method paid by %q, want pix", got.Method)
	}
	three := newPay(1)
	if err := p.fake.PayWith(three.ID, "CREDIT_CARD"); err != nil {
		t.Fatal(err)
	}
	if err := p.fake.PayWith(three.ID, "PIX"); err == nil {
		t.Error("a paid payment was paid again")
	}

	// A card in 12x: the page names the installments, and paying pays all.
	card, err := p.b.CreatePayment(t.Context(), appbilling.PaymentInput{CustomerID: p.customer, AmountCents: 80834, Installments: 12, CardInstallments: true, DueDate: civil(t, "2026-12-02")})
	if err != nil {
		t.Fatal(err)
	}
	if page := get(t, card.InvoiceURL); !strings.Contains(page, "em 12x de R$ 67,36") || strings.Contains(page, "Pix") {
		t.Errorf("the installments page = %s", page)
	}
	if err := p.fake.PayWith(card.ID, "PIX"); err == nil {
		t.Error("a card installment was paid by Pix")
	}
	if r := postForm(t, noRedirect, card.InvoiceURL+"/pay", nil); r.Status != http.StatusSeeOther {
		t.Fatalf("paying the card answered %d", r.Status)
	}
	if got, _ := p.b.GetPayment(t.Context(), card.ID); got.Status != appbilling.StatusPaid || got.Method != billing.MethodCard {
		t.Errorf("after paying the card in 12x: %+v", got)
	}
}

func TestFake_DevPageListsSubscriptionsAndGeneratesInvoices(t *testing.T) {
	t.Parallel()
	p := newParent(t, asaasfake.Options{})
	sub := p.subscribe(t, "2026-12-10", billing.CycleMonthly)
	if err := p.b.EnsureWebhook(t.Context(), appbilling.WebhookInput{URL: "https://api.encomendo.com.br/hook"}); err != nil {
		t.Fatal(err)
	}
	page := get(t, p.srv.URL+"/dev")
	for _, want := range []string{"Assinaturas", sub, "Gerar próxima fatura", "MONTHLY", "R$ 99,00", "2026-12-10", "https://api.encomendo.com.br/hook"} {
		if !strings.Contains(page, want) {
			t.Errorf("/dev lacks %q", want)
		}
	}
	noRedirect := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	if r := postForm(t, noRedirect, p.srv.URL+"/dev/subscriptions/"+sub+"/generate", nil); r.Status != http.StatusSeeOther || r.Location != "/dev" {
		t.Fatalf("Gerar próxima fatura answered %d to %q", r.Status, r.Location)
	}
	list, err := p.b.SubscriptionPayments(t.Context(), sub)
	if err != nil || len(list) != 1 {
		t.Fatalf("after Gerar próxima fatura: %+v, %v", list, err)
	}
	page = get(t, p.srv.URL+"/dev")
	for _, want := range []string{list[0].ID, "assinatura <code>" + sub, "Vencer", "Pagar com boleto", "Perder a contestação"} {
		if !strings.Contains(page, want) {
			t.Errorf("/dev lacks %q after the invoice is generated", want)
		}
	}
	if r := postForm(t, noRedirect, p.srv.URL+"/dev/subscriptions/sub_nobody/generate", nil); r.Status != http.StatusBadRequest {
		t.Errorf("generating for an unknown subscription answered %d", r.Status)
	}
	for action, status := range map[string]string{"overdue": "OVERDUE"} {
		postForm(t, noRedirect, p.srv.URL+"/dev/payments/"+list[0].ID+"/"+action, nil)
		if got := get(t, p.srv.URL+"/dev"); !strings.Contains(got, status) {
			t.Errorf("after %s the page lacks %s", action, status)
		}
	}
	postForm(t, noRedirect, p.srv.URL+"/dev/payments/"+list[0].ID+"/pay-card", nil)
	postForm(t, noRedirect, p.srv.URL+"/dev/payments/"+list[0].ID+"/chargeback-lost", nil)
	if got, _ := p.b.GetPayment(t.Context(), list[0].ID); got.Status != appbilling.StatusChargedBack || got.Method != billing.MethodCard {
		t.Errorf("after pay-card and chargeback-lost: %+v", got)
	}
	for _, action := range []string{"pay-pix", "pay-boleto", "overdue", "chargeback-lost"} {
		if r := postForm(t, noRedirect, p.srv.URL+"/dev/payments/pay_nobody/"+action, nil); r.Status != http.StatusBadRequest {
			t.Errorf("%s of an unknown payment answered %d", action, r.Status)
		}
	}
}

func TestFake_ADeletedPaymentIsGone(t *testing.T) {
	t.Parallel()
	p := newParent(t, asaasfake.Options{})
	pay, err := p.b.CreatePayment(t.Context(), appbilling.PaymentInput{CustomerID: p.customer, AmountCents: 9900, Installments: 1, DueDate: civil(t, "2026-12-02")})
	if err != nil {
		t.Fatal(err)
	}
	if err := p.b.CancelPayment(t.Context(), pay.ID); err != nil {
		t.Fatal(err)
	}
	if err := p.b.CancelPayment(t.Context(), pay.ID); !errors.Is(err, appbilling.ErrProviderNotFound) {
		t.Errorf("deleting a deleted payment = %v, want not found", err)
	}
	if err := p.fake.Overdue(pay.ID); err == nil {
		t.Error("a deleted payment went overdue")
	}
	if err := p.fake.ChargebackLost(pay.ID); err == nil {
		t.Error("an unpaid payment lost a chargeback")
	}
	if err := p.fake.ChargebackLost("pay_nobody"); !errors.Is(err, asaasfake.ErrNotFound) {
		t.Errorf("an unknown payment lost a chargeback: %v", err)
	}
}
