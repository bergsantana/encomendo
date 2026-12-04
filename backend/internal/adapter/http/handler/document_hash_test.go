package handler_test

import (
	"strings"
	"testing"

	"github.com/bergsantana/encomendo/backend/internal/adapter/http/handler/dto"
	apporder "github.com/bergsantana/encomendo/backend/internal/app/order"
)

// The idempotency hash of an order never covers its CPF or CNPJ: a stored
// hash must not let anyone try documents against it (ADR 0042; as
// BuyLabelHashBody does for the label's CPF). Two bodies that differ only in
// the document hash alike, and the use case still gets each document.
func TestOrders_CreateHashesWithoutTheDocument(t *testing.T) {
	t.Parallel()
	created := func(body string) apporder.CreateInput {
		h := newOrHandlers(t)
		rec := h.call(t, "POST", "/api/v1/admin/orders", body)
		if rec.Code != 201 {
			t.Fatalf("answered %d %s", rec.Code, rec.Body.String())
		}
		in, _ := h.orders.got.(apporder.CreateInput)
		return in
	}
	withDoc := func(doc string) string {
		return strings.Replace(orCreateBody, `{"customerId":`, `{"document":{"kind":"cpf","value":"`+doc+`"},"customerId":`, 1)
	}
	a, b := created(withDoc("529.982.247-25")), created(withDoc("123.456.789-09"))
	if a.Idempotency.RequestHash != b.Idempotency.RequestHash {
		t.Error("the hash changes with the document")
	}
	if a.Document == nil || a.Document.Value != "529.982.247-25" || b.Document.Value != "123.456.789-09" {
		t.Errorf("documents reaching the use case = %+v, %+v", a.Document, b.Document)
	}
	newCustomer := func(doc string) string {
		return strings.Replace(orCreateBody, `"customerId":"`+orCustomer.String()+`"`,
			`"newCustomer":{"name":"Ana","phone":"5592981234567","Document":{"kind":"cpf","value":"`+doc+`"}}`, 1)
	}
	if created(newCustomer("529.982.247-25")).Idempotency.RequestHash != created(newCustomer("123.456.789-09")).Idempotency.RequestHash {
		t.Error("the hash changes with the new customer's document")
	}
}

func TestStorePlace_HashesWithoutTheDocument(t *testing.T) {
	t.Parallel()
	placed := func(body string) apporder.StorePlaceInput {
		s := newStoreHarness(t)
		rec := s.call(t, spRequest{method: "POST", path: "/api/v1/store/orders", body: body, headers: map[string]string{"Idempotency-Key": "k-1"}})
		if rec.Code != 201 {
			t.Fatalf("%d %s", rec.Code, rec.Body.String())
		}
		in, _ := s.uc.got.(apporder.StorePlaceInput)
		return in
	}
	other := strings.Replace(spOrderBody, `"value":"529.982.247-25"`, `"value":"11.222.333/0001-81"`, 1)
	a, b := placed(spOrderBody), placed(other)
	if a.Idempotency.RequestHash != b.Idempotency.RequestHash {
		t.Error("the hash changes with the client's document")
	}
	if a.Contact.Document.Value == b.Contact.Document.Value {
		t.Error("both orders reached the use case with one document")
	}
}

func TestDTO_HashBodyWithout(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct{ in, want string }{
		"top level":           {`{"document":{"kind":"cpf","value":"1"},"x":1}`, `{"x":1}`},
		"nested":              {`{"contact":{"name":"A","document":{"value":"1"}},"x":1}`, `{"contact":{"name":"A"},"x":1}`},
		"case of the parent":  {`{"Contact":{"DOCUMENT":"1","name":"A"}}`, `{"Contact":{"name":"A"}}`},
		"two parents":         {`{"contact":{"document":"1"},"CONTACT":{"document":"2"}}`, `{"CONTACT":{},"contact":{}}`},
		"parent not object":   {`{"contact":"x"}`, `{"contact":"x"}`},
		"nothing to remove":   {`{"contact":{"name":"A"}}`, `{"contact":{"name":"A"}}`},
		"not JSON":            {`oops`, `oops`},
		"new customer's":      {`{"newCustomer":{"document":"1","name":"A"},"document":"2"}`, `{"newCustomer":{"name":"A"}}`},
		"escaped key letters": {`{"contact":{"document":"1"}}`, `{"contact":{}}`},
	} {
		got := string(dto.HashBodyWithout([]byte(c.in), []string{"document"}, []string{"contact", "document"}, []string{"newCustomer", "document"}))
		if got != c.want {
			t.Errorf("%s: %s, want %s", name, got, c.want)
		}
	}
}
