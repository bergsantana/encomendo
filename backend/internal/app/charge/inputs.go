package charge

import (
	"time"

	appshared "github.com/bergsantana/encomendo/backend/internal/app/shared"
	"github.com/bergsantana/encomendo/backend/internal/domain/charge"
	"github.com/bergsantana/encomendo/backend/internal/domain/order"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// OpenAccountInput is the owner's form of "Dados da conta" and the
// acceptance of the terms (ADR 0039 section 1). The CPF or CNPJ is a Secret
// so it never prints; the use case passes it to Asaas and keeps none of it.
type OpenAccountInput struct {
	// Terms is the version the owner accepted; it must be TermsVersion.
	Terms int
	// Name is the person's or the company's name.
	Name  string
	Email string
	// CPFCNPJ is 11 or 14 digits, with or without punctuation.
	CPFCNPJ Secret
	// BirthDate is required for a CPF; CompanyType (MEI, LIMITED,
	// INDIVIDUAL or ASSOCIATION) for a CNPJ.
	BirthDate   time.Time
	CompanyType string
	Phone       string
	MobilePhone string
	// IncomeCents is the monthly income or revenue, in cents of BRL.
	IncomeCents int64
	Street      string
	Number      string
	Complement  string
	District    string
	PostalCode  string
}

// CreateChargeInput is "Cobrar pelo Asaas": what to charge of one order.
type CreateChargeInput struct {
	Order shared.OrderID
	// Kind says what to charge: the sinal still owed, or the saldo.
	Kind order.PaymentKind
	// Key is the Idempotency-Key, required.
	Key appshared.IdempotencyKey
}

// AnticipationPayerInput is "Taxa de antecipação": who pays card
// anticipation (ADR 0048 choice H).
type AnticipationPayerInput struct {
	Payer charge.AnticipationPayer
	// Key is the Idempotency-Key, required.
	Key appshared.IdempotencyKey
}

// RefundRequest is "Devolver pelo Asaas" for one attempt of a charge.
type RefundRequest struct {
	Charge  shared.ChargeID
	Attempt shared.ChargeAttemptID
	// Amount is what goes back, towards the order. The zero Money is
	// everything the payment still holds. The order screen fills it with
	// the order's "Valor a devolver" when it has one.
	Amount shared.Money
	// Key is the Idempotency-Key, required.
	Key appshared.IdempotencyKey
}

// Payer is who pays on the store page. Name is "Nome de quem paga" (the web
// fills it from the order's contact). The CPF or CNPJ goes only to Asaas: it
// is never stored, logged, put in an error or in an event.
// UseOrderDocument is "Usar o CPF/CNPJ informado no pedido" (ADR 0042): the
// order's own document goes to Asaas instead, and CPFCNPJ must be empty.
type Payer struct {
	Name             string
	CPFCNPJ          Secret
	Email            string
	UseOrderDocument bool
}

// PixInput is "Pagar com Pix" for the order with a tracking token.
type PixInput struct {
	Token shared.Secret
	// Charge is the staff Cobrança being paid, from PaymentOptions; zero
	// pays what the order asks now (the sinal, or the whole order when no
	// sinal is due).
	Charge shared.ChargeID
	Payer  Payer
}

// CardInput is "Pagar com cartão": the same, in Installments (1 to 12).
type CardInput struct {
	PixInput
	Installments int
}
