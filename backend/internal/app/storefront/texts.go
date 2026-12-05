package storefront

import (
	"fmt"
	"strings"

	apporder "github.com/bergsantana/encomendo/backend/internal/app/order"
	"github.com/bergsantana/encomendo/backend/internal/domain/order"
	"github.com/bergsantana/encomendo/backend/internal/domain/portal"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// ConfirmationFacts is everything the confirmation email may say. It has no
// field for the typed name, the note, the phone, the address or what the
// store knows of the customer, so the email cannot carry them (ADR 0033, The
// confirmation email), and none for a supplier, a cost or an alert.
type ConfirmationFacts struct {
	Store, Number string
	Lines         []apporder.StoreQuoteLine
	Total         shared.Money
	// Handover, Freight and Shipping say how it goes: a delivery with an
	// option reads "Frete R$ {valor} ({opção}, chega em até {n} dias úteis
	// depois de enviado)", and one with none "Frete a combinar com a loja".
	// The Total includes the frete and the Deposit does not (ADR 0038).
	Handover order.Handover
	Freight  shared.Money
	Shipping *apporder.StoreShippingChoice
	Deposit  shared.Money
	Pix      *PixView
	// PayOnline replaces the PIX key by a line sending the client to the
	// order's link, where the sinal is paid through the store's Asaas account.
	PayOnline bool
	// NoDepositDue is an order that asks for no sinal (ADR 0039 section 9):
	// the email says it is confirmed and has no sinal line.
	NoDepositDue bool
	TrackingURL  string
	ReadyBy      shared.CivilDate
	// Checkout is the payment the order waits for under "Pagar ao fazer o
	// pedido" (ADR 0046): the email asks it within 24 hours on the order's
	// link, and shows no PIX key.
	Checkout *apporder.StoreCheckoutView
}

// BuildConfirmation writes the confirmation email of a store page order:
// its subject "Pedido P-0231 na {loja}" and its body, in the words of
// docs/product/design-document.md (Pedido feito). It is pure: the adapter
// only sends what it returns. Line breaks in the store's name or an item's
// name are replaced by spaces, so no text can start a new header.
func BuildConfirmation(f ConfirmationFacts) (subject, body string) {
	subject = fmt.Sprintf("Pedido %s na %s", f.Number, oneLine(f.Store))
	var b strings.Builder
	fmt.Fprintf(&b, "Recebemos seu pedido %s na %s.\n\n", f.Number, oneLine(f.Store))
	for _, l := range f.Lines {
		writeLine(&b, l)
	}
	writeFreight(&b, f)
	fmt.Fprintf(&b, "\nTotal %s\n", f.Total.PtBR())
	if f.Checkout != nil {
		writeCheckout(&b, f)
		return subject, b.String()
	}
	switch {
	case f.NoDepositDue:
		b.WriteString("\nSeu pedido está confirmado.\n")
	case f.PayOnline:
		fmt.Fprintf(&b, "Sinal para confirmar %s\n\nPague o sinal pelo link do pedido: %s\n", f.Deposit.PtBR(), f.TrackingURL)
	default:
		fmt.Fprintf(&b, "Sinal para confirmar %s\n", f.Deposit.PtBR())
	}
	if f.Pix != nil && !f.NoDepositDue && !f.PayOnline {
		fmt.Fprintf(&b, "\nChave PIX (%s): %s\n", pixKindLabel(f.Pix.Kind), f.Pix.Key)
		if f.Pix.Receiver != "" {
			fmt.Fprintf(&b, "Nome: %s\n", oneLine(f.Pix.Receiver))
		}
	}
	fmt.Fprintf(&b, "\nAcompanhe seu pedido: %s\n", f.TrackingURL)
	switch {
	case f.ReadyBy.IsZero():
	case f.NoDepositDue:
		fmt.Fprintf(&b, "\nPronto até %s.\n", formatDate(f.ReadyBy))
	default:
		fmt.Fprintf(&b, "\nPronto até %s, se o sinal for pago hoje. A data é confirmada quando a loja recebe o sinal.\n",
			formatDate(f.ReadyBy))
	}
	return subject, b.String()
}

// writeFreight writes the frete line after the items: only for a delivery.
func writeFreight(b *strings.Builder, f ConfirmationFacts) {
	if f.Handover != order.HandoverDelivery {
		return
	}
	if f.Shipping == nil {
		b.WriteString("\nFrete a combinar com a loja\n")
		return
	}
	price := f.Freight.PtBR()
	if f.Freight.IsZero() {
		price = "grátis"
	}
	fmt.Fprintf(b, "\nFrete %s (%s, %s)\n", price, oneLine(f.Shipping.Name), DaysText(f.Shipping.Days))
}

// DaysText is the carrier's time in the store's words: "chega em até 3 dias
// úteis depois de enviado", "chega em até 1 dia útil depois de enviado" and,
// for none, "chega no dia em que é enviado" (docs/product/design-document.md,
// Changes to Novo pedido).
func DaysText(n int) string {
	switch n {
	case 0:
		return "chega no dia em que é enviado"
	case 1:
		return "chega em até 1 dia útil depois de enviado"
	}
	return fmt.Sprintf("chega em até %d dias úteis depois de enviado", n)
}

// writeLine writes one cart line in plain words: a kit with its items under
// it, or a loose item.
func writeLine(b *strings.Builder, l apporder.StoreQuoteLine) {
	indent := ""
	if l.Kit != nil {
		fmt.Fprintf(b, "Kit %s\n", oneLine(l.Kit.Name))
		indent = "  "
	}
	for _, it := range l.Items {
		fmt.Fprintf(b, "%s- %d× %s", indent, it.Quantity, oneLine(it.Name))
		if len(it.Options) > 0 {
			fmt.Fprintf(b, " (%s)", oneLine(strings.Join(it.Options, "; ")))
		}
		b.WriteString("\n")
	}
}

// receiptText is the text of "Enviar o comprovante pelo WhatsApp" to the
// store, naming the order and the sinal; without a PIX key the receipt
// sentence is left out ("Falar com a loja"). It carries no name: the
// stored customer's cannot leak, and the typed one is not needed.
func receiptText(number string, deposit shared.Money, hasPix bool) string {
	text := fmt.Sprintf("Olá! Fiz o pedido %s pela página da loja.", number)
	if hasPix {
		text += fmt.Sprintf(" Segue o comprovante do sinal de %s.", deposit.PtBR())
	}
	return text
}

// TrackingText is the text of "Falar com a loja" on a tracked order.
func TrackingText(number string) string {
	return fmt.Sprintf("Olá! Sobre o pedido %s.", number)
}

// StoreText is the text of "Falar com a loja" in the header of the page.
const StoreText = "Olá! Vim pela página da loja."

// pixKindLabel names a key's type for people.
func pixKindLabel(k portal.PixKind) string {
	switch k {
	case portal.PixCPF:
		return "CPF"
	case portal.PixCNPJ:
		return "CNPJ"
	case portal.PixEmail:
		return "e-mail"
	case portal.PixPhone:
		return "telefone"
	case portal.PixRandom:
		return "chave aleatória"
	default:
		return string(k)
	}
}

// oneLine replaces line breaks and tabs by spaces.
func oneLine(s string) string {
	return strings.Join(strings.Fields(s), " ")
}

// formatDate writes a day as "dd/mm/aaaa".
func formatDate(d shared.CivilDate) string {
	s := d.String()
	if len(s) != len("2006-01-02") {
		return ""
	}
	return s[8:10] + "/" + s[5:7] + "/" + s[0:4]
}

// writeCheckout ends the email of an order awaiting its payment at checkout
// (docs/product/design-document.md, E-mail "Pedido feito"; ADR 0046).
func writeCheckout(b *strings.Builder, f ConfirmationFacts) {
	what := "o pedido"
	if f.Checkout.Kind == order.PaymentDeposit {
		what = "o sinal de " + f.Checkout.Amount.PtBR()
	}
	fmt.Fprintf(b, "\nPague %s em até 24 horas pelo link do pedido: %s. Sem o pagamento, o pedido é cancelado.\n", what, f.TrackingURL)
	if !f.ReadyBy.IsZero() {
		fmt.Fprintf(b, "\nPronto até %s, se for pago hoje.\n", formatDate(f.ReadyBy))
	}
}
