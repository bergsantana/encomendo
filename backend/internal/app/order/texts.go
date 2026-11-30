package order

import (
	"fmt"
	"strings"

	"github.com/bergsantana/encomendo/backend/internal/domain/order"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// storeOrderFacts is everything the staff email about a store page order
// says. It has no field for the client's name, phone, email, address or
// note, so the text cannot carry them (docs/product/design-document.md,
// Milestone 8 screens, "E-mail to staff: new store page order").
type storeOrderFacts struct {
	Store      string
	Number     order.Number
	Lines      int // what the client picked: a kit counts as one
	Total      shared.Money
	Deposit    shared.Money // the sinal staff confirm
	OrderURL   string
	AccountURL string
}

// staffNoticeText writes the subject and the body of the email to staff
// about a new store page order, in the wording of the design document.
func staffNoticeText(f storeOrderFacts) (subject, body string) {
	subject = "Novo pedido na página da loja: " + f.Number.String()
	body = strings.Join([]string{
		fmt.Sprintf("A %s recebeu o pedido %s pela página da loja.", oneLine(f.Store), f.Number),
		fmt.Sprintf("%s · Total %s · Sinal a confirmar %s", itemsText(f.Lines), f.Total.PtBR(), f.Deposit.PtBR()),
		"Abrir o pedido: " + f.OrderURL,
		"Você recebe este aviso porque ligou Avisos por e-mail em Minha conta. Para desligar: " + f.AccountURL,
	}, "\n\n") + "\n"
	return subject, body
}

// itemsText counts items the way the email says them: "1 item", "3 itens".
func itemsText(n int) string {
	if n == 1 {
		return "1 item"
	}
	return fmt.Sprintf("%d itens", n)
}

// oneLine replaces line breaks and tabs by spaces, so a store's name can
// never add a line to the email.
func oneLine(s string) string {
	return strings.Join(strings.Fields(s), " ")
}
