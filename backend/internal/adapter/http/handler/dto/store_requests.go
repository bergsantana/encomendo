package dto

import (
	"encoding/json"
	"regexp"
	"slices"
	"time"
	"unicode/utf8"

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
	// Checkout is whether the quote seen had "Pagar ao fazer o pedido" (ADR
	// 0046); absent is not checked.
	Checkout *bool `json:"checkout"`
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
	// Measurement comes only with "Aceitar" (ADR 0043, phase 4).
	Measurement *StoreMeasurementRequest `json:"measurement"`
	// WhatsappNews is the checked box "Quero receber novidades da loja pelo
	// WhatsApp" (ADR 0043, phase 5); false or absent changes nothing.
	WhatsappNews bool `json:"whatsappNews"`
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
	in.Measurement = r.Measurement.input(&f)
	in.WhatsappNews = r.WhatsappNews
	return in, f.err()
}

func expectedInput(f *fields, e *StoreExpectedRequest) apporder.ExpectedQuote {
	if e == nil {
		f.add("expected", msgRequired)
		return apporder.ExpectedQuote{}
	}
	out := apporder.ExpectedQuote{TotalCents: need(f, e.TotalCents, "expected.totalCents"), Checkout: e.Checkout}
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

// StoreMeasurementRequest is the StoreMeasurementInput schema: "Aceitar" on
// the measuring notice and the arrival the page kept (ADR 0043, phase 4).
type StoreMeasurementRequest struct {
	Consent  *bool                        `json:"consent"`
	FBClid   *string                      `json:"fbclid"`
	UTM      *map[string]*json.RawMessage `json:"utm"`
	LandedAt *string                      `json:"landedAt"`
}

// The StoreUtmInput keys, each 1 to 100 characters.
var utmKeys = []string{"source", "medium", "campaign", "content", "term"}

var fbclidPattern = regexp.MustCompile(`^[A-Za-z0-9_-]+$`)

const msgMeasurement = "Dados inválidos."

// input checks the measurement against the contract; a body that breaks it
// is 400 invalid, but the order is never refused for what it means (an old
// arrival or an unknown campaign): the domain drops those.
func (m *StoreMeasurementRequest) input(f *fields) *apporder.MeasurementInput {
	if m == nil {
		return nil
	}
	if m.Consent == nil || !*m.Consent {
		f.add("measurement.consent", msgMeasurement)
	}
	in := &apporder.MeasurementInput{}
	if m.FBClid != nil {
		if n := len(*m.FBClid); n < 1 || n > 500 || !fbclidPattern.MatchString(*m.FBClid) {
			f.add("measurement.fbclid", msgMeasurement)
		}
		in.Arrival.FBClid = *m.FBClid
	}
	if m.UTM != nil {
		in.Arrival.Campaign = utmCampaign(f, *m.UTM)
	}
	if m.LandedAt != nil {
		t, err := time.Parse(time.RFC3339Nano, *m.LandedAt)
		if err != nil {
			f.add("measurement.landedAt", msgMeasurement)
		}
		in.Arrival.LandedAt = t
	}
	return in
}

// utmCampaign checks StoreUtmInput (at least one known key, each a text of
// 1 to 100 characters) and returns the campaign, the only value used.
func utmCampaign(f *fields, utm map[string]*json.RawMessage) string {
	if len(utm) == 0 {
		f.add("measurement.utm", msgMeasurement)
	}
	campaign := ""
	keys := make([]string, 0, len(utm))
	for key := range utm {
		keys = append(keys, key)
	}
	slices.Sort(keys) // the problem lists its fields in the same order every time
	for _, key := range keys {
		raw := utm[key]
		var v string
		if !slices.Contains(utmKeys, key) || raw == nil || json.Unmarshal(*raw, &v) != nil {
			f.add("measurement.utm."+key, msgMeasurement)
			continue
		}
		if n := utf8.RuneCountInString(v); n < 1 || n > 100 {
			f.add("measurement.utm."+key, msgMeasurement)
		}
		if key == "campaign" {
			campaign = v
		}
	}
	return campaign
}
