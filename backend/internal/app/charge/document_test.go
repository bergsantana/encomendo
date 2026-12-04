package charge_test

import (
	"errors"
	"testing"

	appcharge "github.com/bergsantana/encomendo/backend/internal/app/charge"
	"github.com/bergsantana/encomendo/backend/internal/domain/customer"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

func fieldMsg(err error, field string) string {
	var ve *shared.ValidationError
	if !errors.As(err, &ve) {
		return ""
	}
	for _, f := range ve.Fields {
		if f.Field == field {
			return f.Message
		}
	}
	return ""
}

// "Usar o CPF/CNPJ informado no pedido" sends the order's own document to
// Asaas, and nothing typed (ADR 0042).
func TestPayPix_UsesTheOrdersDocument(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.approvedAccount()
	o := w.newOrder(100000, 40000)
	doc, err := customer.ParseDocument("document", "cnpj", "12.ABC.345/01DE-35")
	if err != nil {
		t.Fatal(err)
	}
	w.docs.Add(w.tenant, o.Token, doc)
	in := appcharge.PixInput{Token: o.Token, Payer: appcharge.Payer{Name: "Maria Souza", UseOrderDocument: true}}
	if _, err := w.svc.Storefront().PayPix(w.page(), in); err != nil {
		t.Fatal(err)
	}
	cs := w.provider.Customers()
	if len(cs) != 1 || cs[0].CPFCNPJ.Reveal() != "12ABC34501DE35" {
		t.Errorf("Asaas customer document = %v", cs)
	}
}

func TestPayPix_OrderDocumentRefusals(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.approvedAccount()
	o := w.newOrder(100000, 40000)
	in := appcharge.PixInput{Token: o.Token, Payer: appcharge.Payer{Name: "Maria Souza", UseOrderDocument: true}}
	_, err := w.svc.Storefront().PayPix(w.page(), in)
	if fieldMsg(err, "useOrderDocument") != "Este pedido não tem CPF ou CNPJ. Informe o de quem paga." {
		t.Errorf("an order without one = %v", err)
	}
	in.Payer.CPFCNPJ = appcharge.NewSecret(payerCPF)
	_, err = w.svc.Storefront().PayPix(w.page(), in)
	if fieldMsg(err, "cpf") != "Use o documento do pedido ou informe outro CPF, não os dois." {
		t.Errorf("both = %v", err)
	}
	if n := len(w.provider.Customers()); n != 0 {
		t.Errorf("%d refused payers reached Asaas", n)
	}
}
