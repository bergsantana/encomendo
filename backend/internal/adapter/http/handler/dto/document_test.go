package dto_test

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/bergsantana/encomendo/backend/internal/adapter/http/handler/dto"
	appcustomer "github.com/bergsantana/encomendo/backend/internal/app/customer"
	apporder "github.com/bergsantana/encomendo/backend/internal/app/order"
	appshared "github.com/bergsantana/encomendo/backend/internal/app/shared"
	"github.com/bergsantana/encomendo/backend/internal/domain/customer"
)

func doc(t *testing.T) customer.Document {
	t.Helper()
	d, err := customer.ParseDocument("document", "cpf", "52998224725")
	if err != nil {
		t.Fatal(err)
	}
	return d
}

// The Document schema is masked for everyone and whole only when the use
// case said the caller may read it (ADR 0042).
func TestNewDocument_MaskedOrWhole(t *testing.T) {
	t.Parallel()
	if dto.NewDocument(customer.Document{}, true) != nil {
		t.Error("no document maps to something")
	}
	masked, _ := json.Marshal(dto.NewCustomer(appcustomer.View{Document: doc(t), DocumentWhole: false}))
	if !strings.Contains(string(masked), `"document":{"kind":"cpf","masked":"***.982.247-**"}`) || strings.Contains(string(masked), "52998224725") {
		t.Errorf("masked customer = %s", masked)
	}
	whole, _ := json.Marshal(dto.NewCustomer(appcustomer.View{Document: doc(t), DocumentWhole: true}))
	if !strings.Contains(string(whole), `"value":"52998224725"`) {
		t.Errorf("whole customer = %s", whole)
	}
	legacy, _ := json.Marshal(dto.NewCustomer(appcustomer.View{}))
	if strings.Contains(string(legacy), "document") {
		t.Errorf("a customer without one answers %s", legacy)
	}
}

func TestDocumentRequests_ReachTheUseCases(t *testing.T) {
	t.Parallel()
	var c dto.CustomerRequest
	if err := json.Unmarshal([]byte(`{"name":"Ana","phone":"5592981234567","document":{"kind":"cnpj","value":"12.ABC.345/01DE-35"},"addresses":[]}`), &c); err != nil {
		t.Fatal(err)
	}
	in, err := c.Input()
	if err != nil || in.Spec.Document != (customer.DocumentSpec{Kind: "cnpj", Value: "12.ABC.345/01DE-35"}) {
		t.Errorf("customer input = %+v, %v", in.Spec.Document, err)
	}

	var o dto.CreateOrderRequest
	body := `{"customerId":"01a2304c-e35e-7e67-bec6-912be3583e42","document":{"kind":"cpf","value":"52998224725"},"lines":[],"terms":{"handover":"pickup"}}`
	if err := json.Unmarshal([]byte(body), &o); err != nil {
		t.Fatal(err)
	}
	if oin, _ := o.Input(appshared.IdempotencyKey{}); oin.Document == nil || oin.Document.Kind != "cpf" || oin.Document.Value != "52998224725" {
		t.Errorf("order input document = %+v", oin.Document)
	}
}

// documentDiffers is answered only to a caller who reads the document whole,
// and only for an order that has one (ADR 0042).
func TestNewOrder_DocumentDiffers(t *testing.T) {
	t.Parallel()
	encode := func(v apporder.View) string {
		b, err := json.Marshal(dto.NewOrder(v, false))
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	owner := apporder.View{Document: doc(t), DocumentWhole: true, DocumentDiffers: true}
	if got := encode(owner); !strings.Contains(got, `"documentDiffers":true`) || !strings.Contains(got, `"value":"52998224725"`) {
		t.Errorf("the Dono's order = %s", got)
	}
	staff := apporder.View{Document: doc(t), DocumentWhole: false, DocumentDiffers: true}
	if got := encode(staff); strings.Contains(got, "documentDiffers") || strings.Contains(got, "52998224725") || !strings.Contains(got, `"masked":"***.982.247-**"`) {
		t.Errorf("the Funcionário's order = %s", got)
	}
	if got := encode(apporder.View{DocumentWhole: true}); strings.Contains(got, "document") {
		t.Errorf("an order without one = %s", got)
	}
}
