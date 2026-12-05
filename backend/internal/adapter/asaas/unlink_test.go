package asaas_test

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/bergsantana/encomendo/backend/internal/adapter/asaas"
	"github.com/bergsantana/encomendo/backend/internal/app/charge"
)

// Check 9 (ADR 0047, choice I): a refusal that names the CPF or CNPJ as
// already taken is marked, so the owner reads that the document already
// has an Asaas account; every other refusal stays a plain one.
func TestCreateAccount_DocumentThatAlreadyHasAnAccount(t *testing.T) {
	t.Parallel()
	for description, taken := range map[string]bool{
		"O CPF/CNPJ informado já possui uma conta no Asaas.": true,
		"O CNPJ informado já está em uso.":                   true,
		"CPF already registered":                             true,
		"O CPF/CNPJ informado é inválido.":                   false,
		"O CPF não está cadastrado na Receita Federal.":      false,
		"O e-mail informado já está em uso por outra conta.": false,
	} {
		t.Run(description, func(t *testing.T) {
			t.Parallel()
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				write(w, 400, []byte(`{"errors":[{"code":"invalid_cpfCnpj","description":"`+description+`"}]}`))
			}))
			defer srv.Close()
			c, _ := asaas.New(asaas.Config{BaseURL: srv.URL + "/v3", ParentKey: charge.NewSecret(parentKey)})
			_, err := c.CreateAccount(t.Context(), accountInput())
			if !errors.Is(err, charge.ErrProviderRefused) || errors.Is(err, charge.ErrDocumentHasAccount) != taken {
				t.Errorf("error = %v; document taken %v, want %v", err, errors.Is(err, charge.ErrDocumentHasAccount), taken)
			}
		})
	}
}
