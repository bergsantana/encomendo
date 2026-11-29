package storefront

import (
	"fmt"
	"strings"

	apporder "github.com/bergsantana/encomendo/backend/internal/app/order"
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
	Deposit       shared.Money
	Pix           *PixView
	TrackingURL   string
	ReadyBy       shared.CivilDate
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
	fmt.Fprintf(&b, "\nTotal %s\nSinal para confirmar %s\n", formatMoney(f.Total), formatMoney(f.Deposit))
	if f.Pix != nil {
		fmt.Fprintf(&b, "\nChave PIX (%s): %s\n", pixKindLabel(f.Pix.Kind), f.Pix.Key)
		if f.Pix.Receiver != "" {
			fmt.Fprintf(&b, "Nome: %s\n", oneLine(f.Pix.Receiver))
		}
	}
	fmt.Fprintf(&b, "\nAcompanhe seu pedido: %s\n", f.TrackingURL)
	if !f.ReadyBy.IsZero() {
		fmt.Fprintf(&b, "\nPronto até %s, se o sinal for pago hoje. A data é confirmada quando a loja recebe o sinal.\n",
			formatDate(f.ReadyBy))
	}
	return subject, b.String()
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
		text += fmt.Sprintf(" Segue o comprovante do sinal de %s.", formatMoney(deposit))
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

// formatMoney writes an amount the Brazilian way: "R$ 1.234,56". Another
// currency keeps its code in front.
func formatMoney(m shared.Money) string {
	cents := m.Cents()
	sign := ""
	if cents < 0 {
		sign, cents = "-", -cents
	}
	whole := fmt.Sprintf("%d", cents/100)
	var b strings.Builder
	for i, r := range whole {
		if i > 0 && (len(whole)-i)%3 == 0 {
			b.WriteByte('.')
		}
		b.WriteRune(r)
	}
	symbol := m.Currency()
	if symbol == "BRL" {
		symbol = "R$"
	}
	return fmt.Sprintf("%s%s %s,%02d", sign, symbol, b.String(), cents%100)
}

// formatDate writes a day as "dd/mm/aaaa".
func formatDate(d shared.CivilDate) string {
	s := d.String()
	if len(s) != len("2006-01-02") {
		return ""
	}
	return s[8:10] + "/" + s[5:7] + "/" + s[0:4]
}
