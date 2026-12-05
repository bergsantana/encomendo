package billing

import (
	"context"
	"encoding/hex"
	"errors"
	"fmt"
	"net/url"
	"strings"

	appshared "github.com/bergsantana/encomendo/backend/internal/app/shared"
	"github.com/bergsantana/encomendo/backend/internal/app/shared/authz"
	"github.com/bergsantana/encomendo/backend/internal/domain/billing"
	"github.com/bergsantana/encomendo/backend/internal/domain/identity"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// The e-mails of events (docs/product/design-document.md, "E-mails to the
// Dono"), recorded in billing_notices once sent, besides Remind's dated
// ones. Those about one invoice or payment carry its id in the kind
// (NoticeKind.about), so two invoices due the same day are two e-mails.
const (
	NoticeTrialStarted      NoticeKind = "trial_started"
	NoticeInvoiceIssued     NoticeKind = "invoice_issued"
	NoticeInvoicePaid       NoticeKind = "invoice_paid"
	NoticeRefund            NoticeKind = "refund"
	NoticeStoreSuspended    NoticeKind = "store_suspended"
	NoticeSubscriptionEnded NoticeKind = "subscription_ended"
	NoticeCancelRequested   NoticeKind = "cancel_requested"
)

// about is k for one invoice or payment: k, an underscore and the id's 32
// hex digits, within billing_notices.kind's 60 characters.
func (k NoticeKind) about(id shared.ID) NoticeKind {
	return NoticeKind(string(k) + "_" + hex.EncodeToString(id[:]))
}

// OwnerRecipients lists who gets the e-mails about the store's plan and
// bills, in the system scope's store (adapter/inproc over app/tenancy, so
// billing never imports tenancy).
type OwnerRecipients interface {
	// OwnerAudience returns the store's name and its Donos' e-mails.
	// System scope only.
	OwnerAudience(ctx context.Context) (Audience, error)
}

// Audience is who gets the e-mails about one store's plan: its name and its
// Donos' addresses. Only the address crosses the port.
type Audience struct {
	StoreName  string
	Recipients []identity.Email
}

// Mailer sends the e-mails to the Dono (adapter/notify).
type Mailer interface {
	// SendBillingNotice sends n before it returns. It returns an error when
	// the message did not go out, so the outbox relay retries; the error
	// must not carry the address.
	SendBillingNotice(ctx context.Context, n Notice) error
}

// Notice is one e-mail to one Dono. Subject and Body are complete: the
// mailer adds nothing. They carry plans, amounts and dates, never the Dados
// de cobrança (the CPF or CNPJ) nor an Asaas id.
type Notice struct {
	To            identity.Email
	Subject, Body string
}

// NoticeDeps are the Notices' ports and settings; every one is required.
type NoticeDeps struct {
	Repo     Repository
	Audience OwnerRecipients
	Mail     Mailer
	Tx       appshared.TxManager
	Clock    appshared.Clock
	IDs      appshared.IDGenerator
	// AdminOrigin is where the admin app lives, with no path: the e-mails
	// link to Configurações › Plano there.
	AdminOrigin string
}

// PlanPath is the admin's Configurações › Plano, where every e-mail
// points.
const PlanPath = "/configuracoes/plano"

// Notices e-mails a store's Donos about its plan and bills, from the outbox
// events billing publishes (ADR 0049 sections 2 and 6). Only the worker's
// system principal calls it, in the store the event is about; the store is
// always the scope's, never a payload's. Each e-mail of an event is sent
// once per store, kind and day (billing_notices): it is recorded after it
// went out, so a relay retry after a failure sends what was not sent, and a
// replay after a success sends nothing.
type Notices struct {
	d      NoticeDeps
	origin string
}

// NewNotices returns the notices over d, or an error naming the first
// missing port, or a bad admin origin (https, or http on localhost only).
func NewNotices(d NoticeDeps) (*Notices, error) {
	if d.Repo == nil || d.Audience == nil || d.Mail == nil || d.Tx == nil || d.Clock == nil || d.IDs == nil {
		return nil, errors.New("billing notices: Repo, Audience, Mail, Tx, Clock and IDs are required")
	}
	origin, err := adminOrigin(d.AdminOrigin)
	if err != nil {
		return nil, err
	}
	return &Notices{d: d, origin: origin}, nil
}

// adminOrigin checks that s is a bare origin a link can be built on: https,
// or plain http only on the machine's own loopback, as the staff e-mails
// require (ADR 0034).
func adminOrigin(s string) (string, error) {
	u, err := url.Parse(strings.TrimSuffix(s, "/"))
	if err != nil || u.Host == "" || u.User != nil || u.Path != "" || u.RawQuery != "" || u.Fragment != "" {
		return "", errors.New("billing notices: AdminOrigin must be an origin such as https://painel.example.com")
	}
	host := strings.ToLower(u.Hostname())
	local := host == "localhost" || strings.HasSuffix(host, ".localhost") || host == "127.0.0.1"
	if u.Scheme != "https" && (u.Scheme != "http" || !local) {
		return "", errors.New("billing notices: AdminOrigin must be https, or http on localhost")
	}
	return u.Scheme + "://" + u.Host, nil
}

// message is one e-mail's text, before its recipients, and the day its
// key is about when the key leaves the day to the rows the composer read.
type message struct {
	subject, body string
	on            shared.CivilDate
}

// noticeKey says which billing_notices row an e-mail is; the zero key is
// an e-mail Remind already recorded. A key with a kind and no day takes the
// composer's message.on: a day read from the invoice or payment the e-mail
// is about, never today's, so a relay retry on another day is the same
// row.
type noticeKey struct {
	kind NoticeKind
	day  shared.CivilDate
}

// composer writes the e-mail in the read transaction, from the store's
// rows; ok is false when nothing is owed any more (an invoice voided before
// its e-mail went out, a cancel withdrawn).
type composer func(ctx context.Context, tenant shared.TenantID, store string) (m message, ok bool, err error)

// deliver sends what write composes to the Donos of the scope's store,
// once per key. It fails, so the relay retries, only when no message went
// out or the deadline ended the sends, as the staff notices do (ADR 0034):
// a retry then sends to everyone again.
func (n *Notices) deliver(ctx context.Context, key noticeKey, write composer) error {
	by, err := authz.RequireSystem(ctx)
	if err != nil {
		return err
	}
	tenant := by.TenantID()
	var (
		msg      message
		audience Audience
		owed     bool
	)
	err = n.d.Tx.WithinTx(ctx, func(ctx context.Context) error {
		if sent, err := n.sent(ctx, tenant, key); err != nil || sent {
			return err
		}
		if audience, err = n.d.Audience.OwnerAudience(ctx); err != nil {
			return fmt.Errorf("the Donos of the store: %w", err)
		}
		msg, owed, err = write(ctx, tenant, oneLine(audience.StoreName))
		if err != nil || !owed || key.kind == "" || !key.day.IsZero() {
			return err
		}
		key.day = msg.on
		sent, err := n.sent(ctx, tenant, key)
		owed = !sent
		return err
	})
	if err != nil || !owed {
		return err
	}
	if err := n.send(ctx, audience.Recipients, msg); err != nil {
		return err
	}
	if key.kind == "" {
		return nil
	}
	return n.d.Tx.WithinTx(ctx, func(ctx context.Context) error {
		_, err := n.d.Repo.RecordNotice(ctx, tenant, n.d.IDs.NewID(), key.kind, key.day)
		return err
	})
}

// sent reports whether the e-mail of key was recorded; a key with no kind
// or no day yet is not.
func (n *Notices) sent(ctx context.Context, tenant shared.TenantID, key noticeKey) (bool, error) {
	if key.kind == "" || key.day.IsZero() {
		return false, nil
	}
	return n.d.Repo.NoticeSent(ctx, tenant, key.kind, key.day)
}

func (n *Notices) send(ctx context.Context, to []identity.Email, m message) error {
	var first error
	sent := 0
	for _, addr := range to {
		if err := n.d.Mail.SendBillingNotice(ctx, Notice{To: addr, Subject: m.subject, Body: m.body}); err != nil {
			if first == nil {
				first = err
			}
			continue
		}
		sent++
	}
	if first != nil && (sent == 0 || ctx.Err() != nil) {
		return fmt.Errorf("send the billing e-mail: %w", first)
	}
	return nil
}

// TrialStarted e-mails "Seu teste grátis do Encomendo começou", once per
// trial (billing.trial_started).
func (n *Notices) TrialStarted(ctx context.Context, e billing.TrialStarted) error {
	return n.deliver(ctx, noticeKey{NoticeTrialStarted, e.EndsOn}, func(ctx context.Context, _ shared.TenantID, store string) (message, bool, error) {
		cat, err := n.d.Repo.Catalogue(ctx)
		if err != nil {
			return message{}, false, fmt.Errorf("read the plan catalogue: %w", err)
		}
		return n.trialStartedText(store, e.EndsOn, cat), true, nil
	})
}

// Reminder e-mails one of Remind's dated notices (billing.reminder_due):
// the trial's end in 3 days or tomorrow, past due, and the suspension in 2
// days. Remind recorded it before publishing, so it is sent as it comes.
func (n *Notices) Reminder(ctx context.Context, e ReminderDue) error {
	return n.deliver(ctx, noticeKey{}, func(ctx context.Context, _ shared.TenantID, store string) (message, bool, error) {
		cat, err := n.d.Repo.Catalogue(ctx)
		if err != nil {
			return message{}, false, fmt.Errorf("read the plan catalogue: %w", err)
		}
		m, ok := n.reminderText(store, e, cat)
		return m, ok, nil
	})
}

// InvoiceIssued e-mails "Sua fatura do Encomendo está disponível" for an
// invoice still open (billing.invoice_issued): one voided or paid before
// its e-mail went out is owed nothing.
func (n *Notices) InvoiceIssued(ctx context.Context, e billing.InvoiceIssued) error {
	key := noticeKey{NoticeInvoiceIssued.about(e.InvoiceID), e.Due}
	return n.deliver(ctx, key, func(ctx context.Context, tenant shared.TenantID, store string) (message, bool, error) {
		inv, err := n.invoice(ctx, tenant, e.InvoiceID)
		if err != nil || inv == nil || !inv.Open() {
			return message{}, false, err
		}
		return n.invoiceIssuedText(store, inv), true, nil
	})
}

// InvoicePaid e-mails "Pagamento recebido" when a payment paid an invoice
// (billing.invoice_paid), also when it reactivated the store, once per
// invoice and day it was paid: an invoice paid again after a chargeback is
// thanked again. An invoice taken back since is owed nothing.
func (n *Notices) InvoicePaid(ctx context.Context, e billing.InvoicePaid) error {
	return n.deliver(ctx, noticeKey{kind: NoticeInvoicePaid.about(e.InvoiceID)}, func(ctx context.Context, tenant shared.TenantID, store string) (message, bool, error) {
		inv, err := n.invoice(ctx, tenant, e.InvoiceID)
		if err != nil || inv == nil || inv.State() != billing.InvoiceStatePaid {
			return message{}, false, err
		}
		sub, err := n.d.Repo.Subscription(ctx, tenant)
		if err != nil {
			return message{}, false, err
		}
		m := n.invoicePaidText(store, inv, sub.State())
		m.on = billing.Today(inv.PaidAt())
		return m, true, nil
	})
}

// PaymentRefunded e-mails "Recebemos um pagamento a mais; devolvemos R$ …"
// for a payment that paid nothing and is refunded (billing.payment_refund_due,
// C23): its whole amount, the card's surcharge included. A payment is
// refunded once, so its e-mail is keyed on the payment alone (the day it
// was made).
func (n *Notices) PaymentRefunded(ctx context.Context, e PaymentRefundDue) error {
	return n.deliver(ctx, noticeKey{kind: NoticeRefund.about(e.Payment)}, func(ctx context.Context, tenant shared.TenantID, store string) (message, bool, error) {
		p, err := n.d.Repo.Payment(ctx, tenant, e.Payment)
		if errors.Is(err, ErrPaymentNotFound) {
			return message{}, false, nil
		}
		if err != nil {
			return message{}, false, fmt.Errorf("read payment %s: %w", e.Payment, err)
		}
		m := refundText(store, p.Total(), n.planURL())
		m.on = billing.Today(p.CreatedAt())
		return m, true, nil
	})
}

// StoreSuspended e-mails "Sua loja foi suspensa por falta de pagamento", or,
// for a cancel taking effect, "Sua assinatura do Encomendo terminou"
// (billing.store_suspended), once a day.
func (n *Notices) StoreSuspended(ctx context.Context, e billing.StoreSuspended) error {
	kind := NoticeStoreSuspended
	if e.Reason == billing.SuspendCancelled {
		kind = NoticeSubscriptionEnded
	}
	today := billing.Today(n.d.Clock.Now())
	return n.deliver(ctx, noticeKey{kind, today}, func(_ context.Context, _ shared.TenantID, store string) (message, bool, error) {
		return suspendedText(store, e.Reason, n.planURL()), true, nil
	})
}

// CancelRequested e-mails "Assinatura cancelada: sua loja funciona até …"
// when the Dono marked a cancel (billing.cancel_requested). A cancel that
// took effect at once is the store_suspended e-mail's, and one withdrawn
// before its e-mail went out is owed nothing.
func (n *Notices) CancelRequested(ctx context.Context, e billing.CancelRequested) error {
	if e.AtOnce {
		return nil
	}
	return n.deliver(ctx, noticeKey{NoticeCancelRequested, e.EffectiveOn}, func(ctx context.Context, tenant shared.TenantID, store string) (message, bool, error) {
		sub, err := n.d.Repo.Subscription(ctx, tenant)
		if err != nil {
			return message{}, false, err
		}
		c, pending := sub.Cancel()
		if !pending || c.EffectiveOn != e.EffectiveOn {
			return message{}, false, nil
		}
		return cancelText(store, c.EffectiveOn, sub.State() == billing.StateTrialing, n.planURL()), true, nil
	})
}

// invoice reads one invoice of the store, nil when it is gone.
func (n *Notices) invoice(ctx context.Context, tenant shared.TenantID, id shared.ID) (*billing.Invoice, error) {
	inv, err := n.d.Repo.Invoice(ctx, tenant, id)
	if errors.Is(err, ErrInvoiceNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read invoice %s: %w", id, err)
	}
	return inv, nil
}

// planURL is Configurações › Plano in the admin.
func (n *Notices) planURL() string { return n.origin + PlanPath }
