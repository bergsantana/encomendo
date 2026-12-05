package asaas

import (
	"strings"

	appbilling "github.com/bergsantana/encomendo/backend/internal/app/billing"
	"github.com/bergsantana/encomendo/backend/internal/domain/billing"
)

// This file is the one place that holds what the billing client assumes
// about Asaas and has not checked against its sandbox (ADR 0049 section 10),
// as assumptions.go does for the charge adapter (ADR 0039 section 13). Each
// assumption names its sandbox check, to run before BILLING_ENABLED is
// turned on; the check changes this file only, and nothing else in the
// package branches on these.

// Check B1: UNDEFINED on subscriptions.
//
// Assumed: POST /subscriptions accepts billingType UNDEFINED, so the Dono
// picks Pix, boleto or a card on Asaas's invoice page for each renewal. If
// the sandbox refuses it, subscriptions cannot renew with a free choice of
// method and the plan (ADR 0049 section 6) needs another shape; nothing
// else in the adapter reads it.
const undefinedBillingType = "UNDEFINED"

// Check B2: when a subscription's payments are generated.
//
// Assumed: Asaas generates a subscription's payment ahead of its due date,
// not on a day the adapter knows, and SubscriptionPayments lists them, each
// with its subscription id and the subscription's price (the fake generates
// one only on the dev action "Gerar próxima fatura"). The
// adapter never computes a due date from the cycle: the worker reads the
// payments Asaas made and adopts the one an open renewal is due for. The
// webhook asks for PAYMENT_CREATED so a generated payment is seen at once,
// but a lost event only delays it until the worker's daily read.

// Check B3: deleting a subscription.
//
// Assumed nothing: DeleteSubscription only calls DELETE /subscriptions/{id}.
// What Asaas does to the subscription's pending payments is not relied on:
// the worker cancels what it no longer wants and refunds a stray payment
// that gets paid anyway (ADR 0049 sections 5 and 6), so either behaviour is
// safe. A GET on a deleted subscription is read as ErrProviderNotFound
// whether Asaas answers 404 or an object with deleted true.

// Check B4: installments on parent payments.
//
// Assumed: a payment of the parent account with billingType CREDIT_CARD,
// installmentCount 2 to 12 and totalValue (the gross, with the Acréscimo do
// cartão) is accepted with no split, makes one Asaas installment of N
// payments that each carry the externalReference, and answers with the
// first. A card in 1x is one CREDIT_CARD payment with a value. GET
// /payments?externalReference= then lists the N payments.
const cardBillingType = "CREDIT_CARD"

// Check B5: finding a subscription by externalReference.
//
// Assumed: GET /subscriptions?externalReference= filters by the reference
// the subscription was made with. The adapter still compares the reference
// of every answer, so an Asaas that ignored the filter could never return
// another store's subscription: it would answer ErrProviderNotFound and the
// worker would make a new one.

// Check B6: the parent's card rates.
//
// Assumed: GET /myAccount/fees with the parent key answers payment.
// creditCard as it does for a subaccount (check 6, assumptions.go), so
// CardRates reuses AccountFees. A 403, a 404 or an answer with no card
// section is ErrProviderUnsupported and the caller prices with the
// ASAAS_CARD_RATES table.

// Check B7: what the Dono paid with.
//
// Assumed: once a payment of billingType UNDEFINED is paid, Asaas answers
// the real billingType (PIX, BOLETO, CREDIT_CARD or DEBIT_CARD). Until then
// the method is empty. DEBIT_CARD counts as card. If the sandbox keeps
// UNDEFINED, the paid method is unknown and the worker cannot confirm the
// invoice (settle refuses a payment with no valid method).
func methodOf(billingType string) billing.Method {
	switch billingType {
	case "PIX":
		return billing.MethodPix
	case "BOLETO":
		return billing.MethodBoleto
	case "CREDIT_CARD", "DEBIT_CARD":
		return billing.MethodCard
	}
	return ""
}

// Check B8: a lost chargeback.
//
// Assumed: a chargeback the store lost shows as chargeback.status
// DISPUTE_LOST (or DONE, once Asaas took the money back), and when it was
// not disputed the payment turns REFUNDED while its chargeback object
// stays. Those are StatusChargedBack. A chargeback that is requested, in
// dispute, or awaiting its reversal, has not taken the money back: the
// payment is still StatusPaid. A REFUNDED payment with no chargeback object
// is a plain refund.
func lostChargeback(raw, chargebackStatus string, hasChargeback bool) bool {
	switch chargebackStatus {
	case "DISPUTE_LOST", "DONE":
		return true
	}
	return hasChargeback && raw == "REFUNDED"
}

// billingStatusFor maps Asaas's payment status to the port's: what the
// worker branches on. deleted is the payment's own flag.
func billingStatusFor(raw string, deleted bool, chargebackStatus string, hasChargeback bool) appbilling.PaymentStatus {
	if deleted {
		return appbilling.StatusDeleted
	}
	if lostChargeback(raw, chargebackStatus, hasChargeback) {
		return appbilling.StatusChargedBack
	}
	switch raw {
	case "PENDING", "AWAITING_RISK_ANALYSIS":
		return appbilling.StatusPending
	case "CONFIRMED", "RECEIVED", "RECEIVED_IN_CASH",
		"CHARGEBACK_REQUESTED", "CHARGEBACK_DISPUTE", "AWAITING_CHARGEBACK_REVERSAL":
		return appbilling.StatusPaid
	case "REFUNDED":
		return appbilling.StatusRefunded
	}
	return appbilling.StatusOther
}

// Check B9: the parent's webhook.
//
// Assumed: GET /webhooks and POST /webhooks work with the parent key as
// they do in POST /accounts' webhooks array, a webhook is listed with its
// url, and authToken is 32 to 255 characters. EnsureWebhook registers one
// when none has the URL and leaves an existing one alone, even with other
// events or another token: changing those is a manual step on Asaas's
// panel.
const (
	billingWebhookName = "Encomendo assinaturas"
	minWebhookToken    = 32
)

// BillingEvents are the webhook events the billing worker reads a payment
// back for: a payment of the parent account made, confirmed, received,
// overdue, deleted, refunded or charged back. The registration asks for
// exactly these; any other event is not sent, and one that arrives anyway is
// stored and ignored.
func BillingEvents() []string {
	return []string{
		"PAYMENT_CREATED", "PAYMENT_CONFIRMED", "PAYMENT_RECEIVED", "PAYMENT_OVERDUE", "PAYMENT_DELETED",
		"PAYMENT_REFUNDED", "PAYMENT_PARTIALLY_REFUNDED", "PAYMENT_REFUND_IN_PROGRESS",
		"PAYMENT_CHARGEBACK_REQUESTED", "PAYMENT_CHARGEBACK_DISPUTE", "PAYMENT_AWAITING_CHARGEBACK_REVERSAL",
	}
}

// IsBillingEvent reports whether eventType is one of BillingEvents.
func IsBillingEvent(eventType string) bool {
	for _, e := range BillingEvents() {
		if e == eventType {
			return true
		}
	}
	return false
}

// Check B10: what updating a subscription changes.
//
// Assumed: PUT /subscriptions/{id} with updatePendingPayments true changes
// the value and description of the payments already generated and still
// pending, and not their due dates. The worker lists the payments again
// after a change, so a due date that moved too is read, not assumed.
const updatePendingPayments = true

// Check B11: cancelling an installment.
//
// ADR 0049 section 10 names DELETE /installments/{id}; the adapter uses
// DELETE /installments/{id}/payments, the call the charge adapter already
// uses (docs/plans/m10-asaas-api-notes.md, Cancel), because the port says
// "the unpaid payments of an installment" and that call removes only the
// pending and overdue ones, leaving a paid one alone. Both refuse when
// nothing can be removed. A payment or an installment already deleted is
// ErrProviderNotFound.
const installmentCancelPath = "/payments"

// billingCycle is Asaas's cycle word for a plan cycle, empty for an unknown
// one.
func billingCycle(c billing.Cycle) string {
	switch c {
	case billing.CycleMonthly:
		return "MONTHLY"
	case billing.CycleYearly:
		return "YEARLY"
	}
	return ""
}

// cycleOf is the plan cycle of Asaas's word, empty for one the plans do not
// use (WEEKLY, QUARTERLY and the others).
func cycleOf(word string) billing.Cycle {
	switch strings.ToUpper(word) {
	case "MONTHLY":
		return billing.CycleMonthly
	case "YEARLY":
		return billing.CycleYearly
	}
	return ""
}
