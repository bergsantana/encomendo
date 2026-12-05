package asaas

import (
	"strings"
	"time"

	"github.com/bergsantana/encomendo/backend/internal/app/charge"
)

// This file is the one place that holds what the build assumes about Asaas
// and has not checked against its sandbox (ADR 0039 section 13). Each
// assumption names its check, and the sandbox step (plan step 10.12) changes
// this file only; nothing else in the package branches on these.

// Check 1: the payer's CPF or CNPJ.
//
// Assumed: Asaas needs cpfCnpj on the customer to create a payment, so
// CreateCustomer refuses an empty one before the call. If the sandbox shows
// a payment can be created without it, set this to false and the customer is
// created with a name only.
const customerDocumentRequired = true

// Check 2: webhooks.
//
// Assumed: the webhook is registered on the subaccount in the call that
// creates it, sent in order, with these events (Asaas has no wildcard).
// Any other event is stored by the worker and ignored. The names are in
// docs/plans/m10-asaas-api-notes.md, item 4.
const (
	webhookName     = "Encomendo"
	webhookSendType = "SEQUENTIALLY"
	webhookAPIVer   = 3
)

// HandledEvents are the webhook events the worker acts on: payments paid,
// overdue, deleted or refunded, chargebacks, and the account's general
// approval. The webhook registration asks for exactly these.
func HandledEvents() []string {
	return []string{
		"PAYMENT_CONFIRMED", "PAYMENT_RECEIVED", "PAYMENT_OVERDUE", "PAYMENT_DELETED",
		"PAYMENT_REFUNDED", "PAYMENT_PARTIALLY_REFUNDED", "PAYMENT_REFUND_IN_PROGRESS",
		"PAYMENT_CHARGEBACK_REQUESTED", "PAYMENT_CHARGEBACK_DISPUTE", "PAYMENT_AWAITING_CHARGEBACK_REVERSAL",
		"ACCOUNT_STATUS_GENERAL_APPROVAL_APPROVED", "ACCOUNT_STATUS_GENERAL_APPROVAL_AWAITING_APPROVAL",
		"ACCOUNT_STATUS_GENERAL_APPROVAL_PENDING", "ACCOUNT_STATUS_GENERAL_APPROVAL_REJECTED",
	}
}

// IsHandledEvent reports whether eventType is one of HandledEvents.
func IsHandledEvent(eventType string) bool {
	for _, e := range HandledEvents() {
		if e == eventType {
			return true
		}
	}
	return false
}

// Check 3: the split.
//
// Assumed: the Taxa do Encomendo is a fixed value. On a single payment the
// field is fixedValue; on an installment payment it is totalFixedValue, the
// total across the installments, which Asaas spreads (fixedValue would be
// charged on every installment). What a refund does to the split follows the
// splitRefunds the caller names.
type splitField string

const (
	splitFixedValue      splitField = "fixedValue"
	splitTotalFixedValue splitField = "totalFixedValue"
)

// splitFieldFor picks the field that carries the fee for a payment in n
// installments.
func splitFieldFor(installments int) splitField {
	if installments > 1 {
		return splitTotalFixedValue
	}
	return splitFixedValue
}

// Check 4: the return URL.
//
// Assumed: callback.successUrl must be on the account's registered site, so
// the store's site is set to its page's address when the account is opened
// (AccountInput.Site) and the successUrl is a tracking page on the same
// host. If Asaas refuses the callback, the payment is created again without
// it and ProviderPayment.ReturnDropped is set (answer 22). The text Asaas
// uses for that refusal is not known, so any refusal that names the
// callback counts.
func refusesCallback(r *charge.RefusedError) bool {
	text := strings.ToLower(strings.Join(r.Codes, " ") + " " + strings.Join(r.Reasons, " "))
	return strings.Contains(text, "successurl") || strings.Contains(text, "callback")
}

// Check 5: card installments.
//
// Assumed: a card in N installments is one Asaas installment holding N
// payments, each with its own events. The adapter reads them with
// ListInstallmentPayments, in pages of this size (the most Asaas allows),
// and the use case decides when the whole card is paid; it handles both
// "one confirmation" and "one per installment" (ADR 0039 section 13).
const installmentPageSize = 100

// Check 6: the account's own card fees.
//
// Assumed: GET /myAccount/fees answers with the card rates (payment.
// creditCard) for a subaccount's key. A 403 or 404, or an answer with no card
// section, is app/charge.ErrUnsupported and the caller uses the configured
// table. Percentages come as numbers in percent and are kept in basis points.
// A discounted rate applies until its expiry.
const feesPercentScale = 2

// Check 7: automatic anticipation.
//
// Assumed: GET and PUT /anticipations/configurations exist for the
// subaccount's key. A 403 or 404 is ErrUnsupported, which hides the switch.

// Check 8: Pix and its expiry.
//
// Assumed: every Asaas payment is due on the day it is made, in the store's
// time zone, so the Pix code is valid until the end of that day when the
// account has no Pix key. The expiry always comes from Asaas's answer. A due
// date in the past is set to today because Asaas refuses it (invalid_dueDate).
func dueDateFor(now, requested time.Time) time.Time {
	today := dateOf(now)
	if requested.IsZero() {
		return today
	}
	if d := dateOf(requested); !d.Before(today) {
		return d
	}
	return today
}

// Check 9: a CPF or CNPJ that already has an Asaas account.
//
// Assumed: Asaas refuses it with a 400 whose description names the CPF or
// CNPJ and says it is already taken ("O CPF/CNPJ informado já está em uso",
// "já possui uma conta"). CreateAccount marks such a refusal DocumentTaken,
// so the owner reads that the document already has an account and is
// pointed to support (ADR 0047, choice I). Any other refusal is read as is,
// in "O Asaas recusou estes dados: {motivo}.". A wrong guess here only
// changes which of the two sentences the owner reads.
func documentTaken(r *charge.RefusedError) bool {
	for _, reason := range r.Reasons {
		text := strings.ToLower(reason)
		names := strings.Contains(text, "cpf") || strings.Contains(text, "cnpj")
		taken := strings.Contains(text, "já") || strings.Contains(text, "em uso") || strings.Contains(text, "already")
		if names && taken {
			return true
		}
	}
	return false
}

// MinPaymentCents is the least an online payment may be, R$ 5,00, until the
// sandbox shows Asaas's own minimum. The use cases read it to offer the
// manual flow below it; the adapter does not enforce it, Asaas answers 400.
const MinPaymentCents = 500

// accountStateFor maps Asaas's account statuses to the state the owner sees:
//
//	general APPROVED            -> approved
//	general REJECTED            -> rejected
//	general AWAITING_APPROVAL   -> under_review
//	general PENDING             -> awaiting_documents, unless every part that
//	                               is not approved is awaiting review
//	                               (nothing pending, something being
//	                               reviewed), which is under_review
//
// Asaas's guide says general PENDING covers "still pending, in review or
// rejected", so the parts break the tie (docs item 3). An unknown word is
// treated as pending, the safe side: the store keeps the manual flow.
func accountStateFor(general, commercial, bank, documentation string) charge.AccountState {
	switch general {
	case "APPROVED":
		return charge.AccountApproved
	case "REJECTED":
		return charge.AccountRejected
	case "AWAITING_APPROVAL":
		return charge.AccountUnderReview
	}
	reviewing := false
	for _, part := range []string{commercial, bank, documentation} {
		switch part {
		case "PENDING", "REJECTED", "":
			return charge.AccountAwaitingDocuments
		case "AWAITING_APPROVAL":
			reviewing = true
		}
	}
	if reviewing {
		return charge.AccountUnderReview
	}
	return charge.AccountAwaitingDocuments
}
