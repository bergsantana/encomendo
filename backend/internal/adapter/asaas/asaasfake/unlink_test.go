package asaasfake_test

import (
	"errors"
	"testing"

	"github.com/bergsantana/encomendo/backend/internal/adapter/asaas/asaasfake"
	"github.com/bergsantana/encomendo/backend/internal/app/charge"
)

// The fake refuses its one taken document as Asaas is assumed to (ADR 0047,
// check 9), and only that one, so the dev stack can show the refusal.
func TestFake_RefusesTheTakenDocument(t *testing.T) {
	t.Parallel()
	e := newEnv(t, asaasfake.Options{})
	in := charge.AccountInput{
		Name: "Moto Peças", Email: "a@b.com", CPFCNPJ: charge.NewSecret(asaasfake.TakenDocument), MobilePhone: "11999999999",
		IncomeCents: 100000, Street: "Rua A", PostalCode: "89223005", WebhookURL: "https://x", WebhookToken: charge.NewSecret("t"),
	}
	if _, err := e.client.CreateAccount(t.Context(), in); !errors.Is(err, charge.ErrDocumentHasAccount) {
		t.Errorf("taken document = %v, want ErrDocumentHasAccount", err)
	}
	in.CPFCNPJ = charge.NewSecret("52998224725")
	if _, err := e.client.CreateAccount(t.Context(), in); err != nil {
		t.Errorf("another document = %v", err)
	}
}
