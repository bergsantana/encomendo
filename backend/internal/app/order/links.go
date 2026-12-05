package order

import (
	"context"
	"fmt"
	"strings"
	"time"

	appshared "github.com/bergsantana/encomendo/backend/internal/app/shared"
	"github.com/bergsantana/encomendo/backend/internal/domain/customer"
	"github.com/bergsantana/encomendo/backend/internal/domain/identity"
	"github.com/bergsantana/encomendo/backend/internal/domain/order"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// linkPlaceholder replaces the tracking link in every stored message, so
// order_messages never holds a live token (ADR 0030, Amendments).
const linkPlaceholder = "[link de acompanhamento]"

// MessagedView is an order with the wa.me link of the message made for it.
type MessagedView struct {
	Order       View
	WhatsAppURL string
}

// LinkView is a new tracking link and the wa.me link that sends it.
type LinkView struct {
	TrackingURL string
	WhatsAppURL string
}

// outgoing is one message to make for an order.
type outgoing struct {
	order *order.Order
	to    CustomerFacts
	kind  MessageKind
	text  string
	link  string // the tracking link the text carries, or ""
	by    shared.UserID
	at    time.Time
}

// message builds the wa.me link of m's text for the user to send, and
// records the message with the tracking link replaced. Nothing is sent
// (docs/architecture.md section 2, rule 9). The texts come from
// messages.go and are never empty: WhatsApp.Link turns an empty text into a
// bare chat link, so it is no check that a message was written.
func (s *Service) message(ctx context.Context, m outgoing) (string, error) {
	url, err := s.d.WhatsApp.Link(m.to.Phone, m.text)
	if err != nil {
		return "", fmt.Errorf("wa.me link: %w", err)
	}
	stored := m.text
	if m.link != "" {
		stored = strings.ReplaceAll(stored, m.link, linkPlaceholder)
	}
	storedURL, err := s.d.WhatsApp.Link(m.to.Phone, stored)
	if err != nil {
		return "", fmt.Errorf("wa.me link: %w", err)
	}
	err = s.d.Repo.AddMessage(ctx, Message{
		ID: s.d.IDs.NewID(), Order: m.order.ID(), Kind: m.kind, ToPhone: m.to.Phone,
		Text: stored, URL: storedURL, By: m.by, At: m.at,
	})
	if err != nil {
		return "", fmt.Errorf("record message: %w", err)
	}
	return url, nil
}

// messageFacts is what the WhatsApp texts may say of o: no supplier, cost
// or alert, since MessageFacts has no field for them.
func messageFacts(f StoreFacts, c CustomerFacts, o *order.Order) order.MessageFacts {
	return order.MessageFacts{
		Store: f.Name, CustomerFirstName: customer.FirstName(c.Name), Number: o.Number().String(),
		Total: total(o), Deposit: o.DepositDue(), Refund: o.RefundDue(), NewDate: o.Promise(),
	}
}

// ChargeAsk is the Cobrança a tracking link's message asks the client to
// pay: its kind (the sinal or the saldo) and its amount. The caller reads it
// from the charge itself, never from the client.
type ChargeAsk struct {
	Kind   order.PaymentKind
	Amount shared.Money
}

// SendTrackingLink issues a new tracking link for the order (order:write)
// and the wa.me link that sends it. The previous link stops working, since
// only the hash of the newest is kept (ADR 0030).
func (s *Service) SendTrackingLink(ctx context.Context, id shared.OrderID) (LinkView, error) {
	return s.sendLink(ctx, id, nil)
}

// SendChargeLink is SendTrackingLink with the message of a Cobrança: "Você
// pode pagar o {sinal | saldo} do pedido {número}, R$ {valor}, por Pix ou
// cartão neste link" (ADR 0039). The link is the order's tracking page,
// where the Cobrança is paid; a new one replaces the old, and the Cobrança
// stays payable on it.
func (s *Service) SendChargeLink(ctx context.Context, id shared.OrderID, ask ChargeAsk) (LinkView, error) {
	return s.sendLink(ctx, id, &ask)
}

func (s *Service) sendLink(ctx context.Context, id shared.OrderID, ask *ChargeAsk) (LinkView, error) {
	var out LinkView
	// A new link reaches an order awaiting its checkout payment, which the
	// client pays on it; a Cobrança's message does not (ADR 0046 choice J).
	_, err := s.write(ctx, write{
		perm: identity.PermOrderWrite, order: id, anyVersion: true, checkoutOK: ask == nil,
		change: func(ctx context.Context, o *order.Order, w writeCtx) ([]appshared.Event, error) {
			token, err := s.d.Secrets.NewSecret(ctx)
			if err != nil {
				return nil, fmt.Errorf("tracking token: %w", err)
			}
			o.RotateTracking(token.Hash(), w.by, w.now)
			out, err = s.trackingMessage(ctx, o, token, w, ask)
			return nil, err
		},
	})
	return out, err
}

// trackingMessage builds the tracking link of token, which o now holds,
// and the recorded wa.me message that sends it to the customer: the
// tracking message, or a Cobrança's when ask is set.
func (s *Service) trackingMessage(ctx context.Context, o *order.Order, token shared.Secret, w writeCtx, ask *ChargeAsk) (LinkView, error) {
	link, err := s.d.Tracking.URL(w.facts.Slug, token)
	if err != nil {
		return LinkView{}, fmt.Errorf("tracking url: %w", err)
	}
	c, err := s.customerOf(ctx, o)
	if err != nil {
		return LinkView{}, err
	}
	facts := messageFacts(w.facts, c, o)
	text := order.TrackingMessage(facts, link)
	if ask != nil {
		text = order.ChargeMessage(facts, ask.Kind, ask.Amount, link)
	}
	wa, err := s.message(ctx, outgoing{order: o, to: c, kind: MessageTrackingLink, text: text, link: link, by: w.by.UserID(), at: w.now})
	if err != nil {
		return LinkView{}, err
	}
	return LinkView{TrackingURL: link, WhatsAppURL: wa}, nil
}

// UnlinkedView is an order taken out of its client account, with its new
// tracking link and the wa.me link that sends it. Neither link is stored.
type UnlinkedView struct {
	Order       View
	TrackingURL string
	WhatsAppURL string
}

// UnlinkClient is "Desvincular da conta do cliente" (order:manage, ADR
// 0033): the order leaves the client's Minhas encomendas and its tracking
// link is replaced, because whoever claimed it by mistake held the old one
// and could claim it again at once (the first claim wins). The answer
// carries the new link and its wa.me message, as SendTrackingLink's does.
// It returns order.ErrNotLinked for an order in no account,
// shared.ErrForbidden, and shared.ErrVersionConflict when the order (or
// its account) changed since in.Version was read.
func (s *Service) UnlinkClient(ctx context.Context, in VersionInput) (UnlinkedView, error) {
	var links LinkView
	// Taking an order out of an account starts no work: allowed while it
	// awaits its checkout payment.
	v, err := s.write(ctx, write{
		perm: identity.PermOrderManage, order: in.Order, version: in.Version, checkoutOK: true,
		change: func(ctx context.Context, o *order.Order, w writeCtx) ([]appshared.Event, error) {
			account := o.ClientAccount()
			token, err := s.d.Secrets.NewSecret(ctx)
			if err != nil {
				return nil, fmt.Errorf("tracking token: %w", err)
			}
			if err := o.UnlinkClient(w.by, token.Hash(), w.now); err != nil {
				return nil, err
			}
			// The database clears the column only here; Update never writes
			// it. False means the account changed since the read.
			ok, err := s.d.Repo.UnlinkClient(ctx, o.ID(), account)
			if err != nil {
				return nil, fmt.Errorf("unlink order %s: %w", o.ID(), err)
			}
			if !ok {
				return nil, shared.ErrVersionConflict
			}
			links, err = s.trackingMessage(ctx, o, token, w, nil)
			return nil, err
		},
	})
	if err != nil {
		return UnlinkedView{}, err
	}
	return UnlinkedView{Order: v, TrackingURL: links.TrackingURL, WhatsAppURL: links.WhatsAppURL}, nil
}
