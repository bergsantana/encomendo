package billing

import (
	"fmt"
	"strings"

	"github.com/bergsantana/encomendo/backend/internal/domain/billing"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// The e-mails to the Dono, in the words of docs/product/design-document.md
// ("Planos e assinatura (ADR 0049)", "E-mails to the Dono"). The subjects
// are the document's; the bodies say the dates, amounts and plans the
// backend computed, and point to Configurações › Plano. None carries the
// Dados de cobrança, an Asaas id or anything of the store's clients.

// noticeFooter closes every e-mail: why it came, and where to act.
func noticeFooter(store, planURL string) string {
	return "Ver o plano e as faturas: " + planURL + "\n\nVocê recebe este e-mail porque é Dono da " + store +
		" no Encomendo.\n"
}

func (n *Notices) trialStartedText(store string, endsOn shared.CivilDate, cat *billing.Catalogue) message {
	body := strings.Join([]string{
		fmt.Sprintf("A %s está no teste grátis do plano Profissional até %s, com Anúncios, Interessados e Campanhas de WhatsApp.",
			store, formatDate(endsOn)),
		fallText(cat) + " Para manter tudo, escolha um plano em Configurações › Plano.",
		noticeFooter(store, n.planURL()),
	}, "\n\n")
	return message{subject: "Seu teste grátis do Encomendo começou: 14 dias do Profissional", body: body}
}

// fallText is what happens at the trial's end with no plan chosen (Q1).
func fallText(cat *billing.Catalogue) string {
	b := cat.FallbackPlan()
	return fmt.Sprintf("Depois do teste, sem um plano escolhido, a loja passa ao Básico mensal (%s por mês e taxa de %s), "+
		"e os anúncios e campanhas são desligados.", b.Price.PtBR(), feeText(b.FeeBasisPoints))
}

// reminderText is the e-mail of one of Remind's notices, false for a kind
// it does not know.
func (n *Notices) reminderText(store string, e ReminderDue, cat *billing.Catalogue) (message, bool) {
	switch e.Kind {
	case NoticeTrialEndsIn3Days, NoticeTrialEndsTomorrow:
		return n.trialEndingText(store, e, cat), true
	case NoticePastDue:
		return message{subject: "Sua fatura do Encomendo venceu", body: strings.Join([]string{
			fmt.Sprintf("A fatura do Encomendo da %s venceu e ainda não foi paga.", store),
			suspensionText(e.On),
			"Pague por Pix, boleto ou cartão em Configurações › Plano.",
			noticeFooter(store, n.planURL()),
		}, "\n\n")}, true
	case NoticeSuspensionWarning:
		return message{subject: "Sua loja será suspensa em 2 dias", body: strings.Join([]string{
			fmt.Sprintf("A fatura do Encomendo da %s continua vencida.", store),
			suspensionText(e.On) + " Suspensa, a equipe não entra, e a página da loja fica no ar sem receber pedidos. Os dados ficam guardados.",
			"Pague por Pix, boleto ou cartão em Configurações › Plano.",
			noticeFooter(store, n.planURL()),
		}, "\n\n")}, true
	}
	return message{}, false
}

// suspensionText says when an unpaid store is suspended: on the grace's
// end, so the last day to pay is the day before.
func suspensionText(graceEnds shared.CivilDate) string {
	return fmt.Sprintf("Se ela não for paga até %s, a loja é suspensa em %s.", formatDate(graceEnds.AddDays(-1)), formatDate(graceEnds))
}

func (n *Notices) trialEndingText(store string, e ReminderDue, cat *billing.Catalogue) message {
	days := 3
	if e.Kind == NoticeTrialEndsTomorrow {
		days = 1
	}
	after := fallText(cat) + " Para manter tudo, escolha um plano em Configurações › Plano."
	if e.Chosen != nil {
		after = "Depois do teste, a loja segue no " + planText(*e.Chosen) + "."
		if p, err := cat.Price(*e.Chosen); err == nil {
			after += fmt.Sprintf(" A primeira fatura, de %s, vence em %s.", p.Price.PtBR(), formatDate(e.On))
		}
	}
	return message{
		subject: fmt.Sprintf("Seu teste grátis do Encomendo termina em %s", daysText(days)),
		body: strings.Join([]string{
			fmt.Sprintf("O teste grátis do Profissional da %s termina em %s.", store, formatDate(e.On)),
			after,
			noticeFooter(store, n.planURL()),
		}, "\n\n"),
	}
}

func (n *Notices) invoiceIssuedText(store string, inv *billing.Invoice) message {
	return message{subject: "Sua fatura do Encomendo está disponível", body: strings.Join([]string{
		fmt.Sprintf("A %s tem uma fatura do Encomendo em aberto.", store),
		fmt.Sprintf("%s · Plano %s · %s · vence em %s", kindText(inv.Kind()), planText(inv.Plan()), inv.Amount().PtBR(),
			formatDate(inv.Due())),
		"Pague por Pix, boleto ou cartão em Configurações › Plano.",
		noticeFooter(store, n.planURL()),
	}, "\n\n")}
}

func (n *Notices) invoicePaidText(store string, inv *billing.Invoice, state billing.State) message {
	subject, status := "Pagamento recebido: sua loja está ativa", "A loja está ativa."
	if state.StoreUnpaid() {
		// A proration paid after its period ended: the period's own invoice
		// is still to pay (billing.Subscription.ApplyPaid).
		subject, status = "Pagamento recebido", "A loja continua suspensa: ainda há uma fatura em aberto."
	}
	return message{subject: subject, body: strings.Join([]string{
		fmt.Sprintf("Recebemos o pagamento de %s da fatura do Encomendo da %s (%s, plano %s).", inv.Amount().PtBR(), store,
			kindText(inv.Kind()), planText(inv.Plan())),
		status,
		noticeFooter(store, n.planURL()),
	}, "\n\n")}
}

func refundText(store string, amount shared.Money, planURL string) message {
	return message{subject: "Recebemos um pagamento a mais; devolvemos " + amount.PtBR(), body: strings.Join([]string{
		fmt.Sprintf("Recebemos um pagamento de %s para uma fatura do Encomendo da %s que já estava paga ou foi cancelada.",
			amount.PtBR(), store),
		"Devolvemos o valor pelo Asaas, pelo mesmo meio do pagamento.",
		noticeFooter(store, planURL),
	}, "\n\n")}
}

func suspendedText(store string, reason billing.SuspendReason, planURL string) message {
	stopped := "A equipe não entra, e a página da loja fica no ar sem receber pedidos. Os dados estão guardados."
	if reason == billing.SuspendCancelled {
		return message{subject: "Sua assinatura do Encomendo terminou", body: strings.Join([]string{
			fmt.Sprintf("A assinatura do Encomendo da %s foi cancelada, e a loja está suspensa.", store),
			stopped + " Os anúncios no ar foram pausados e as campanhas agendadas, canceladas.",
			"Para voltar, escolha um plano e pague a fatura em Configurações › Plano.",
			noticeFooter(store, planURL),
		}, "\n\n")}
	}
	return message{subject: "Sua loja foi suspensa por falta de pagamento", body: strings.Join([]string{
		fmt.Sprintf("A %s foi suspensa porque a fatura do Encomendo não foi paga.", store),
		stopped + " Os anúncios no ar foram pausados e as campanhas agendadas, canceladas.",
		"Pague a fatura em Configurações › Plano para reativar a loja na hora.",
		noticeFooter(store, planURL),
	}, "\n\n")}
}

func cancelText(store string, on shared.CivilDate, trial bool, planURL string) message {
	what := fmt.Sprintf("A %s continua funcionando até %s, o fim do período já pago. Depois disso, a loja fica suspensa: "+
		"a equipe não entra, e a página da loja fica no ar sem receber pedidos. Os dados ficam guardados. O período já pago não é devolvido.",
		store, formatDate(on))
	if trial {
		what = fmt.Sprintf("O teste grátis da %s continua até %s. Depois disso, a loja fica suspensa, sem nenhuma cobrança. "+
			"Os dados ficam guardados.", store, formatDate(on))
	}
	return message{subject: "Assinatura cancelada: sua loja funciona até " + formatDate(on), body: strings.Join([]string{
		what,
		"Mudou de ideia? Toque em Manter a assinatura, em Configurações › Plano, antes dessa data.",
		noticeFooter(store, planURL),
	}, "\n\n")}
}

// planText is a plan as the screens say it: "Profissional mensal".
func planText(r billing.PlanRef) string {
	name := map[billing.PlanKey]string{
		billing.PlanBasico: "Básico", billing.PlanProfissional: "Profissional", billing.PlanAvancado: "Avançado",
	}[r.Key]
	cycle := "mensal"
	if r.Cycle == billing.CycleYearly {
		cycle = "anual"
	}
	return name + " " + cycle
}

// kindText is an invoice's kind as Faturas says it.
func kindText(k billing.InvoiceKind) string {
	switch k {
	case billing.InvoiceFirst:
		return "Primeira fatura"
	case billing.InvoiceRenewal:
		return "Renovação"
	case billing.InvoiceProration:
		return "Mudança de plano"
	default:
		return "Reativação"
	}
}

// feeText writes a rate in basis points as the screens do: "1%", "0,7%",
// "0,85%".
func feeText(bp int) string {
	whole, frac := bp/100, bp%100
	switch {
	case frac == 0:
		return fmt.Sprintf("%d%%", whole)
	case frac%10 == 0:
		return fmt.Sprintf("%d,%d%%", whole, frac/10)
	}
	return fmt.Sprintf("%d,%02d%%", whole, frac)
}

func daysText(n int) string {
	if n == 1 {
		return "1 dia"
	}
	return fmt.Sprintf("%d dias", n)
}

// formatDate writes a day as "dd/mm/aaaa".
func formatDate(d shared.CivilDate) string {
	s := d.String()
	if len(s) != len("2006-01-02") {
		return ""
	}
	return s[8:10] + "/" + s[5:7] + "/" + s[0:4]
}

// oneLine replaces line breaks and tabs by spaces, so a store's name never
// adds a line to an e-mail.
func oneLine(s string) string { return strings.Join(strings.Fields(s), " ") }
