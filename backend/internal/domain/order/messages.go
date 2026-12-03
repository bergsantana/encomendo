package order

import (
	"fmt"
	"strings"

	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// MessageFacts is what the WhatsApp texts may say. It has no field for a
// supplier, a cost or an alert, so no message can carry one
// (docs/product/design-document.md, System rules and WhatsApp messages).
type MessageFacts struct {
	Store, CustomerFirstName, Number string
	Total, Deposit, Refund           shared.Money
	OldDate, NewDate                 shared.CivilDate
	Reason                           string
}

// TrackingMessage is the text that sends the tracking link.
func TrackingMessage(f MessageFacts, link string) string {
	return fmt.Sprintf("Olá, %s! Aqui é da %s. Acompanhe seu pedido %s por este link: %s",
		f.CustomerFirstName, f.Store, f.Number, link)
}

// ChargeMessage is the text that asks the client to pay a Cobrança (ADR
// 0039): the sinal or the saldo, by Pix or card, on the order's tracking
// link. Any kind but the sinal reads "saldo".
func ChargeMessage(f MessageFacts, kind PaymentKind, amount shared.Money, link string) string {
	what := "saldo"
	if kind == PaymentDeposit {
		what = "sinal"
	}
	return fmt.Sprintf("Olá, %s! Aqui é da %s. Você pode pagar o %s do pedido %s, %s, por Pix ou cartão neste link: %s",
		f.CustomerFirstName, f.Store, what, f.Number, amount.PtBR(), link)
}

// CreatedMessage is the text sent with a new order ("Salvar e enviar ao
// cliente"), with its tracking link.
func CreatedMessage(f MessageFacts, link string) string {
	return fmt.Sprintf("Olá, %s! Aqui é da %s. Recebemos seu pedido %s, total %s. O sinal é %s. Acompanhe por este link: %s",
		f.CustomerFirstName, f.Store, f.Number, f.Total.PtBR(), f.Deposit.PtBR(), link)
}

// DateChangedMessage warns the client that the delivery date changed. It
// takes no link: only the create and tracking-link answers carry one (ADR
// 0030, Amendments).
func DateChangedMessage(f MessageFacts) string {
	reason := ""
	if f.Reason != "" {
		reason = " Motivo: " + strings.TrimSuffix(f.Reason, ".") + "."
	}
	return fmt.Sprintf("Olá, %s! Aqui é da %s. A entrega do seu pedido %s mudou de %s para %s.%s Qualquer dúvida, é só responder esta mensagem.",
		f.CustomerFirstName, f.Store, f.Number, formatDate(f.OldDate), formatDate(f.NewDate), reason)
}

// ChangedMessage sums up a change made after a payment, as agreed with the
// client. It takes no link.
func ChangedMessage(f MessageFacts) string {
	refund := ""
	if f.Refund.Cents() > 0 {
		refund = " Valor a devolver: " + f.Refund.PtBR() + "."
	}
	return fmt.Sprintf("Olá, %s! Aqui é da %s. Como combinamos, seu pedido %s foi alterado. Novo total: %s. Entrega prevista: %s.%s Qualquer dúvida, é só responder esta mensagem.",
		f.CustomerFirstName, f.Store, f.Number, f.Total.PtBR(), formatDate(f.NewDate), refund)
}

// formatDate writes a day as "dd/mm/aaaa".
func formatDate(d shared.CivilDate) string {
	s := d.String()
	if len(s) != len("2006-01-02") {
		return ""
	}
	return s[8:10] + "/" + s[5:7] + "/" + s[0:4]
}
