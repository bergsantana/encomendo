package billing_test

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	appbilling "github.com/bergsantana/encomendo/backend/internal/app/billing"
	"github.com/bergsantana/encomendo/backend/internal/app/shared/authz"
	"github.com/bergsantana/encomendo/backend/internal/domain/billing"
	"github.com/bergsantana/encomendo/backend/internal/domain/identity"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// mailbox records the e-mails sent and fails for the addresses in fail.
type mailbox struct {
	sent []appbilling.Notice
	fail map[string]bool
}

func (m *mailbox) SendBillingNotice(_ context.Context, n appbilling.Notice) error {
	if m.fail[n.To.String()] {
		return errors.New("smtp down")
	}
	m.sent = append(m.sent, n)
	return nil
}

// subjects lists the subjects sent so far.
func (m *mailbox) subjects() []string {
	out := make([]string, len(m.sent))
	for i, n := range m.sent {
		out[i] = n.Subject
	}
	return out
}

// owners answers the store's Donos, in a system scope only, as tenancy
// does.
type owners struct{ audience appbilling.Audience }

func (o owners) OwnerAudience(ctx context.Context) (appbilling.Audience, error) {
	if _, err := authz.RequireSystem(ctx); err != nil {
		return appbilling.Audience{}, err
	}
	return o.audience, nil
}

// notices are the world's e-mails to two Donos of "Alta\nRPM", into box.
func (w *world) notices(box *mailbox) *appbilling.Notices {
	w.t.Helper()
	var to []identity.Email
	for _, s := range []string{"dona@altarpm.example", "socio@altarpm.example"} {
		e, err := identity.ParseEmail(s)
		if err != nil {
			w.t.Fatal(err)
		}
		to = append(to, e)
	}
	n, err := appbilling.NewNotices(appbilling.NoticeDeps{
		Repo: w.store, Audience: owners{appbilling.Audience{StoreName: "Alta\nRPM", Recipients: to}}, Mail: box,
		Tx: w.tx, Clock: w.clock, IDs: w.ids, AdminOrigin: "https://painel.encomendo.test",
	})
	if err != nil {
		w.t.Fatal(err)
	}
	return n
}

func wantSent(t *testing.T, box *mailbox, n int, subject string, body ...string) {
	t.Helper()
	if len(box.sent) != n {
		t.Fatalf("sent %d e-mails (%v), want %d", len(box.sent), box.subjects(), n)
	}
	for _, m := range box.sent {
		if m.Subject != subject {
			t.Errorf("subject = %q, want %q", m.Subject, subject)
		}
		for _, b := range append(body, "Alta RPM", "https://painel.encomendo.test/configuracoes/plano") {
			if !strings.Contains(m.Body, b) {
				t.Errorf("body lacks %q:\n%s", b, m.Body)
			}
		}
		if strings.Contains(m.Body, "Alta\nRPM") || strings.Contains(m.Body, "982.247") {
			t.Errorf("body carries a raw store name or the document:\n%s", m.Body)
		}
	}
	box.sent = nil
}

func TestNewNotices_NamesWhatIsMissing(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	good := appbilling.NoticeDeps{Repo: w.store, Audience: owners{}, Mail: &mailbox{}, Tx: w.tx, Clock: w.clock, IDs: w.ids,
		AdminOrigin: "http://admin.localhost:8080"}
	if _, err := appbilling.NewNotices(good); err != nil {
		t.Fatalf("a local admin: %v", err)
	}
	for name, edit := range map[string]func(*appbilling.NoticeDeps){
		"no repo":           func(d *appbilling.NoticeDeps) { d.Repo = nil },
		"no audience":       func(d *appbilling.NoticeDeps) { d.Audience = nil },
		"no mail":           func(d *appbilling.NoticeDeps) { d.Mail = nil },
		"plain http":        func(d *appbilling.NoticeDeps) { d.AdminOrigin = "http://painel.encomendo.test" },
		"an origin w/ path": func(d *appbilling.NoticeDeps) { d.AdminOrigin = "https://painel.encomendo.test/x" },
	} {
		d := good
		edit(&d)
		if _, err := appbilling.NewNotices(d); err == nil {
			t.Errorf("%s: built", name)
		}
	}
}

// The trial's start goes to every Dono once (billing_notices), saying what
// happens when nothing is chosen (Q1); only the system sends it.
func TestNotices_TrialStartedOnce(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	box := &mailbox{}
	n := w.notices(box)
	e := billing.TrialStarted{EndsOn: day(t, "2027-03-24")}
	if err := n.TrialStarted(w.sysCtx(), e); err != nil {
		t.Fatal(err)
	}
	wantSent(t, box, 2, "Seu teste grátis do Encomendo começou: 14 dias do Profissional",
		"até 24/03/2027", "Básico mensal (R$ 50,00 por mês e taxa de 1%)")
	if err := n.TrialStarted(w.sysCtx(), e); err != nil || len(box.sent) != 0 {
		t.Errorf("a replay: %v, sent %v", err, box.subjects())
	}
	if err := n.TrialStarted(w.as(w.owner), e); !errors.Is(err, shared.ErrForbidden) {
		t.Errorf("as the owner: %v", err)
	}
}

// A send that reached no Dono fails, records nothing and goes out on the
// relay's retry; one that reached a Dono is done, so the others are not
// sent it twice (ADR 0034).
func TestNotices_AFailedSendIsSentAgain(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	box := &mailbox{fail: map[string]bool{"dona@altarpm.example": true, "socio@altarpm.example": true}}
	n := w.notices(box)
	e := billing.StoreSuspended{Reason: billing.SuspendUnpaid}
	if err := n.StoreSuspended(w.sysCtx(), e); err == nil || strings.Contains(err.Error(), "altarpm") {
		t.Fatalf("every send failed: %v, want an error without the address", err)
	}
	delete(box.fail, "dona@altarpm.example")
	if err := n.StoreSuspended(w.sysCtx(), e); err != nil {
		t.Fatalf("one of two sent: %v", err)
	}
	wantSent(t, box, 1, "Sua loja foi suspensa por falta de pagamento", "Pague a fatura")
	box.fail = nil
	if err := n.StoreSuspended(w.sysCtx(), e); err != nil || len(box.sent) != 0 {
		t.Errorf("after a partial success: %v, sent %v", err, box.subjects())
	}
}

// Remind's notices are sent as they come: Remind recorded each once. The
// trial's end says the fall to Básico mensal, or the plan chosen and its
// first invoice; past due and the warning say the last day to pay.
func TestNotices_Reminders(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	box := &mailbox{}
	n := w.notices(box)
	end := day(t, "2027-03-24")
	chosen := profissionalAnual
	for _, c := range []struct {
		e       appbilling.ReminderDue
		subject string
		body    []string
	}{
		{appbilling.ReminderDue{Kind: appbilling.NoticeTrialEndsIn3Days, On: end, Plan: profissionalMensal},
			"Seu teste grátis do Encomendo termina em 3 dias", []string{"termina em 24/03/2027", "Básico mensal (R$ 50,00 por mês e taxa de 1%)", "desligados"}},
		{appbilling.ReminderDue{Kind: appbilling.NoticeTrialEndsTomorrow, On: end, Plan: profissionalMensal, Chosen: &chosen},
			"Seu teste grátis do Encomendo termina em 1 dia", []string{"segue no Profissional anual", "R$ 800,00, vence em 24/03/2027"}},
		{appbilling.ReminderDue{Kind: appbilling.NoticePastDue, On: day(t, "2027-03-18"), Plan: basicoMensal},
			"Sua fatura do Encomendo venceu", []string{"até 17/03/2027", "suspensa em 18/03/2027"}},
		{appbilling.ReminderDue{Kind: appbilling.NoticeSuspensionWarning, On: day(t, "2027-03-18"), Plan: basicoMensal},
			"Sua loja será suspensa em 2 dias", []string{"até 17/03/2027", "Os dados ficam guardados"}},
	} {
		if err := n.Reminder(w.sysCtx(), c.e); err != nil {
			t.Fatal(err)
		}
		wantSent(t, box, 2, c.subject, c.body...)
	}
	if err := n.Reminder(w.sysCtx(), appbilling.ReminderDue{Kind: "something_new", On: end}); err != nil || len(box.sent) != 0 {
		t.Errorf("an unknown kind: %v, sent %v", err, box.subjects())
	}
}

// An invoice issued is announced while it is open, once; one voided before
// its e-mail went out is owed nothing.
func TestNotices_InvoiceIssued(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	box := &mailbox{}
	n := w.notices(box)
	s, inv := w.dueToday(profissionalMensal)
	e := billing.InvoiceIssued{InvoiceID: inv.ID(), Kind: inv.Kind(), AmountCents: inv.Amount().Cents(), Due: inv.Due()}
	for range 2 {
		if err := n.InvoiceIssued(w.sysCtx(), e); err != nil {
			t.Fatal(err)
		}
	}
	wantSent(t, box, 2, "Sua fatura do Encomendo está disponível",
		"Primeira fatura · Plano Profissional mensal · R$ 110,00 · vence em 10/03/2027")

	other := w.invoice(s, billing.InvoiceProration, profissionalMensal, "2027-03-10", "2027-04-10", "")
	w.store.Seed(s, time.Time{}, other)
	r := w.invoiceRec(other.ID())
	r.State, r.VoidReason = billing.InvoiceStateVoid, billing.VoidReissued
	w.store.Seed(s, time.Time{}, must[*billing.Invoice](t)(billing.RestoreInvoice(r)))
	if err := n.InvoiceIssued(w.sysCtx(), billing.InvoiceIssued{InvoiceID: other.ID(), Due: other.Due()}); err != nil || len(box.sent) != 0 {
		t.Errorf("a void invoice: %v, sent %v", err, box.subjects())
	}
	if err := n.InvoiceIssued(w.sysCtx(), billing.InvoiceIssued{InvoiceID: w.ids.NewID()}); err != nil || len(box.sent) != 0 {
		t.Errorf("an unknown invoice: %v, sent %v", err, box.subjects())
	}
}

// A payment that paid an invoice is thanked once; an invoice not paid is
// owed nothing.
func TestNotices_InvoicePaid(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	box := &mailbox{}
	n := w.notices(box)
	_, inv := w.dueToday(profissionalMensal)
	e := billing.InvoicePaid{InvoiceID: inv.ID()}
	if err := n.InvoicePaid(w.sysCtx(), e); err != nil || len(box.sent) != 0 {
		t.Fatalf("before it is paid: %v, sent %v", err, box.subjects())
	}
	w.deliver(w.paidOnce(inv))
	w.applyEvents()
	for range 2 {
		if err := n.InvoicePaid(w.sysCtx(), e); err != nil {
			t.Fatal(err)
		}
	}
	wantSent(t, box, 2, "Pagamento recebido: sua loja está ativa", "R$ 110,00", "A loja está ativa.")
}

// A duplicate payment's refund says the whole amount given back, the card's
// surcharge included (C23).
func TestNotices_PaymentRefunded(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	box := &mailbox{}
	n := w.notices(box)
	_, inv := w.dueToday(profissionalAnual)
	first := w.paidOnce(inv)
	must[appbilling.PayView](t)(w.pay(inv, appbilling.PayCardInstallments, 3, "card"))
	second := w.paymentFor(inv, billing.PaymentInstallments)
	w.asaas.Pay(second.Asaas.PaymentID, billing.MethodCard, w.clock.Now())
	w.deliver(first)
	w.deliver(second.Asaas.PaymentID)
	w.applyEvents()
	var due appbilling.PaymentRefundDue
	for _, e := range w.events.Published() {
		if r, ok := e.(appbilling.PaymentRefundDue); ok {
			due = r
		}
	}
	if due.Payment != second.ID {
		t.Fatalf("refund due = %+v, want the second payment", due)
	}
	total := must[shared.Money](t)(second.Amount.Add(second.Surcharge))
	if err := n.PaymentRefunded(w.sysCtx(), due); err != nil {
		t.Fatal(err)
	}
	wantSent(t, box, 2, "Recebemos um pagamento a mais; devolvemos "+total.PtBR(), "pelo Asaas")
}

// A suspension and a cancel taking effect each have their e-mail, once a
// day.
func TestNotices_SuspendedOrEnded(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	box := &mailbox{}
	n := w.notices(box)
	if err := n.StoreSuspended(w.sysCtx(), billing.StoreSuspended{Reason: billing.SuspendCancelled}); err != nil {
		t.Fatal(err)
	}
	wantSent(t, box, 2, "Sua assinatura do Encomendo terminou", "escolha um plano e pague a fatura")
	if err := n.StoreSuspended(w.sysCtx(), billing.StoreSuspended{Reason: billing.SuspendUnpaid}); err != nil {
		t.Fatal(err)
	}
	wantSent(t, box, 2, "Sua loja foi suspensa por falta de pagamento", "reativar a loja na hora")
	w.clock.Advance(24 * time.Hour)
	if err := n.StoreSuspended(w.sysCtx(), billing.StoreSuspended{Reason: billing.SuspendUnpaid}); err != nil || len(box.sent) != 2 {
		t.Errorf("a suspension the next day: %v, sent %v", err, box.subjects())
	}
}

// A cancel marked is confirmed with its date, in the trial's words during
// the trial; one that took effect at once, or was withdrawn, is owed
// nothing here.
func TestNotices_CancelRequested(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	box := &mailbox{}
	n := w.notices(box)
	on := day(t, "2027-04-01")
	cancel := &billing.CancelFact{EffectiveOn: on, By: w.owner.UserID(), At: w.clock.Now()}
	_, inv := w.activePaid(profissionalMensal, "2027-03-01", "2027-04-01")
	r := w.sub()
	r.Cancel = cancel
	w.store.Seed(must[*billing.Subscription](t)(billing.RestoreSubscription(r)), time.Time{}, inv)
	e := billing.CancelRequested{EffectiveOn: on, By: w.owner.UserID()}
	if err := n.CancelRequested(w.sysCtx(), e); err != nil {
		t.Fatal(err)
	}
	wantSent(t, box, 2, "Assinatura cancelada: sua loja funciona até 01/04/2027", "o fim do período já pago", "Manter a assinatura")
	if err := n.CancelRequested(w.sysCtx(), billing.CancelRequested{EffectiveOn: day(t, "2027-03-10"), AtOnce: true}); err != nil || len(box.sent) != 0 {
		t.Errorf("at once: %v, sent %v", err, box.subjects())
	}
	if err := n.CancelRequested(w.sysCtx(), billing.CancelRequested{EffectiveOn: day(t, "2027-05-01")}); err != nil || len(box.sent) != 0 {
		t.Errorf("another date than the one pending: %v, sent %v", err, box.subjects())
	}

	trial := newWorld(t)
	tbox := &mailbox{}
	trial.subscription(billing.SubscriptionRecord{
		State: billing.StateTrialing, Plan: profissionalMensal, TrialEndsOn: day(t, "2027-03-20"),
		Cancel: &billing.CancelFact{EffectiveOn: day(t, "2027-03-20"), By: trial.owner.UserID(), At: trial.clock.Now()},
	})
	if err := trial.notices(tbox).CancelRequested(trial.sysCtx(), billing.CancelRequested{EffectiveOn: day(t, "2027-03-20")}); err != nil {
		t.Fatal(err)
	}
	wantSent(t, tbox, 2, "Assinatura cancelada: sua loja funciona até 20/03/2027", "O teste grátis", "sem nenhuma cobrança")
}
