package dto

import (
	"encoding/json"
	"log/slog"
	"time"

	appcharge "github.com/bergsantana/encomendo/backend/internal/app/charge"
	appshared "github.com/bergsantana/encomendo/backend/internal/app/shared"
	"github.com/bergsantana/encomendo/backend/internal/domain/charge"
	"github.com/bergsantana/encomendo/backend/internal/domain/order"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// The online payment types mirror the contract's Pagamento schemas (ADR
// 0039). Everything the store page answers is its own type: the fee, the
// account and who made a Cobrança have no field in it (backend/CLAUDE.md,
// product rules).

// documentText is a JSON string that is a CPF or a CNPJ: it is held as a
// charge.Secret, so a request that is printed or logged never shows it
// (ADR 0039 section 11).
type documentText struct{ secret appcharge.Secret }

// String, GoString, MarshalText and LogValue hide the document from every
// print, marshal and log of a request that holds it: fmt cannot call the
// Secret's own methods on an unexported field.
func (documentText) String() string { return shared.Redacted }

// GoString hides the document from %#v.
func (documentText) GoString() string { return "dto.documentText(" + shared.Redacted + ")" }

// MarshalText hides the document from encoding/json.
func (documentText) MarshalText() ([]byte, error) { return []byte(shared.Redacted), nil }

// LogValue hides the document from slog.
func (documentText) LogValue() slog.Value { return slog.StringValue(shared.Redacted) }

// UnmarshalJSON reads the string into the secret. The value never leaves
// this type except through Secret.Reveal, in the use case's input.
func (d *documentText) UnmarshalJSON(b []byte) error {
	var text string
	if err := json.Unmarshal(b, &text); err != nil {
		return err
	}
	d.secret = appcharge.NewSecret(text)
	return nil
}

// OpenAccountRequest is POST /api/v1/admin/payments/account. The use case
// checks every field and answers all of them at once, so a missing key and
// an empty one read alike.
type OpenAccountRequest struct {
	Terms       int          `json:"terms"`
	Name        string       `json:"name"`
	Email       string       `json:"email"`
	CPFCNPJ     documentText `json:"cpfCnpj"`
	BirthDate   *string      `json:"birthDate"`
	CompanyType string       `json:"companyType"`
	Phone       string       `json:"phone"`
	MobilePhone string       `json:"mobilePhone"`
	IncomeCents int64        `json:"incomeCents"`
	Street      string       `json:"street"`
	Number      string       `json:"number"`
	Complement  string       `json:"complement"`
	District    string       `json:"district"`
	PostalCode  string       `json:"postalCode"`
}

// Input returns the use case's input, or a ValidationError on birthDate.
func (r OpenAccountRequest) Input() (appcharge.OpenAccountInput, error) {
	in := appcharge.OpenAccountInput{
		Terms: r.Terms, Name: r.Name, Email: r.Email, CPFCNPJ: r.CPFCNPJ.secret, CompanyType: r.CompanyType, Phone: r.Phone,
		MobilePhone: r.MobilePhone, IncomeCents: r.IncomeCents, Street: r.Street, Number: r.Number, Complement: r.Complement,
		District: r.District, PostalCode: r.PostalCode,
	}
	if r.BirthDate == nil || *r.BirthDate == "" {
		return in, nil
	}
	// Not a shared.CivilDate: that type refuses years before 2000, and an
	// owner is born earlier. The use case reads the day, at UTC midnight.
	day, err := time.Parse(time.DateOnly, *r.BirthDate)
	if err != nil || day.Year() < 1900 {
		return appcharge.OpenAccountInput{}, shared.NewValidationError(shared.FieldError{Field: "birthDate", Message: "Use uma data no formato AAAA-MM-DD."})
	}
	in.BirthDate = day
	return in, nil
}

// InstallmentCostRequest is PUT /api/v1/admin/payments/account/installment-cost.
type InstallmentCostRequest struct {
	InstallmentCost *string `json:"installmentCost"`
}

// Input returns who pays the installment cost, or a ValidationError.
func (r InstallmentCostRequest) Input() (charge.InstallmentCost, error) {
	var f fields
	cost := charge.InstallmentCost(need(&f, r.InstallmentCost, "installmentCost"))
	return cost, f.err()
}

// AnticipationPayerRequest is PUT
// /api/v1/admin/payments/account/anticipation-payer ("Taxa de
// antecipação").
type AnticipationPayerRequest struct {
	Payer *string `json:"payer"`
}

// Input returns who pays anticipation with the Idempotency-Key, or a
// ValidationError naming payer, the request's own key, for a missing or
// unknown value (the use case refuses an unknown one again).
func (r AnticipationPayerRequest) Input(key appshared.IdempotencyKey) (appcharge.AnticipationPayerInput, error) {
	var f fields
	payer := charge.AnticipationPayer(need(&f, r.Payer, "payer"))
	if r.Payer != nil && !payer.Valid() {
		f.add("payer", "Escolha quem paga a taxa de antecipação.")
	}
	return appcharge.AnticipationPayerInput{Payer: payer, Key: key}, f.err()
}

// AnticipationRequest is PUT /api/v1/admin/payments/account/anticipation.
type AnticipationRequest struct {
	Enabled *bool `json:"enabled"`
}

// Input returns the switch, or a ValidationError.
func (r AnticipationRequest) Input() (bool, error) {
	var f fields
	on := need(&f, r.Enabled, "enabled")
	return on, f.err()
}

// AcceptTermsRequest is POST /api/v1/admin/payments/account/terms.
type AcceptTermsRequest struct {
	Version *int `json:"version"`
}

// Input returns the version accepted, or a ValidationError.
func (r AcceptTermsRequest) Input() (int, error) {
	var f fields
	v := need(&f, r.Version, "version")
	return v, f.err()
}

// CardRateBand is one band of the card rates in use: Percent, in hundredths
// of a percent, applies up to UpTo installments.
type CardRateBand struct {
	UpTo        int `json:"upTo"`
	BasisPoints int `json:"basisPoints"`
}

// CardRates is the table the installment lines use.
type CardRates struct {
	Fixed shared.Money   `json:"fixed"`
	Bands []CardRateBand `json:"bands"`
}

// AnticipationCost is the cost of anticipating the card Asaas reports, in
// basis points a month: 249 is 2,49% a month.
type AnticipationCost struct {
	CardOneMonthlyBasisPoints         int `json:"cardOneMonthlyBasisPoints"`
	CardInstallmentMonthlyBasisPoints int `json:"cardInstallmentMonthlyBasisPoints"`
}

// AnticipationExample is "R$ 1.000,00 em 3x: cerca de R$ 49,80".
type AnticipationExample struct {
	Installments int          `json:"installments"`
	Amount       shared.Money `json:"amount"`
	Cost         shared.Money `json:"cost"`
}

// AnticipationEstimate is the note by "Antecipação automática do cartão"
// (ADR 0048 section 5): the rates that price anticipation, their source
// ("table" reads "(estimado)"), whether Asaas reported a suspect rate, and
// the examples.
type AnticipationEstimate struct {
	CardOneMonthlyBasisPoints         int                       `json:"cardOneMonthlyBasisPoints"`
	CardInstallmentMonthlyBasisPoints int                       `json:"cardInstallmentMonthlyBasisPoints"`
	Source                            charge.AnticipationSource `json:"source"`
	Suspect                           bool                      `json:"suspect"`
	SuspectBasisPoints                *int                      `json:"suspectBasisPoints,omitempty"`
	Examples                          []AnticipationExample     `json:"examples"`
}

func newAnticipationEstimate(e *appcharge.AnticipationEstimate) *AnticipationEstimate {
	if e == nil {
		return nil
	}
	out := &AnticipationEstimate{
		CardOneMonthlyBasisPoints: e.Rates.OneBP(), CardInstallmentMonthlyBasisPoints: e.Rates.InstallmentBP(),
		Source: e.Rates.Source(), Suspect: e.Rates.Suspect(), Examples: make([]AnticipationExample, 0, len(e.Examples)),
	}
	if e.SuspectBP > 0 {
		bp := e.SuspectBP
		out.SuspectBasisPoints = &bp
	}
	for _, x := range e.Examples {
		out.Examples = append(out.Examples, AnticipationExample(x))
	}
	return out
}

// PaymentAccount is the PaymentAccount schema: the owner's Pagamento screen.
// It never carries the key, the webhook reference or its token.
type PaymentAccount struct {
	Exists                bool                     `json:"exists"`
	ID                    *shared.PaymentAccountID `json:"id,omitempty"`
	State                 *string                  `json:"state,omitempty"`
	Reason                *string                  `json:"reason,omitempty"`
	Approved              bool                     `json:"approved"`
	Anticipation          bool                     `json:"anticipation"`
	AnticipationAvailable bool                     `json:"anticipationAvailable"`
	AnticipationCost      *AnticipationCost        `json:"anticipationCost"`
	AnticipationEstimate  *AnticipationEstimate    `json:"anticipationEstimate"`
	AnticipationPayer     *string                  `json:"anticipationPayer,omitempty"`
	FeeBasisPoints        int                      `json:"feeBasisPoints"`
	InstallmentCost       *string                  `json:"installmentCost,omitempty"`
	OwnRates              bool                     `json:"ownRates"`
	CardRates             *CardRates               `json:"cardRates,omitempty"`
	TermsAccepted         int                      `json:"termsAccepted"`
	TermsCurrent          int                      `json:"termsCurrent"`
	TermsLabel            string                   `json:"termsLabel"`
	NeedsTerms            bool                     `json:"needsTerms"`
	Minimum               shared.Money             `json:"minimum"`
}

// NewPaymentAccount maps the account view.
func NewPaymentAccount(v appcharge.AccountView) PaymentAccount {
	out := PaymentAccount{
		Exists: v.Exists, Approved: v.Approved, Anticipation: v.Anticipation, AnticipationAvailable: v.AnticipationAvailable,
		OwnRates: v.OwnRates, TermsAccepted: v.TermsAccepted, TermsCurrent: v.TermsCurrent, NeedsTerms: v.NeedsTerms, Minimum: v.Minimum,
		FeeBasisPoints: v.FeeRate.BasisPoints(), AnticipationEstimate: newAnticipationEstimate(v.AnticipationEstimate),
	}
	out.TermsLabel, _ = appcharge.TermsLabel(v.TermsCurrent)
	if c := v.AnticipationCost; c != nil {
		out.AnticipationCost = &AnticipationCost{CardOneMonthlyBasisPoints: c.OneBP, CardInstallmentMonthlyBasisPoints: c.InstallmentBP}
	}
	if !v.Exists {
		return out
	}
	id := v.ID
	state := string(v.State)
	out.ID, out.State = &id, &state
	if v.Reason != "" {
		out.Reason = &v.Reason
	}
	if v.InstallmentCost != "" {
		cost := string(v.InstallmentCost)
		out.InstallmentCost = &cost
	}
	if v.AnticipationPayer != "" {
		payer := string(v.AnticipationPayer)
		out.AnticipationPayer = &payer
	}
	if bands := v.Rates.Bands(); len(bands) > 0 {
		table := &CardRates{Bands: make([]CardRateBand, 0, len(bands))}
		table.Fixed, _ = shared.NewMoney(v.Rates.FixedCents(), appcharge.Currency)
		for _, b := range bands {
			table.Bands = append(table.Bands, CardRateBand{UpTo: b.UpTo, BasisPoints: b.BasisPoints})
		}
		out.CardRates = table
	}
	return out
}

// MonthFee is one row of "Taxa do Encomendo › Ver por mês".
type MonthFee struct {
	Month       shared.CivilDate `json:"month"`
	Payments    int              `json:"payments"`
	Received    shared.Money     `json:"received"`
	Fee         shared.Money     `json:"fee"`
	FeeReturned shared.Money     `json:"feeReturned"`
}

// MonthFeeList is the MonthFees schema.
type MonthFeeList struct {
	Items []MonthFee `json:"items"`
}

// NewMonthFeeList maps the owner's report.
func NewMonthFeeList(in []appcharge.MonthFeeView) MonthFeeList {
	out := MonthFeeList{Items: make([]MonthFee, 0, len(in))}
	for _, m := range in {
		out.Items = append(out.Items, MonthFee(m))
	}
	return out
}

// CreateChargeRequest is POST /api/v1/admin/orders/{orderId}/charges. The
// amount is never sent: it is what the order still owes of the kind.
type CreateChargeRequest struct {
	Kind *string `json:"kind"`
}

// Input returns the use case's input, or a ValidationError naming kind.
func (r CreateChargeRequest) Input(id shared.OrderID, key appshared.IdempotencyKey) (appcharge.CreateChargeInput, error) {
	var f fields
	kind := order.PaymentKind(need(&f, r.Kind, "kind"))
	return appcharge.CreateChargeInput{Order: id, Kind: kind, Key: key}, f.err()
}

// RefundChargeRequest is POST /api/v1/admin/orders/{orderId}/charges/{chargeId}/refund.
// AmountCents is what goes back towards the order; left out, it refunds
// everything the payment still holds.
type RefundChargeRequest struct {
	AttemptID   *string `json:"attemptId"`
	AmountCents *int64  `json:"amountCents"`
}

// Input returns the use case's request, or a ValidationError. A zero or
// negative amount is refused here, because the use case reads zero as "all".
func (r RefundChargeRequest) Input(id shared.ChargeID, key appshared.IdempotencyKey) (appcharge.RefundRequest, error) {
	var f fields
	in := appcharge.RefundRequest{Charge: id, Attempt: needID[shared.ChargeAttemptID](&f, r.AttemptID, "attemptId"), Key: key}
	if r.AmountCents != nil {
		if *r.AmountCents <= 0 {
			f.add("amountCents", "Informe um valor maior que zero.")
		} else {
			in.Amount, _ = shared.NewMoney(*r.AmountCents, appcharge.Currency)
		}
	}
	return in, f.err()
}

// ChargeAttempt is one Pix code or card try of a Cobrança. Fee and
// FeeRefunded, the Taxa do Encomendo, are the owner's alone: the use case
// leaves them nil for every other role, and they are omitted.
type ChargeAttempt struct {
	ID            shared.ChargeAttemptID `json:"id"`
	Method        charge.Method          `json:"method"`
	Installments  int                    `json:"installments"`
	Amount        shared.Money           `json:"amount"`
	CardSurcharge shared.Money           `json:"cardSurcharge"`
	Total         shared.Money           `json:"total"`
	State         charge.AttemptState    `json:"state"`
	Refunded      shared.Money           `json:"refunded"`
	PaymentID     *shared.PaymentID      `json:"paymentId"`
	PixExpiresAt  *time.Time             `json:"pixExpiresAt"`
	CreatedAt     time.Time              `json:"createdAt"`
	Fee           *shared.Money          `json:"fee,omitempty"`
	FeeRefunded   *shared.Money          `json:"feeRefunded,omitempty"`
	// AnticipationCents and AnticipationEstimated are what anticipating a
	// card made with anticipation on costs the store, and whether the
	// server's table priced it: the owner's alone, like the fee, and absent
	// for a Pix or a card made with anticipation off (ADR 0048 section 5).
	AnticipationCents     *int64 `json:"anticipationCents,omitempty"`
	AnticipationEstimated *bool  `json:"anticipationEstimated,omitempty"`
	// Refundable is the most "Devolver pelo Asaas" may ask for now ("Até R$
	// {máximo}"), zero while the payment holds no money; RefundWholeOnly is
	// true for a card in installments ("Cartão parcelado: só devolução
	// total.").
	Refundable      shared.Money `json:"refundable"`
	RefundWholeOnly bool         `json:"refundWholeOnly"`
}

// ChargeEvent is one line about a Cobrança: made, cancelled, a refund asked.
// By is null for the system (a cancellation after the order changed).
type ChargeEvent struct {
	Kind   appcharge.EventKind `json:"kind"`
	At     time.Time           `json:"at"`
	By     *Actor              `json:"by"`
	Amount shared.Money        `json:"amount"`
}

// OrderCharge is the OrderCharge schema: a Cobrança on the order screen.
type OrderCharge struct {
	ID          shared.ChargeID   `json:"id"`
	OrderID     shared.OrderID    `json:"orderId"`
	Kind        order.PaymentKind `json:"kind"`
	Amount      shared.Money      `json:"amount"`
	Origin      charge.Origin     `json:"origin"`
	State       charge.State      `json:"state"`
	ExpiresAt   *time.Time        `json:"expiresAt"`
	CreatedBy   *shared.UserID    `json:"createdBy"`
	CreatedAt   time.Time         `json:"createdAt"`
	NeedsRefund bool              `json:"needsRefund"`
	Attempts    []ChargeAttempt   `json:"attempts"`
	Events      []ChargeEvent     `json:"events"`
}

// NewOrderCharge maps a Cobrança for staff.
func NewOrderCharge(v appcharge.OrderCharge) OrderCharge {
	out := OrderCharge{
		ID: v.ID, OrderID: v.Order, Kind: v.Kind, Amount: v.Amount, Origin: v.Origin, State: v.State, CreatedAt: v.CreatedAt,
		NeedsRefund: v.NeedsRefund, Attempts: make([]ChargeAttempt, 0, len(v.Attempts)), Events: make([]ChargeEvent, 0, len(v.Events)),
	}
	for _, e := range v.Events {
		ev := ChargeEvent{Kind: e.Kind, At: e.At.UTC(), Amount: e.Amount}
		if !e.By.IsZero() {
			ev.By = &Actor{ID: e.By, Name: e.ByName}
		}
		out.Events = append(out.Events, ev)
	}
	if !v.ExpiresAt.IsZero() {
		out.ExpiresAt = &v.ExpiresAt
	}
	if !v.CreatedBy.IsZero() {
		out.CreatedBy = &v.CreatedBy
	}
	for _, a := range v.Attempts {
		at := ChargeAttempt{
			ID: a.ID, Method: a.Method, Installments: a.Installments, Amount: a.Amount, CardSurcharge: a.CardCost, Total: a.Total,
			State: a.State, Refunded: a.Refunded, CreatedAt: a.CreatedAt, Fee: a.Fee, FeeRefunded: a.FeeRefunded,
			Refundable: a.Refundable, RefundWholeOnly: a.RefundWholeOnly,
		}
		if !a.Payment.IsZero() {
			at.PaymentID = &a.Payment
		}
		if !a.PixExpiresAt.IsZero() {
			at.PixExpiresAt = &a.PixExpiresAt
		}
		if a.Anticipation != nil {
			cents, estimated := a.Anticipation.Cents(), a.AnticipationEstimated
			at.AnticipationCents, at.AnticipationEstimated = &cents, &estimated
		}
		out.Attempts = append(out.Attempts, at)
	}
	return out
}

// OrderChargeList is the OrderChargeList schema: the Cobranças, and what the
// order screen needs to offer "Cobrar pelo Asaas" (never the account's
// details).
type OrderChargeList struct {
	Items    []OrderCharge `json:"items"`
	Approved bool          `json:"approved"`
	Minimum  shared.Money  `json:"minimum"`
}

// NewOrderChargeList maps the order's Cobranças and the store's status.
func NewOrderChargeList(in []appcharge.OrderCharge, st appcharge.StatusView) OrderChargeList {
	out := OrderChargeList{Items: make([]OrderCharge, 0, len(in)), Approved: st.Approved, Minimum: st.Minimum}
	for _, c := range in {
		out.Items = append(out.Items, NewOrderCharge(c))
	}
	return out
}

// PaymentAttention is one online payment that needs the store: it carries
// no fee.
type PaymentAttention struct {
	ChargeID  shared.ChargeID        `json:"chargeId"`
	AttemptID shared.ChargeAttemptID `json:"attemptId"`
	OrderID   shared.OrderID         `json:"orderId"`
	Number    string                 `json:"number"`
	// CustomerName is the order's customer, for Hoje's line.
	CustomerName string                  `json:"customerName"`
	Kind         appcharge.AttentionKind `json:"kind"`
	Amount       shared.Money            `json:"amount"`
	Since        time.Time               `json:"since"`
	// OrderCancelled says the order was cancelled before the payment
	// arrived (ADR 0046); absent when false.
	OrderCancelled bool `json:"orderCancelled,omitempty"`
}

// PaymentAttentionList is the PaymentAttentionList schema.
type PaymentAttentionList struct {
	Items []PaymentAttention `json:"items"`
}

// NewPaymentAttentionList maps Hoje's "A devolver" and "Contestada".
func NewPaymentAttentionList(in []appcharge.AttentionView) PaymentAttentionList {
	out := PaymentAttentionList{Items: make([]PaymentAttention, 0, len(in))}
	for _, a := range in {
		out.Items = append(out.Items, PaymentAttention{
			ChargeID: a.Charge, AttemptID: a.Attempt, OrderID: a.Order, Number: a.Number, CustomerName: a.CustomerName, Kind: a.Kind, Amount: a.Amount, Since: a.Since,
			OrderCancelled: a.OrderCancelled,
		})
	}
	return out
}
