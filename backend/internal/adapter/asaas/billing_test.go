package asaas_test

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/bergsantana/encomendo/backend/internal/adapter/asaas"
	appbilling "github.com/bergsantana/encomendo/backend/internal/app/billing"
	"github.com/bergsantana/encomendo/backend/internal/app/charge"
	"github.com/bergsantana/encomendo/backend/internal/domain/billing"
	domcustomer "github.com/bergsantana/encomendo/backend/internal/domain/customer"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

func day(t testing.TB, s string) shared.CivilDate {
	t.Helper()
	d, err := shared.ParseCivilDate(s)
	if err != nil {
		t.Fatal(err)
	}
	return d
}

func billingCustomer(t testing.TB) appbilling.CustomerInput {
	t.Helper()
	doc, err := domcustomer.ParseDocument("document", "cpf", "529.982.247-25")
	if err != nil {
		t.Fatal(err)
	}
	return appbilling.CustomerInput{ExternalReference: "sub-1", Name: "Moto Peças do Zé", Document: doc, Email: "ze@motopecas.com.br"}
}

// inline serves one canned answer to every call and counts the calls.
func inline(t testing.TB, status int, body string) (*asaas.Billing, *atomic.Int32) {
	t.Helper()
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		calls.Add(1)
		write(w, status, []byte(body))
	}))
	t.Cleanup(srv.Close)
	c, err := asaas.New(asaas.Config{BaseURL: srv.URL + "/v3", ParentKey: charge.NewSecret(parentKey), RetryDelay: func(int) time.Duration { return 0 }})
	if err != nil {
		t.Fatal(err)
	}
	b, err := asaas.NewBilling(c, asaas.BillingConfig{WebhookToken: charge.NewSecret(billingHookToken)})
	if err != nil {
		t.Fatal(err)
	}
	return b, &calls
}

func TestNewBilling_NeedsAClientAndTheParentKey(t *testing.T) {
	t.Parallel()
	if _, err := asaas.NewBilling(nil, asaas.BillingConfig{}); err == nil {
		t.Error("NewBilling(nil) succeeded")
	}
	c, err := asaas.New(asaas.Config{BaseURL: "https://api-sandbox.asaas.com/v3"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := asaas.NewBilling(c, asaas.BillingConfig{}); err == nil {
		t.Error("NewBilling without a parent key succeeded")
	}
}

func TestBilling_CustomersAreSentWithoutNotificationsAndWithTheSubscriptionId(t *testing.T) {
	t.Parallel()
	f := newBillingFixtures(t)
	b := f.billing(t)
	id, err := b.CreateCustomer(t.Context(), billingCustomer(t))
	if err != nil || id == "" {
		t.Fatalf("CreateCustomer = %q, %v", id, err)
	}
	req := f.last("POST", "/v3/customers")
	body := req.json(t)
	if body["externalReference"] != "sub-1" || body["notificationDisabled"] != true || body["cpfCnpj"] != "52998224725" ||
		body["name"] != "Moto Peças do Zé" || body["email"] != "ze@motopecas.com.br" {
		t.Errorf("customer body = %v", body)
	}
	if req.Header.Get("access_token") != parentKey || req.Header.Get("User-Agent") != asaas.UserAgent {
		t.Errorf("headers = %v, want the parent key and the user agent", req.Header)
	}
	if err := b.UpdateCustomer(t.Context(), id, billingCustomer(t)); err != nil {
		t.Fatal(err)
	}
	if put := f.last("PUT", "/v3/customers/"+id).json(t); put["notificationDisabled"] != true || put["externalReference"] != "sub-1" {
		t.Errorf("update body = %v", put)
	}
}

func TestBilling_SubscriptionsAreUndefinedAndCarryTheirReference(t *testing.T) {
	t.Parallel()
	for cycle, word := range map[billing.Cycle]string{billing.CycleMonthly: "MONTHLY", billing.CycleYearly: "YEARLY"} {
		f := newBillingFixtures(t)
		b := f.billing(t)
		in := appbilling.SubscriptionInput{
			CustomerID: "cus_1", ExternalReference: "sub-1", Cycle: cycle, AmountCents: 80000,
			NextDueDate: day(t, "2026-12-10"), Description: "Encomendo, plano Profissional",
		}
		if _, err := b.CreateSubscription(t.Context(), in); err != nil {
			t.Fatal(err)
		}
		body := f.last("POST", "/v3/subscriptions").json(t)
		want := map[string]any{
			"customer": "cus_1", "billingType": "UNDEFINED", "cycle": word, "value": json.Number("800.00"), "nextDueDate": "2026-12-10",
			"description": "Encomendo, plano Profissional", "externalReference": "sub-1",
		}
		for k, v := range want {
			if k == "value" {
				v = 800.0
			}
			if body[k] != v {
				t.Errorf("%s: %s = %v, want %v", word, k, body[k], v)
			}
		}
	}
}

func TestBilling_UpdatingASubscriptionUpdatesItsPendingPayments(t *testing.T) {
	t.Parallel()
	f := newBillingFixtures(t)
	b := f.billing(t)
	in := appbilling.SubscriptionInput{CustomerID: "cus_1", ExternalReference: "sub-1", Cycle: billing.CycleMonthly, AmountCents: 9900, NextDueDate: day(t, "2026-12-10")}
	id, err := b.CreateSubscription(t.Context(), in)
	if err != nil {
		t.Fatal(err)
	}
	in.AmountCents = 12900
	if err := b.UpdateSubscription(t.Context(), id, in); err != nil {
		t.Fatal(err)
	}
	body := f.last("PUT", "/v3/subscriptions/"+id).json(t)
	if body["updatePendingPayments"] != true || body["value"] != 129.0 || body["cycle"] != "MONTHLY" || body["nextDueDate"] != "2026-12-10" {
		t.Errorf("update body = %v", body)
	}
	if _, ok := body["customer"]; ok {
		t.Errorf("an update must not move the subscription to another customer: %v", body)
	}
	if _, err := b.CreateSubscription(t.Context(), appbilling.SubscriptionInput{Cycle: "weekly", NextDueDate: day(t, "2026-12-10")}); err == nil {
		t.Error("an unknown cycle was sent")
	}
	if _, err := b.CreateSubscription(t.Context(), appbilling.SubscriptionInput{Cycle: billing.CycleMonthly}); err == nil {
		t.Error("a subscription with no due date was sent")
	}
}

// What Asaas answers for a subscription that is gone, or whose reference
// someone else holds, must never read as ours.
func TestBilling_FindAndGetSubscriptionAnswers(t *testing.T) {
	t.Parallel()
	tests := map[string]struct {
		status int
		body   string
		find   bool // call FindSubscription, else GetSubscription
		want   error
	}{
		"found":                    {200, string(fixture(t, "billing_subscriptions.json")), true, nil},
		"the filter was ignored":   {200, string(fixture(t, "billing_subscriptions_other_reference.json")), true, appbilling.ErrProviderNotFound},
		"only an inactive one":     {200, string(fixture(t, "billing_subscriptions_inactive.json")), true, appbilling.ErrProviderNotFound},
		"none":                     {200, string(fixture(t, "billing_subscriptions_empty.json")), true, appbilling.ErrProviderNotFound},
		"read":                     {200, string(fixture(t, "billing_subscription.json")), false, nil},
		"read, deleted flag":       {200, string(fixture(t, "billing_subscription_deleted.json")), false, appbilling.ErrProviderNotFound},
		"read, 404":                {404, `{}`, false, appbilling.ErrProviderNotFound},
		"read, no id":              {200, `{"status":"ACTIVE"}`, false, appbilling.ErrProviderUnavailable},
		"read, a date that is not": {200, `{"id":"sub_1","nextDueDate":"soon","value":1}`, false, appbilling.ErrProviderUnavailable},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			b, _ := inline(t, tt.status, tt.body)
			var got appbilling.ProviderSubscription
			var err error
			if tt.find {
				got, err = b.FindSubscription(t.Context(), "01956b0c-0000-7000-8000-00000000a001")
			} else {
				got, err = b.GetSubscription(t.Context(), "sub_vgcqnnmf2l4cfbft")
			}
			if !errors.Is(err, tt.want) || (tt.want == nil && err != nil) {
				t.Fatalf("error = %v, want %v", err, tt.want)
			}
			if tt.want == nil && (got.ID != "sub_vgcqnnmf2l4cfbft" || got.Cycle != billing.CycleMonthly || got.AmountCents != 9900 || got.NextDueDate != day(t, "2026-12-10")) {
				t.Errorf("subscription = %+v", got)
			}
		})
	}
	b, _ := inline(t, 200, `{}`)
	if _, err := b.FindSubscription(t.Context(), ""); err == nil {
		t.Error("an empty reference was looked up")
	}
}

func TestBilling_DeletingASubscription(t *testing.T) {
	t.Parallel()
	f := newBillingFixtures(t)
	b := f.billing(t)
	id, err := b.CreateSubscription(t.Context(), appbilling.SubscriptionInput{CustomerID: "c", Cycle: billing.CycleMonthly, AmountCents: 9900, NextDueDate: day(t, "2026-12-10")})
	if err != nil {
		t.Fatal(err)
	}
	if err := b.DeleteSubscription(t.Context(), id); err != nil {
		t.Fatal(err)
	}
	if f.count("DELETE", "/v3/subscriptions/"+id) != 1 {
		t.Error("the subscription was not deleted with DELETE /subscriptions/{id}")
	}
	// Asaas saying "deleted: false" is a refusal, not a success.
	refusing, _ := inline(t, 200, `{"deleted":false,"id":"sub_1"}`)
	if err := refusing.DeleteSubscription(t.Context(), "sub_1"); !errors.Is(err, appbilling.ErrProviderRefused) {
		t.Errorf("deleted false = %v, want ErrProviderRefused", err)
	}
}

func TestBilling_PaymentsOnAsaasPageAreUndefinedWithTheirReference(t *testing.T) {
	t.Parallel()
	f := newBillingFixtures(t)
	b := f.billing(t)
	_, err := b.CreatePayment(t.Context(), appbilling.PaymentInput{
		CustomerID: "cus_1", ExternalReference: "pay-1", AmountCents: 9900, Installments: 1,
		DueDate: day(t, "2026-12-02"), Description: "Encomendo, fatura",
	})
	if err != nil {
		t.Fatal(err)
	}
	body := f.last("POST", "/v3/payments").json(t)
	if body["billingType"] != "UNDEFINED" || body["value"] != 99.0 || body["externalReference"] != "pay-1" || body["dueDate"] != "2026-12-02" || body["customer"] != "cus_1" {
		t.Errorf("payment body = %v", body)
	}
	for _, k := range []string{"installmentCount", "totalValue", "split", "callback"} {
		if _, ok := body[k]; ok {
			t.Errorf("a payment on Asaas's page sends %s: %v", k, body)
		}
	}
}

func TestBilling_CardInstallmentsSendTheCountAndTheTotal(t *testing.T) {
	t.Parallel()
	f := newBillingFixtures(t)
	b := f.billing(t)
	first, err := b.CreatePayment(t.Context(), appbilling.PaymentInput{
		CustomerID: "cus_1", ExternalReference: "pay-2", AmountCents: 80834, Installments: 12, CardInstallments: true, DueDate: day(t, "2026-12-02"),
	})
	if err != nil {
		t.Fatal(err)
	}
	body := f.last("POST", "/v3/payments").json(t)
	if body["billingType"] != "CREDIT_CARD" || body["installmentCount"] != 12.0 || body["totalValue"] != 808.34 {
		t.Errorf("installments body = %v", body)
	}
	if _, ok := body["value"]; ok {
		t.Errorf("installments send a value: %v", body)
	}
	if first.InstallmentID == "" || first.AmountCents != 6736 {
		t.Errorf("first = %+v", first)
	}
	// A card in 1x is a CREDIT_CARD payment with a value.
	if _, err := b.CreatePayment(t.Context(), appbilling.PaymentInput{CustomerID: "cus_1", AmountCents: 9900, Installments: 1, CardInstallments: true, DueDate: day(t, "2026-12-02")}); err != nil {
		t.Fatal(err)
	}
	if one := f.last("POST", "/v3/payments").json(t); one["billingType"] != "CREDIT_CARD" || one["value"] != 99.0 || one["installmentCount"] != nil {
		t.Errorf("card in 1x body = %v", one)
	}
}

func TestBilling_APastDueDateIsToday(t *testing.T) {
	t.Parallel()
	f := newBillingFixtures(t)
	b := f.billing(t)
	for _, due := range []shared.CivilDate{{}, day(t, "2026-11-01")} {
		if _, err := b.CreatePayment(t.Context(), appbilling.PaymentInput{CustomerID: "c", AmountCents: 9900, Installments: 1, DueDate: due}); err != nil {
			t.Fatal(err)
		}
		if got := f.last("POST", "/v3/payments").json(t)["dueDate"]; got != "2026-12-02" {
			t.Errorf("due %v sent %v, want today 2026-12-02", due, got)
		}
	}
}

func TestBilling_RefusesWhatCannotBePaid(t *testing.T) {
	t.Parallel()
	b := newBillingFixtures(t).billing(t)
	for name, in := range map[string]appbilling.PaymentInput{
		"13 installments":         {CustomerID: "c", AmountCents: 9900, Installments: 13, CardInstallments: true},
		"installments off a card": {CustomerID: "c", AmountCents: 9900, Installments: 3},
	} {
		if _, err := b.CreatePayment(t.Context(), in); err == nil {
			t.Errorf("%s was sent", name)
		}
	}
}

func TestBilling_PaymentsByReferenceReadsEveryPageAndOnlyItsOwn(t *testing.T) {
	t.Parallel()
	var offsets []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		offsets = append(offsets, r.URL.Query().Get("offset")+"/"+r.URL.Query().Get("limit")+"/"+r.URL.Query().Get("externalReference"))
		if r.URL.Query().Get("offset") == "0" {
			write(w, 200, []byte(`{"hasMore":true,"data":[{"id":"pay_b","dueDate":"2026-12-02","externalReference":"ref","value":10},{"id":"pay_x","dueDate":"2026-12-02","externalReference":"other","value":10}]}`))
			return
		}
		write(w, 200, []byte(`{"hasMore":false,"data":[{"id":"pay_a","dueDate":"2026-11-02","externalReference":"ref","value":10.5}]}`))
	}))
	defer srv.Close()
	c, _ := asaas.New(asaas.Config{BaseURL: srv.URL + "/v3", ParentKey: charge.NewSecret(parentKey)})
	b, _ := asaas.NewBilling(c, asaas.BillingConfig{})
	got, err := b.PaymentsByReference(t.Context(), "ref")
	if err != nil || len(got) != 2 || got[0].ID != "pay_a" || got[1].ID != "pay_b" || got[0].AmountCents != 1050 {
		t.Fatalf("payments = %+v, %v; want pay_a then pay_b, none of the other reference", got, err)
	}
	if strings.Join(offsets, ",") != "0/100/ref,100/100/ref" {
		t.Errorf("pages asked = %v", offsets)
	}
	if _, err := b.PaymentsByReference(t.Context(), ""); err == nil {
		t.Error("an empty reference was looked up")
	}
}

func TestBilling_CancelsAndRefundsTheRightPaths(t *testing.T) {
	t.Parallel()
	f := newBillingFixtures(t)
	b := f.billing(t)
	first, err := b.CreatePayment(t.Context(), appbilling.PaymentInput{CustomerID: "c", ExternalReference: "r", AmountCents: 80834, Installments: 12, CardInstallments: true})
	if err != nil {
		t.Fatal(err)
	}
	f.pay(first.ID, billing.MethodCard)
	if err := b.RefundInstallment(t.Context(), first.InstallmentID); err != nil {
		t.Fatal(err)
	}
	if body := f.last("POST", "/v3/installments/"+first.InstallmentID+"/refund").json(t); len(body) != 0 {
		t.Errorf("a full installment refund sends %v, want an empty body", body)
	}
	one, _ := b.CreatePayment(t.Context(), appbilling.PaymentInput{CustomerID: "c", AmountCents: 9900, Installments: 1})
	f.pay(one.ID, billing.MethodPix)
	if err := b.RefundPayment(t.Context(), one.ID); err != nil {
		t.Fatal(err)
	}
	if body := f.last("POST", "/v3/payments/"+one.ID+"/refund").json(t); len(body) != 0 {
		t.Errorf("a full refund sends %v, want an empty body", body)
	}
	other, _ := b.CreatePayment(t.Context(), appbilling.PaymentInput{CustomerID: "c", AmountCents: 9900, Installments: 1})
	if err := b.CancelPayment(t.Context(), other.ID); err != nil {
		t.Fatal(err)
	}
	if f.count("DELETE", "/v3/payments/"+other.ID) != 1 {
		t.Error("CancelPayment did not DELETE /payments/{id}")
	}
	inst, _ := b.CreatePayment(t.Context(), appbilling.PaymentInput{CustomerID: "c", ExternalReference: "r2", AmountCents: 80834, Installments: 12, CardInstallments: true})
	if err := b.CancelInstallment(t.Context(), inst.InstallmentID); err != nil {
		t.Fatal(err)
	}
	if f.count("DELETE", "/v3/installments/"+inst.InstallmentID+"/payments") != 1 {
		t.Error("CancelInstallment did not DELETE /installments/{id}/payments")
	}
}

// The status and method mapping, for every shape the fixtures hold.
func TestBilling_PaymentStatusAndMethod(t *testing.T) {
	t.Parallel()
	tests := map[string]struct {
		status appbilling.PaymentStatus
		method billing.Method
	}{
		"billing_payment_undefined_pending":    {appbilling.StatusPending, ""},
		"billing_payment_pix_received":         {appbilling.StatusPaid, billing.MethodPix},
		"billing_payment_boleto_received":      {appbilling.StatusPaid, billing.MethodBoleto},
		"billing_payment_card_confirmed":       {appbilling.StatusPaid, billing.MethodCard},
		"billing_payment_debit_confirmed":      {appbilling.StatusPaid, billing.MethodCard},
		"billing_payment_overdue":              {appbilling.StatusOther, ""},
		"billing_payment_deleted":              {appbilling.StatusDeleted, ""},
		"billing_payment_refunded":             {appbilling.StatusRefunded, billing.MethodPix},
		"billing_payment_refund_in_progress":   {appbilling.StatusOther, ""},
		"billing_payment_chargeback_requested": {appbilling.StatusPaid, billing.MethodCard},
		"billing_payment_chargeback_dispute":   {appbilling.StatusPaid, billing.MethodCard},
		"billing_payment_chargeback_reversal":  {appbilling.StatusPaid, billing.MethodCard},
		"billing_payment_chargeback_lost":      {appbilling.StatusChargedBack, billing.MethodCard},
		"billing_payment_chargeback_unfought":  {appbilling.StatusChargedBack, billing.MethodCard},
		"billing_payment_subscription_pending": {appbilling.StatusPending, ""},
		"billing_installment_pending":          {appbilling.StatusPending, ""},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			b, _ := inline(t, 200, string(fixture(t, name+".json")))
			got, err := b.GetPayment(t.Context(), "pay_1")
			if err != nil {
				t.Fatal(err)
			}
			if got.Status != tt.status || got.Method != tt.method {
				t.Errorf("status %q method %q, want %q and %q", got.Status, got.Method, tt.status, tt.method)
			}
			if strings.HasSuffix(name, "pix_received") && (got.PaidAt.IsZero() || got.AmountCents != 9900 || got.DueDate != day(t, "2026-12-02") || got.ExternalReference == "") {
				t.Errorf("payment = %+v, want its amount, due date, paid date and reference", got)
			}
		})
	}
	b, _ := inline(t, 200, string(fixture(t, "billing_payment_subscription_pending.json")))
	if got, _ := b.GetPayment(t.Context(), "pay_1"); got.SubscriptionID != "sub_vgcqnnmf2l4cfbft" || got.CustomerID == "" || got.InvoiceURL == "" {
		t.Errorf("subscription payment = %+v", got)
	}
}

func TestBilling_UnreadablePaymentsAreAnOutage(t *testing.T) {
	t.Parallel()
	for name, body := range map[string]string{
		"no id":        `{"status":"PENDING"}`,
		"a bad date":   `{"id":"pay_1","dueDate":"2026-13-45"}`,
		"a bad paid":   `{"id":"pay_1","dueDate":"2026-12-02","paymentDate":"yesterday"}`,
		"a bad amount": `{"id":"pay_1","dueDate":"2026-12-02","value":"lots"}`,
	} {
		b, _ := inline(t, 200, body)
		if _, err := b.GetPayment(t.Context(), "pay_1"); !errors.Is(err, appbilling.ErrProviderUnavailable) {
			t.Errorf("%s: error = %v, want ErrProviderUnavailable", name, err)
		}
	}
	b, _ := inline(t, 200, `{}`)
	if _, err := b.CreateCustomer(t.Context(), billingCustomer(t)); !errors.Is(err, appbilling.ErrProviderUnavailable) {
		t.Errorf("a customer with no id = %v, want ErrProviderUnavailable", err)
	}
}

func TestBilling_ErrorsMapToThePortsSentinels(t *testing.T) {
	t.Parallel()
	tests := map[string]struct {
		status int
		body   string
		want   error
	}{
		"400":                    {400, `{"errors":[{"code":"invalid_value","description":"Valor inválido"}]}`, appbilling.ErrProviderRefused},
		"400, no body":           {400, `<html>`, appbilling.ErrProviderRefused},
		"401, a key Asaas drops": {401, `{"errors":[{"code":"invalid_access_token","description":"x"}]}`, appbilling.ErrProviderUnavailable},
		"403":                    {403, `{}`, appbilling.ErrProviderUnavailable},
		"404":                    {404, `{}`, appbilling.ErrProviderNotFound},
		"429":                    {429, `{}`, appbilling.ErrProviderUnavailable},
		"500":                    {500, `oops`, appbilling.ErrProviderUnavailable},
		"a 200 that is no JSON":  {200, `<html>maintenance</html>`, appbilling.ErrProviderUnavailable},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			b, _ := inline(t, tt.status, tt.body)
			_, err := b.GetPayment(t.Context(), "pay_1")
			if !errors.Is(err, tt.want) {
				t.Fatalf("error = %v, want %v", err, tt.want)
			}
			if errors.Is(err, appbilling.ErrProviderNotFound) && !errors.Is(err, shared.ErrNotFound) {
				t.Errorf("not found should match shared.ErrNotFound: %v", err)
			}
			if errors.Is(err, appbilling.ErrProviderUnavailable) && !errors.Is(err, shared.ErrUnavailable) {
				t.Errorf("unavailable should match shared.ErrUnavailable: %v", err)
			}
			var refused *appbilling.RefusedError
			if errors.Is(err, appbilling.ErrProviderRefused) != errors.As(err, &refused) {
				t.Errorf("a refusal must be a *RefusedError: %v", err)
			}
		})
	}
}

func TestBilling_ARefusalNeverCarriesADocumentOrAKey(t *testing.T) {
	t.Parallel()
	b, _ := inline(t, 400, string(fixture(t, "billing_error_document.json")))
	_, err := b.CreateCustomer(t.Context(), billingCustomer(t))
	var refused *appbilling.RefusedError
	if !errors.As(err, &refused) || len(refused.Reasons) != 1 {
		t.Fatalf("error = %v, want a refusal with one reason", err)
	}
	for _, shown := range []string{err.Error(), refused.Message(), strings.Join(refused.Reasons, " ")} {
		if strings.Contains(shown, "529.982.247-25") || strings.Contains(shown, "52998224725") || strings.Contains(shown, parentKey) {
			t.Errorf("a secret leaked: %q", shown)
		}
	}
	if refused.Message() != "O Asaas recusou estes dados: O CPF/CNPJ […] informado é inválido." {
		t.Errorf("Message() = %q", refused.Message())
	}
}

func TestBilling_ReadsAreRetriedAndWritesAreNot(t *testing.T) {
	t.Parallel()
	var gets, posts atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet {
			if gets.Add(1) < 3 {
				write(w, 503, []byte(`{}`))
				return
			}
			write(w, 200, fixture(t, "billing_payment_undefined_pending.json"))
			return
		}
		posts.Add(1)
		write(w, 503, []byte(`{}`))
	}))
	defer srv.Close()
	c, _ := asaas.New(asaas.Config{BaseURL: srv.URL + "/v3", ParentKey: charge.NewSecret(parentKey), RetryDelay: func(int) time.Duration { return 0 }})
	b, _ := asaas.NewBilling(c, asaas.BillingConfig{})
	if _, err := b.GetPayment(t.Context(), "pay_1"); err != nil || gets.Load() != 3 {
		t.Errorf("GetPayment = %v after %d attempts, want success on the third", err, gets.Load())
	}
	_, err := b.CreatePayment(t.Context(), appbilling.PaymentInput{CustomerID: "c", AmountCents: 9900, Installments: 1})
	if !errors.Is(err, appbilling.ErrProviderUnavailable) || posts.Load() != 1 {
		t.Errorf("CreatePayment = %v after %d attempts, want an outage after one", err, posts.Load())
	}
	if _, err := b.CreateSubscription(t.Context(), appbilling.SubscriptionInput{Cycle: billing.CycleMonthly, NextDueDate: day(t, "2026-12-10")}); !errors.Is(err, appbilling.ErrProviderUnavailable) || posts.Load() != 2 {
		t.Errorf("CreateSubscription = %v after %d posts, want one try", err, posts.Load())
	}
}

func TestBilling_CardRatesReuseTheParentFees(t *testing.T) {
	t.Parallel()
	f := newBillingFixtures(t)
	rates, err := f.billing(t).CardRates(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	// fees.json has a discount that expired in 2019: the normal rates apply.
	one, _ := rates.BasisPoints(1)
	six, _ := rates.BasisPoints(6)
	twelve, _ := rates.BasisPoints(12)
	if one != 299 || six != 349 || twelve != 399 || rates.FixedCents() != 49 {
		t.Errorf("rates = %d %d %d + %d, want 299 349 399 + 49", one, six, twelve, rates.FixedCents())
	}
	if got := f.last("GET", "/v3/myAccount/fees").Header.Get("access_token"); got != parentKey {
		t.Errorf("fees read with %q, want the parent key", got)
	}
	f.noFees = true
	if _, err := f.billing(t).CardRates(t.Context()); !errors.Is(err, appbilling.ErrProviderUnsupported) {
		t.Errorf("CardRates with no fees = %v, want ErrProviderUnsupported", err)
	}
	for name, body := range map[string]string{"no card section": `{"payment":{}}`, "all zero": `{"payment":{"creditCard":{"oneInstallmentPercentage":0}}}`} {
		b, _ := inline(t, 200, body)
		if _, err := b.CardRates(t.Context()); !errors.Is(err, appbilling.ErrProviderUnsupported) {
			t.Errorf("%s: CardRates = %v, want ErrProviderUnsupported", name, err)
		}
	}
	// A key Asaas rejects on the fees read is also "not available", as for the charge adapter.
	denied, _ := inline(t, 403, `{}`)
	if _, err := denied.CardRates(t.Context()); !errors.Is(err, appbilling.ErrProviderUnsupported) {
		t.Errorf("CardRates on a 403 = %v, want ErrProviderUnsupported", err)
	}
	down, _ := inline(t, 500, `{}`)
	if _, err := down.CardRates(t.Context()); !errors.Is(err, appbilling.ErrProviderUnavailable) {
		t.Errorf("CardRates on a 500 = %v, want ErrProviderUnavailable", err)
	}
}

func TestBilling_EnsureWebhookRegistersOnceWithTheTokenAndTheEvents(t *testing.T) {
	t.Parallel()
	f := newBillingFixtures(t)
	b := f.billing(t)
	in := appbilling.WebhookInput{URL: "https://api.encomendo.com.br/api/v1/webhooks/asaas-billing", Email: "ops@encomendo.com.br"}
	if err := b.EnsureWebhook(t.Context(), in); err != nil {
		t.Fatal(err)
	}
	body := f.last("POST", "/v3/webhooks").json(t)
	events, _ := body["events"].([]any)
	if body["url"] != in.URL || body["email"] != in.Email || body["authToken"] != billingHookToken || body["enabled"] != true ||
		body["sendType"] != "SEQUENTIALLY" || body["apiVersion"] != 3.0 || len(events) != len(asaas.BillingEvents()) {
		t.Errorf("webhook body = %v", body)
	}
	if err := b.EnsureWebhook(t.Context(), in); err != nil {
		t.Fatal(err)
	}
	if f.count("POST", "/v3/webhooks") != 1 {
		t.Errorf("the webhook was registered %d times, want once", f.count("POST", "/v3/webhooks"))
	}
	other := in
	other.URL = "https://staging.encomendo.com.br/hook"
	if err := b.EnsureWebhook(t.Context(), other); err != nil || f.count("POST", "/v3/webhooks") != 2 {
		t.Errorf("another URL = %v after %d registrations, want it registered too", err, f.count("POST", "/v3/webhooks"))
	}
}

func TestBilling_EnsureWebhookRefusesWhatAsaasWould(t *testing.T) {
	t.Parallel()
	short, calls := inline(t, 200, `{}`)
	c, _ := asaas.New(asaas.Config{BaseURL: "http://127.0.0.1:1/v3", ParentKey: charge.NewSecret(parentKey)})
	weak, _ := asaas.NewBilling(c, asaas.BillingConfig{WebhookToken: charge.NewSecret("too-short")})
	if err := weak.EnsureWebhook(t.Context(), appbilling.WebhookInput{URL: "https://x/hook"}); err == nil || strings.Contains(err.Error(), "too-short") {
		t.Errorf("a short token = %v, want a refusal that does not echo it", err)
	}
	if err := short.EnsureWebhook(t.Context(), appbilling.WebhookInput{}); err == nil || calls.Load() != 0 {
		t.Errorf("a webhook with no URL = %v after %d calls, want a refusal before any", err, calls.Load())
	}
	// The list read answers 400 too: a refusal either way.
	refused, _ := inline(t, 400, string(fixture(t, "billing_error_webhook_token.json")))
	err := refused.EnsureWebhook(t.Context(), appbilling.WebhookInput{URL: "https://x/hook"})
	if !errors.Is(err, appbilling.ErrProviderRefused) {
		t.Errorf("a refused webhook = %v, want ErrProviderRefused", err)
	}
}

func TestParseBillingWebhook(t *testing.T) {
	t.Parallel()
	tests := map[string]struct {
		file string
		kind appbilling.WebhookKind
		id   string
	}{
		"confirmed": {"billing_webhook_payment_confirmed.json", appbilling.WebhookPayment, "pay_080225913300"},
		"created":   {"billing_webhook_payment_created.json", appbilling.WebhookPayment, "pay_080225913400"},
		"viewed":    {"billing_webhook_payment_viewed.json", appbilling.WebhookOther, ""},
		"account":   {"webhook_account_status.json", appbilling.WebhookOther, ""},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			ev, err := asaas.ParseBillingWebhook(fixture(t, tt.file))
			if err != nil || ev.Kind != tt.kind || ev.PaymentID != tt.id {
				t.Errorf("event = %+v, %v; want %q %q", ev, err, tt.kind, tt.id)
			}
		})
	}
	for _, body := range []string{``, `not json`, `{"event":"PAYMENT_RECEIVED"}`, `{"id":"e&1"}`} {
		if _, err := asaas.ParseBillingWebhook([]byte(body)); !errors.Is(err, asaas.ErrBadWebhook) {
			t.Errorf("%q: error = %v, want ErrBadWebhook", body, err)
		}
	}
	for _, e := range asaas.BillingEvents() {
		if !asaas.IsBillingEvent(e) || !strings.HasPrefix(e, "PAYMENT_") {
			t.Errorf("%s is listed but not a billing payment event", e)
		}
	}
	if asaas.IsBillingEvent("ACCOUNT_STATUS_GENERAL_APPROVAL_APPROVED") || asaas.IsBillingEvent("PAYMENT_BANK_SLIP_VIEWED") {
		t.Error("IsBillingEvent accepts an event billing does not ask for")
	}
}

func TestParseBillingEnvelope(t *testing.T) {
	t.Parallel()
	env, err := asaas.ParseBillingEnvelope(fixture(t, "billing_webhook_payment_confirmed.json"))
	if err != nil || env.ID != "evt_9f2b7c1d4a8e6b3f5c0d2a1e7b9c4d6f&412345678" || env.Type != "PAYMENT_CONFIRMED" || env.CustomerID != "cus_000005219700" {
		t.Errorf("envelope = %+v, %v", env, err)
	}
	env, err = asaas.ParseBillingEnvelope([]byte(`{"id":"e&1","event":"TRANSFER_DONE"}`))
	if err != nil || env.CustomerID != "" || env.Type != "TRANSFER_DONE" {
		t.Errorf("envelope with no payment = %+v, %v", env, err)
	}
	if _, err := asaas.ParseBillingEnvelope([]byte(`{}`)); !errors.Is(err, asaas.ErrBadWebhook) {
		t.Errorf("an empty body = %v, want ErrBadWebhook", err)
	}
}

// The handler's parser keeps the envelope and leaves the body to the
// handler.
func TestParseBillingDelivery(t *testing.T) {
	t.Parallel()
	d, err := asaas.ParseBillingDelivery(fixture(t, "billing_webhook_payment_confirmed.json"))
	if err != nil || d.EventID != "evt_9f2b7c1d4a8e6b3f5c0d2a1e7b9c4d6f&412345678" || d.EventType != "PAYMENT_CONFIRMED" ||
		d.CustomerID != "cus_000005219700" || d.Body != nil {
		t.Errorf("delivery = %+v, %v", d, err)
	}
	if _, err := asaas.ParseBillingDelivery([]byte(`not json`)); !errors.Is(err, asaas.ErrBadWebhook) {
		t.Errorf("a broken body = %v, want ErrBadWebhook", err)
	}
}

func TestBilling_ListsAsAsaasWritesThem(t *testing.T) {
	t.Parallel()
	b, _ := inline(t, 200, string(fixture(t, "billing_installment_payments.json")))
	all, err := b.PaymentsByReference(t.Context(), "01956b0c-0000-7000-8000-00000000a003")
	if err != nil || len(all) != 12 {
		t.Fatalf("payments = %d, %v; want the 12 of the installment", len(all), err)
	}
	var total int64
	for i, p := range all {
		total += p.AmountCents
		if p.InstallmentID != "2765d086-c7c5-5cca-898a-4262d212587d" || p.Status != appbilling.StatusPending || (i > 0 && !all[i-1].DueDate.Before(p.DueDate) && all[i-1].DueDate != p.DueDate) {
			t.Errorf("payment %d = %+v, want pending, in the installment, oldest due date first", i, p)
		}
	}
	if total != 80834 {
		t.Errorf("the installments add up to %d, want 80834", total)
	}

	subs, _ := inline(t, 200, string(fixture(t, "billing_subscription_payments.json")))
	got, err := subs.SubscriptionPayments(t.Context(), "sub_vgcqnnmf2l4cfbft")
	if err != nil || len(got) != 1 || got[0].SubscriptionID != "sub_vgcqnnmf2l4cfbft" || got[0].DueDate != day(t, "2026-12-10") {
		t.Errorf("subscription payments = %+v, %v", got, err)
	}
	empty, _ := inline(t, 200, string(fixture(t, "billing_payments_empty.json")))
	if none, err := empty.PaymentsByReference(t.Context(), "nothing"); err != nil || len(none) != 0 {
		t.Errorf("an empty list = %+v, %v", none, err)
	}
	if _, err := empty.SubscriptionPayments(t.Context(), "sub_1"); err != nil {
		t.Errorf("a subscription with no payments = %v", err)
	}
}

func TestBilling_AnExistingWebhookIsLeftAlone(t *testing.T) {
	t.Parallel()
	b, calls := inline(t, 200, string(fixture(t, "billing_webhooks_registered.json")))
	in := appbilling.WebhookInput{URL: "https://api.encomendo.com.br/api/v1/webhooks/asaas-billing"}
	if err := b.EnsureWebhook(t.Context(), in); err != nil || calls.Load() != 1 {
		t.Errorf("EnsureWebhook = %v after %d calls, want only the read of the list", err, calls.Load())
	}
}

func TestBilling_ASubscriptionBelowAsaasMinimumIsARefusal(t *testing.T) {
	t.Parallel()
	b, _ := inline(t, 400, string(fixture(t, "billing_error_subscription_value.json")))
	_, err := b.CreateSubscription(t.Context(), appbilling.SubscriptionInput{CustomerID: "c", Cycle: billing.CycleMonthly, AmountCents: 200, NextDueDate: day(t, "2026-12-10")})
	var refused *appbilling.RefusedError
	if !errors.As(err, &refused) || refused.Message() != "O Asaas recusou estes dados: O valor mínimo da assinatura é R$ 5,00." {
		t.Errorf("error = %v, want Asaas's reason", err)
	}
}
