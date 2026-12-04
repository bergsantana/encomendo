package order_test

import (
	apporder "github.com/bergsantana/encomendo/backend/internal/app/order"
	"github.com/bergsantana/encomendo/backend/internal/domain/customer"
)

// typedCPF is a CPF as a person types it (ADR 0042), and joaoDocument the
// same, as a stored customer holds it.
var (
	typedCPF     = apporder.DocumentInput{Kind: "cpf", Value: "529.982.247-25"}
	joaoDocument = mustDocument("cpf", "52998224725")
)

func mustDocument(kind, value string) customer.Document {
	d, err := customer.ParseDocument("document", kind, value)
	if err != nil {
		panic(err)
	}
	return d
}
