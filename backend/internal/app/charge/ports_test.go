package charge_test

import (
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"testing"

	"github.com/bergsantana/encomendo/backend/internal/app/charge"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

func TestSecret_NeverPrints(t *testing.T) {
	t.Parallel()
	s := charge.NewSecret("$aact_hmlg_very-secret")
	var logs strings.Builder
	slog.New(slog.NewJSONHandler(&logs, nil)).Info("x", "key", s)
	slog.New(slog.NewTextHandler(&logs, nil)).Info("x", "key", s)
	asJSON, err := json.Marshal(struct{ Key charge.Secret }{s})
	if err != nil {
		t.Fatal(err)
	}
	shown := fmt.Sprintf("%v %+v %#v %s %q", s, s, s, s, s) + logs.String() + string(asJSON)
	if strings.Contains(shown, "very-secret") {
		t.Fatalf("the secret was printed: %s", shown)
	}
	if s.Reveal() != "$aact_hmlg_very-secret" || s.IsZero() || !(charge.Secret{}).IsZero() {
		t.Error("Reveal or IsZero is wrong")
	}
}

func TestErrors_MatchTheSharedSentinels(t *testing.T) {
	t.Parallel()
	if !errors.Is(charge.ErrProviderUnavailable, shared.ErrUnavailable) {
		t.Error("an outage must be shared.ErrUnavailable, so the API answers 503")
	}
	if !errors.Is(charge.ErrNotFound, shared.ErrNotFound) {
		t.Error("a missing provider object must be shared.ErrNotFound")
	}
	if errors.Is(charge.ErrProviderRefused, shared.ErrUnavailable) {
		t.Error("a refusal must never look like an outage")
	}
}

func TestRefusedError(t *testing.T) {
	t.Parallel()
	err := fmt.Errorf("create customer: %w", &charge.RefusedError{Reasons: []string{"CPF inválido", "e-mail em uso"}, Codes: []string{"invalid_cpfCnpj"}})
	var refused *charge.RefusedError
	if !errors.Is(err, charge.ErrProviderRefused) || !errors.As(err, &refused) {
		t.Fatalf("%v does not match ErrProviderRefused", err)
	}
	if got, want := refused.Message(), "O Asaas recusou estes dados: CPF inválido e-mail em uso."; got != want {
		t.Errorf("Message() = %q, want %q", got, want)
	}
	if !strings.Contains(refused.Error(), "CPF inválido; e-mail em uso") {
		t.Errorf("Error() = %q", refused.Error())
	}
	if errors.Is(&charge.RefusedError{}, charge.ErrNotFound) {
		t.Error("a refusal matched ErrNotFound")
	}
}

func TestProviderPayment_RefundedCountsOnlyDoneRefunds(t *testing.T) {
	t.Parallel()
	p := charge.ProviderPayment{Refunds: []charge.ProviderRefund{{AmountCents: 500, Done: true}, {AmountCents: 300}, {AmountCents: 200, Done: true}}}
	if got := p.RefundedCents(); got != 700 {
		t.Errorf("RefundedCents() = %d, want 700", got)
	}
}

func TestPaymentStatus_IsPaid(t *testing.T) {
	t.Parallel()
	for status, want := range map[charge.PaymentStatus]bool{
		charge.StatusConfirmed: true, charge.StatusReceived: true, charge.StatusPending: false, charge.StatusRefunded: false,
		charge.StatusOverdue: false, charge.StatusChargebackRequested: false, charge.StatusDeleted: false,
	} {
		if status.IsPaid() != want {
			t.Errorf("%s.IsPaid() = %v, want %v", status, !want, want)
		}
	}
}
