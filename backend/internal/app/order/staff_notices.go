package order

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"strings"

	appshared "github.com/bergsantana/encomendo/backend/internal/app/shared"
	"github.com/bergsantana/encomendo/backend/internal/app/shared/authz"
	"github.com/bergsantana/encomendo/backend/internal/domain/identity"
	"github.com/bergsantana/encomendo/backend/internal/domain/order"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// StaffRecipients lists who gets staff notices, in the system scope's store
// (adapter/inproc over app/tenancy, so order never imports tenancy).
type StaffRecipients interface {
	// StoreOrderAudience returns the store's name and the members whose
	// "Avisos por e-mail" is on. System scope only.
	StoreOrderAudience(ctx context.Context) (Audience, error)
}

// Audience is who gets the store page order email, in one store.
type Audience struct {
	StoreName  string
	Recipients []Recipient
}

// Recipient is one member who gets staff notices. Only the address crosses
// the port: the notice names no one.
type Recipient struct{ Email identity.Email }

// StaffMailer sends staff notices (adapter/notify, step 8.11).
type StaffMailer interface {
	// SendStoreOrderNotice sends n to one member before it returns. It
	// returns an error when the message did not go out, so the outbox relay
	// retries. The error must not carry the address.
	SendStoreOrderNotice(ctx context.Context, n StoreOrderNotice) error
}

// StoreOrderNotice is the email about a new store page order. Subject and
// Body are complete: the mailer adds nothing to them, and they carry no
// client data (ADR 0034).
type StoreOrderNotice struct {
	To            identity.Email
	Subject, Body string
}

// NoticeDeps are the StaffNotices' ports and settings; every one is
// required.
type NoticeDeps struct {
	// Repo reads the order; the order Repository satisfies it.
	Repo      StoredOrders
	Workflows Workflows
	Audience  StaffRecipients
	Mail      StaffMailer
	Tx        appshared.TxManager
	// AdminOrigin is where the admin app lives, with no path: "https://
	// painel.encomendo.com.br", or "http://localhost:5173" for local runs.
	AdminOrigin string
}

// StoredOrders reads one stored order; the order Repository satisfies it.
type StoredOrders interface {
	// ByID returns the stored order, or ErrNotFound.
	ByID(ctx context.Context, tenant shared.TenantID, id shared.OrderID) (order.Record, error)
}

// StaffNotices emails staff about orders. It is apart from Service, as the
// AlertChecker is: the outbox relay runs it with no staff caller, and the
// only principal it accepts is the system one.
type StaffNotices struct {
	d      NoticeDeps
	origin string
}

// NewStaffNotices returns the notices over d, or an error naming the first
// missing port or the admin origin when it is not an https origin (or an
// http one on localhost) with no user, path, query or fragment.
func NewStaffNotices(d NoticeDeps) (*StaffNotices, error) {
	switch {
	case d.Repo == nil:
		return nil, errors.New("staff notices: Repo is required")
	case d.Workflows == nil:
		return nil, errors.New("staff notices: Workflows is required")
	case d.Audience == nil:
		return nil, errors.New("staff notices: Audience is required")
	case d.Mail == nil:
		return nil, errors.New("staff notices: Mail is required")
	case d.Tx == nil:
		return nil, errors.New("staff notices: Tx is required")
	}
	origin, err := parseAdminOrigin(d.AdminOrigin)
	if err != nil {
		return nil, err
	}
	return &StaffNotices{d: d, origin: origin}, nil
}

// parseAdminOrigin checks that s is a bare origin a link can be built on.
// Plain http is only for a machine's own loopback: localhost, any
// *.localhost name (RFC 6761 keeps them all on loopback; the compose stack's
// admin is admin.localhost) or 127.0.0.1. A staff email never links to an
// unencrypted admin anywhere else.
func parseAdminOrigin(s string) (string, error) {
	u, err := url.Parse(strings.TrimSuffix(s, "/"))
	if err != nil || u.Host == "" || u.User != nil || u.Path != "" || u.RawQuery != "" || u.Fragment != "" {
		return "", errors.New("staff notices: AdminOrigin must be an origin such as https://painel.example.com")
	}
	host := strings.ToLower(u.Hostname())
	local := host == "localhost" || strings.HasSuffix(host, ".localhost") || host == "127.0.0.1"
	if u.Scheme != "https" && (u.Scheme != "http" || !local) {
		return "", errors.New("staff notices: AdminOrigin must be https, or http on localhost")
	}
	return u.Scheme + "://" + u.Host, nil
}

// StoreOrderPlaced emails every member whose "Avisos por e-mail" is on
// about the store page order id, one message each, trying them all. It
// returns an error, so the outbox relay retries the event, only when no
// message went out or the deadline ended the sends: a retry sends to
// everyone again, so one bad address never re-sends the email to the
// members who got it, and that member misses this one notice (ADR 0034).
// An order that is
// not from the store page, or is gone, sends nothing and returns nil, and
// so does one placed under "Pagar ao fazer o pedido": StoreOrderPaid sends
// its notice once it is paid (ADR 0046 choice I). The
// text carries no client data. Only the system principal may call it
// (authz.RequireSystem).
func (n *StaffNotices) StoreOrderPlaced(ctx context.Context, id shared.OrderID) error {
	return n.notify(ctx, id, func(o *order.Order) bool { _, checkout := o.Checkout(); return !checkout })
}

// StoreOrderPaid is StoreOrderPlaced for a store page order placed under
// "Pagar ao fazer o pedido", on order.checkout_paid: it sends only while
// the order's checkout is paid, so an order released by the owner or
// expired sends nothing, and the e-mail goes out once, never also at
// placement (ADR 0046 choice I).
func (n *StaffNotices) StoreOrderPaid(ctx context.Context, id shared.OrderID) error {
	return n.notify(ctx, id, func(o *order.Order) bool { c, ok := o.Checkout(); return ok && c.State == order.CheckoutPaid })
}

// notify sends the store order notice of id when owed accepts the order.
func (n *StaffNotices) notify(ctx context.Context, id shared.OrderID, owed func(*order.Order) bool) error {
	by, err := authz.RequireSystem(ctx)
	if err != nil {
		return err
	}
	var (
		facts    storeOrderFacts
		audience Audience
		found    bool
	)
	// The reads share one transaction; the emails go out after it, so no
	// connection waits on a mail server.
	err = n.d.Tx.WithinTx(ctx, func(ctx context.Context) error {
		var err error
		facts, audience, found, err = n.read(ctx, by.TenantID(), id, owed)
		return err
	})
	if err != nil || !found {
		return err
	}
	subject, body := staffNoticeText(facts)
	var first error
	sent := 0
	for _, r := range audience.Recipients {
		err := n.d.Mail.SendStoreOrderNotice(ctx, StoreOrderNotice{To: r.Email, Subject: subject, Body: body})
		if err == nil {
			sent++
			continue
		}
		if first == nil {
			first = err
		}
	}
	// Out of time is retried even after some went out: the members not yet
	// tried would miss it otherwise, and a few duplicates are what at least
	// once allows.
	if first != nil && (sent == 0 || ctx.Err() != nil) {
		return fmt.Errorf("send the store order notice of %s: %w", id, first)
	}
	return nil
}

// read gathers what the email needs: the order's facts and the audience.
// found is false when the order is gone or is not from the store page, and
// nothing else is read then.
func (n *StaffNotices) read(ctx context.Context, tenant shared.TenantID, id shared.OrderID, owed func(*order.Order) bool) (facts storeOrderFacts, audience Audience, found bool, err error) {
	o, found, err := n.storeOrder(ctx, tenant, id)
	if err != nil || !found || !owed(o) {
		return storeOrderFacts{}, Audience{}, false, err
	}
	if audience, err = n.d.Audience.StoreOrderAudience(ctx); err != nil {
		return storeOrderFacts{}, Audience{}, false, fmt.Errorf("audience of the store order notice: %w", err)
	}
	if facts, err = n.facts(o, audience.StoreName); err != nil {
		return storeOrderFacts{}, Audience{}, false, err
	}
	return facts, audience, true, nil
}

// storeOrder reads the order and reports whether it is one a notice is
// owed for: it exists and came from the store page.
func (n *StaffNotices) storeOrder(ctx context.Context, tenant shared.TenantID, id shared.OrderID) (*order.Order, bool, error) {
	rec, err := n.d.Repo.ByID(ctx, tenant, id)
	if errors.Is(err, ErrNotFound) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, fmt.Errorf("load order %s: %w", id, err)
	}
	if rec.Origin != order.OriginStore {
		return nil, false, nil
	}
	wf, err := n.d.Workflows.Get(ctx, rec.WorkflowID, rec.WorkflowVersion)
	if err != nil {
		return nil, false, fmt.Errorf("workflow of order %s: %w", id, err)
	}
	o, err := order.Restore(rec, wf)
	if err != nil {
		return nil, false, fmt.Errorf("restore order %s: %w", id, err)
	}
	return o, true, nil
}

// facts picks the only things the notice says about o. Nothing of the
// customer or the placed contact is read here (ADR 0034).
func (n *StaffNotices) facts(o *order.Order, store string) (storeOrderFacts, error) {
	total, err := o.Total()
	if err != nil {
		return storeOrderFacts{}, fmt.Errorf("total of order %s: %w", o.ID(), err)
	}
	return storeOrderFacts{
		Store: store, Number: o.Number(), Lines: len(o.Lines()), Total: total, Deposit: o.DepositDue(),
		OrderURL:   n.origin + "/pedidos/" + o.ID().String(),
		AccountURL: n.origin + "/minha-conta",
	}, nil
}
