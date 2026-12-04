package dto

import (
	"time"

	appcharge "github.com/bergsantana/encomendo/backend/internal/app/charge"
	"github.com/bergsantana/encomendo/backend/internal/domain/order"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// The store page's online payment types (ADR 0039 section 2). They carry
// only what the client needs: the amount due, the ways to pay and the
// client's own open Pix code or card link. Never the Taxa do Encomendo, the
// account, who made a Cobrança or what was refunded (rule 7).

// StorePayerRequest is POST .../payment/pix: who pays. The CPF or CNPJ goes
// to Asaas and nowhere else: it is held as a Secret, so it never prints, and
// no response, log line or error repeats it.
type StorePayerRequest struct {
	// ChargeID is the staff Cobrança being paid, from the payment block;
	// left out, the page pays what the order asks now.
	ChargeID *string      `json:"chargeId"`
	Name     string       `json:"name"`
	CPF      documentText `json:"cpf"`
	Email    string       `json:"email"`
	// UseOrderDocument is "Usar o CPF/CNPJ informado no pedido" (ADR 0042).
	UseOrderDocument bool `json:"useOrderDocument"`
}

// StoreCardRequest is POST .../payment/card: StorePayerRequest and the
// number of installments, 1 to 12.
type StoreCardRequest struct {
	StorePayerRequest
	Installments int `json:"installments"`
}

func (r StorePayerRequest) input(token shared.Secret, f *fields) appcharge.PixInput {
	in := appcharge.PixInput{
		Token: token, Payer: appcharge.Payer{Name: r.Name, CPFCNPJ: r.CPF.secret, Email: r.Email, UseOrderDocument: r.UseOrderDocument},
	}
	if r.ChargeID != nil {
		in.Charge = parseID[shared.ChargeID](f, *r.ChargeID, "chargeId")
	}
	return in
}

// PixInput returns the use case's input for the order with token.
func (r StorePayerRequest) PixInput(token shared.Secret) (appcharge.PixInput, error) {
	var f fields
	in := r.input(token, &f)
	return in, f.err()
}

// CardInput returns the use case's input for the order with token.
func (r StoreCardRequest) CardInput(token shared.Secret) (appcharge.CardInput, error) {
	var f fields
	in := appcharge.CardInput{PixInput: r.input(token, &f), Installments: r.Installments}
	return in, f.err()
}

// StorePaymentDue is what the page asks the client to pay now.
type StorePaymentDue struct {
	Kind   order.PaymentKind `json:"kind"`
	Amount shared.Money      `json:"amount"`
	// ChargeID is set for a Cobrança the store created, with the time it
	// stops being payable.
	ChargeID  *shared.ChargeID `json:"chargeId,omitempty"`
	ExpiresAt *time.Time       `json:"expiresAt,omitempty"`
}

// StoreInstallment is one line of "Em quantas vezes?".
type StoreInstallment struct {
	Count         int          `json:"count"`
	Installment   shared.Money `json:"installment"`
	First         shared.Money `json:"first"`
	Total         shared.Money `json:"total"`
	CardSurcharge shared.Money `json:"cardSurcharge"`
}

// StorePix is a Pix code to show.
type StorePix struct {
	ChargeID  shared.ChargeID        `json:"chargeId"`
	AttemptID shared.ChargeAttemptID `json:"attemptId"`
	Amount    shared.Money           `json:"amount"`
	// Payload is the "copia e cola" text; ImagePNG the QR code, base64 of a
	// PNG with no data: prefix.
	Payload   string     `json:"payload"`
	ImagePNG  string     `json:"imagePng"`
	ExpiresAt *time.Time `json:"expiresAt,omitempty"`
	Expired   bool       `json:"expired"`
}

// StoreCard is where the client goes to type the card.
type StoreCard struct {
	ChargeID      shared.ChargeID        `json:"chargeId"`
	AttemptID     shared.ChargeAttemptID `json:"attemptId"`
	InvoiceURL    string                 `json:"invoiceUrl"`
	Installments  int                    `json:"installments"`
	Amount        shared.Money           `json:"amount"`
	CardSurcharge shared.Money           `json:"cardSurcharge"`
	Total         shared.Money           `json:"total"`
	ReturnDropped bool                   `json:"returnDropped"`
}

// StorePayment is the payment block of the confirmation, tracking page and
// Minhas encomendas.
type StorePayment struct {
	Enabled            bool               `json:"enabled"`
	Number             string             `json:"number"`
	Due                *StorePaymentDue   `json:"due"`
	Minimum            shared.Money       `json:"minimum"`
	BelowMinimum       bool               `json:"belowMinimum"`
	Installments       []StoreInstallment `json:"installments"`
	ClientPaysInterest bool               `json:"clientPaysInterest"`
	Pix                *StorePix          `json:"pix"`
	Card               *StoreCard         `json:"card"`
}

// NewStorePayment maps the payment block.
func NewStorePayment(v appcharge.OptionsView) StorePayment {
	out := StorePayment{
		Enabled: v.Enabled, Number: v.Number, Minimum: v.Minimum, BelowMinimum: v.BelowMinimum,
		ClientPaysInterest: v.ClientPaysInterest, Installments: make([]StoreInstallment, 0, len(v.Installments)),
	}
	if d := v.Due; d != nil {
		due := &StorePaymentDue{Kind: d.Kind, Amount: d.Amount}
		if !d.Charge.IsZero() {
			id := d.Charge
			due.ChargeID = &id
		}
		if !d.ExpiresAt.IsZero() {
			at := d.ExpiresAt
			due.ExpiresAt = &at
		}
		out.Due = due
	}
	for _, l := range v.Installments {
		out.Installments = append(out.Installments, StoreInstallment{
			Count: l.Count, Installment: l.Installment, First: l.First, Total: l.Total, CardSurcharge: l.CardCost,
		})
	}
	if v.Pix != nil {
		p := NewStorePix(*v.Pix)
		out.Pix = &p
	}
	if v.Card != nil {
		c := NewStoreCard(*v.Card)
		out.Card = &c
	}
	return out
}

// NewStorePix maps a Pix code.
func NewStorePix(v appcharge.PixView) StorePix {
	out := StorePix{
		ChargeID: v.Charge, AttemptID: v.Attempt, Amount: v.Amount, Payload: v.Payload, ImagePNG: v.ImagePNG, Expired: v.Expired,
	}
	if !v.ExpiresAt.IsZero() {
		at := v.ExpiresAt
		out.ExpiresAt = &at
	}
	return out
}

// NewStoreCard maps a card payment to open.
func NewStoreCard(v appcharge.CardView) StoreCard {
	return StoreCard{
		ChargeID: v.Charge, AttemptID: v.Attempt, InvoiceURL: v.InvoiceURL, Installments: v.Installments, Amount: v.Amount,
		CardSurcharge: v.CardCost, Total: v.Total, ReturnDropped: v.ReturnDropped,
	}
}

// StorePaymentCheck is what a check found.
type StorePaymentCheck struct {
	Recorded  bool `json:"recorded"`
	Seen      bool `json:"seen"`
	Throttled bool `json:"throttled"`
}

// NewStorePaymentCheck maps a check.
func NewStorePaymentCheck(v appcharge.CheckView) StorePaymentCheck {
	return StorePaymentCheck(v)
}
