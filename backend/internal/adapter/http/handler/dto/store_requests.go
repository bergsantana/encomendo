package dto

import (
	apporder "github.com/bergsantana/encomendo/backend/internal/app/order"
	appshared "github.com/bergsantana/encomendo/backend/internal/app/shared"
	"github.com/bergsantana/encomendo/backend/internal/domain/order"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
	"github.com/bergsantana/encomendo/backend/internal/domain/shipping"
)

// StoreQuoteRequest is POST /api/v1/store/quote. The client sends no terms
// (ADR 0033).
type StoreQuoteRequest struct {
	Lines    []LineRequest `json:"lines"`
	Handover *string       `json:"handover"`
	// Shipping is the frete the client chose from the store's quote (ADR 0038).
	Shipping *StoreShippingPickRequest `json:"shipping"`
}

// Input returns the use case's input, or a ValidationError.
func (r StoreQuoteRequest) Input() (apporder.StoreQuoteInput, error) {
	var f fields
	in := apporder.StoreQuoteInput{
		Lines: linesInput(&f, r.Lines), Handover: order.Handover(need(&f, r.Handover, "handover")),
		Shipping: r.Shipping.input(&f),
	}
	return in, f.err()
}

// StoreAddressRequest is the StoreAddressInput schema: where to deliver.
type StoreAddressRequest struct {
	CEP        *string `json:"cep"`
	Street     *string `json:"street"`
	Number     string  `json:"number"`
	Complement string  `json:"complement"`
	District   string  `json:"district"`
	City       *string `json:"city"`
	State      *string `json:"state"`
}

// StoreContactRequest is what the client typed in "Seus dados".
type StoreContactRequest struct {
	Name  *string `json:"name"`
	Phone *string `json:"phone"`
	// Document is "CPF ou CNPJ" (ADR 0042); a missing one is the use case's
	// "Informe o CPF ou o CNPJ." on contact.document.
	Document *DocumentRequest `json:"document"`
	Email    string           `json:"email"`
	Note     string           `json:"note"`
}

// StoreExpectedRequest is the total and the date of the quote the client
// saw.
type StoreExpectedRequest struct {
	TotalCents *int64  `json:"totalCents"`
	ReadyBy    *string `json:"readyBy"`
}

// StoreOrderRequest is POST /api/v1/store/orders. Website is the honeypot:
// a field people never see, so a request that fills it is a bot's.
type StoreOrderRequest struct {
	Lines    []LineRequest `json:"lines"`
	Handover *string       `json:"handover"`
	// ShippingOptionID is the frete option the client chose; never a price.
	ShippingOptionID *string               `json:"shippingOptionId"`
	Address          *StoreAddressRequest  `json:"address"`
	Contact          *StoreContactRequest  `json:"contact"`
	Expected         *StoreExpectedRequest `json:"expected"`
	Website          string                `json:"website"`
}

// Phone returns the WhatsApp number typed, for the per-phone limit.
func (r StoreOrderRequest) Phone() string {
	if r.Contact == nil || r.Contact.Phone == nil {
		return ""
	}
	return *r.Contact.Phone
}

// Input returns the use case's input with the idempotency key, or a
// ValidationError. A filled honeypot is invalid, with no hint of why.
func (r StoreOrderRequest) Input(key appshared.IdempotencyKey) (apporder.StorePlaceInput, error) {
	var f fields
	if r.Website != "" {
		// Named "body", not "website": the answer must not tell a bot which
		// field gave it away.
		f.add("body", "Dados inválidos.")
	}
	in := apporder.StorePlaceInput{
		Lines: linesInput(&f, r.Lines), Handover: order.Handover(need(&f, r.Handover, "handover")), Idempotency: key,
	}
	if r.ShippingOptionID != nil {
		in.ShippingOption = shipping.OptionID(*r.ShippingOptionID)
		if len([]rune(*r.ShippingOptionID)) > maxOptionID {
			f.add("shippingOptionId", "Escolha uma opção de frete da lista.")
		}
	}
	if a := r.Address; a != nil {
		in.Address = &order.DeliveryAddress{
			CEP: need(&f, a.CEP, "address.cep"), Street: need(&f, a.Street, "address.street"), Number: a.Number,
			Complement: a.Complement, District: a.District, City: need(&f, a.City, "address.city"),
			State: need(&f, a.State, "address.state"),
		}
	}
	if c := r.Contact; c == nil {
		f.add("contact", msgRequired)
	} else {
		in.Contact = apporder.ContactInput{
			Name: need(&f, c.Name, "contact.name"), Phone: need(&f, c.Phone, "contact.phone"), Email: c.Email, Note: c.Note,
			Document: orderDocument(c.Document),
		}
	}
	in.Expected = expectedInput(&f, r.Expected)
	return in, f.err()
}

func expectedInput(f *fields, e *StoreExpectedRequest) apporder.ExpectedQuote {
	if e == nil {
		f.add("expected", msgRequired)
		return apporder.ExpectedQuote{}
	}
	out := apporder.ExpectedQuote{TotalCents: need(f, e.TotalCents, "expected.totalCents")}
	if raw := need(f, e.ReadyBy, "expected.readyBy"); e.ReadyBy != nil {
		d, err := shared.ParseCivilDate(raw)
		if err != nil {
			f.add("expected.readyBy", "Use uma data no formato AAAA-MM-DD.")
		}
		out.ReadyBy = d
	}
	return out
}

// StoreOrderHashBody is POST /store/orders' body as its idempotency hash
// sees it: without the client's document (ADR 0042).
func StoreOrderHashBody(body []byte) []byte {
	return HashBodyWithout(body, []string{"contact", "document"})
}
