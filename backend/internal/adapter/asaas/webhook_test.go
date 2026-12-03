package asaas_test

import (
	"errors"
	"testing"

	"github.com/bergsantana/encomendo/backend/internal/adapter/asaas"
	"github.com/bergsantana/encomendo/backend/internal/app/charge"
)

func TestParseWebhook_PaymentEvent(t *testing.T) {
	t.Parallel()
	ev, err := asaas.ParseWebhook(fixture(t, "webhook_payment_received.json"))
	if err != nil {
		t.Fatal(err)
	}
	if ev.ID != "evt_05b708f961d739ea7eba7e4db318f621&368604920" || ev.Type != "PAYMENT_RECEIVED" ||
		ev.AccountID != "47ed0d25-f9fb-4b35-b23a-d8895caf92b7" || ev.PaymentID != "pay_1_a1B2c3D4e5F6g7" ||
		ev.InstallmentID != "2765d086-c7c5-5cca-898a-4262d212587c" {
		t.Errorf("event = %+v", ev)
	}
	if !asaas.IsHandledEvent(ev.Type) {
		t.Errorf("%s should be handled", ev.Type)
	}
}

func TestParseWebhook_AccountEvent(t *testing.T) {
	t.Parallel()
	ev, err := asaas.ParseWebhook(fixture(t, "webhook_account_status.json"))
	if err != nil {
		t.Fatal(err)
	}
	if ev.Type != "ACCOUNT_STATUS_GENERAL_APPROVAL_APPROVED" || ev.PaymentID != "" || ev.InstallmentID != "" || ev.AccountID == "" {
		t.Errorf("event = %+v", ev)
	}
	if !asaas.IsHandledEvent(ev.Type) || asaas.IsHandledEvent("PAYMENT_BANK_SLIP_VIEWED") || asaas.IsHandledEvent("ACCOUNT_STATUS_BANK_ACCOUNT_INFO_APPROVED") {
		t.Error("IsHandledEvent disagrees with the list of handled events")
	}
}

// The kind is what the worker does with the event: read a payment back,
// read the account, or nothing (stored and ignored).
func TestParseWebhook_Kind(t *testing.T) {
	t.Parallel()
	for body, want := range map[string]charge.WebhookKind{
		`{"id":"e&1","event":"PAYMENT_RECEIVED","payment":{"id":"pay_1"}}`:           charge.WebhookPayment,
		`{"id":"e&2","event":"PAYMENT_CHARGEBACK_DISPUTE","payment":{"id":"pay_1"}}`: charge.WebhookPayment,
		`{"id":"e&3","event":"PAYMENT_RECEIVED"}`:                                    charge.WebhookOther,
		`{"id":"e&4","event":"PAYMENT_BANK_SLIP_VIEWED","payment":{"id":"pay_1"}}`:   charge.WebhookOther,
		`{"id":"e&5","event":"ACCOUNT_STATUS_GENERAL_APPROVAL_REJECTED"}`:            charge.WebhookAccount,
		`{"id":"e&6","event":"ACCOUNT_STATUS_BANK_ACCOUNT_INFO_APPROVED"}`:           charge.WebhookOther,
		`{"id":"e&7","event":"TRANSFER_DONE"}`:                                       charge.WebhookOther,
	} {
		ev, err := asaas.ParseWebhook([]byte(body))
		if err != nil || ev.Kind != want {
			t.Errorf("%s: kind %q, %v; want %q", body, ev.Kind, err, want)
		}
	}
	for _, name := range []string{"webhook_payment_received.json", "webhook_account_status.json"} {
		ev, err := asaas.ParseWebhook(fixture(t, name))
		if err != nil || ev.Kind == charge.WebhookOther {
			t.Errorf("%s: kind %q, %v", name, ev.Kind, err)
		}
	}
}

func TestParseWebhook_Rejects(t *testing.T) {
	t.Parallel()
	for name, body := range map[string]string{
		"empty": "", "not json": "<html>", "an array": "[]", "no id": `{"event":"PAYMENT_RECEIVED"}`,
		"no event": `{"id":"evt_1&2"}`, "a number id": `{"id":5,"event":"X"}`,
	} {
		if _, err := asaas.ParseWebhook([]byte(body)); !errors.Is(err, asaas.ErrBadWebhook) {
			t.Errorf("%s: ParseWebhook error = %v, want ErrBadWebhook", name, err)
		}
	}
}

func FuzzParseWebhook(f *testing.F) {
	f.Add(fixture(f, "webhook_payment_received.json"))
	f.Add(fixture(f, "webhook_account_status.json"))
	f.Add([]byte(`{"id":"evt&1","event":"E","account":null,"payment":null}`))
	f.Fuzz(func(t *testing.T, body []byte) {
		ev, err := asaas.ParseWebhook(body)
		if err == nil && (ev.ID == "" || ev.Type == "") {
			t.Fatalf("ParseWebhook accepted %q with %+v", body, ev)
		}
	})
}
