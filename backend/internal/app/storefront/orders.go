package storefront

import (
	"context"
	"fmt"

	apporder "github.com/bergsantana/encomendo/backend/internal/app/order"
	"github.com/bergsantana/encomendo/backend/internal/app/shared/authz"
	"github.com/bergsantana/encomendo/backend/internal/domain/charge"
	"github.com/bergsantana/encomendo/backend/internal/domain/identity"
	"github.com/bergsantana/encomendo/backend/internal/domain/portal"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// Quote implements UseCases. The page must be published before the order
// side is asked: the items of an unpublished store may still be published
// in the catalog, and a quote of them would invite an order the store has not
// opened for (security review of 7.8, H1).
func (s *Service) Quote(ctx context.Context, in apporder.StoreQuoteInput) (apporder.StoreQuoteView, error) {
	if _, err := authz.RequireStore(ctx); err != nil {
		return apporder.StoreQuoteView{}, err
	}
	if _, err := s.published(ctx); err != nil {
		return apporder.StoreQuoteView{}, err
	}
	q, err := s.d.Orders.Quote(ctx, in)
	if err != nil {
		return apporder.StoreQuoteView{}, fmt.Errorf("quote store order: %w", err)
	}
	return q, nil
}

// ShippingQuote implements UseCases. Like Quote it asks the order side only
// once the page is published: a quote spends the store's Melhor Envio budget,
// and an unpublished store invites no orders (ADR 0038).
func (s *Service) ShippingQuote(ctx context.Context, in apporder.StoreShippingInput) (apporder.StoreShippingView, error) {
	if _, err := authz.RequireStore(ctx); err != nil {
		return apporder.StoreShippingView{}, err
	}
	if _, err := s.published(ctx); err != nil {
		return apporder.StoreShippingView{}, err
	}
	v, err := s.d.Orders.ShippingQuote(ctx, in)
	if err != nil {
		return apporder.StoreShippingView{}, fmt.Errorf("quote store shipping: %w", err)
	}
	return v, nil
}

// Place implements UseCases, in this order:
//  1. the store page scope and the published page, before anything is read
//     or written (security review of 7.8, H1);
//  2. the PIX key and whether the store takes online payments, so a failure to read it loses no order;
//  3. the order itself, whose refusals come back wrapped: callers match
//     them with errors.Is and errors.As (*apporder.QuoteChangedError
//     included);
//  4. the answer, with the PIX key and the store's wa.me link;
//  5. the confirmation email, unless the answer is a replay.
//
// The email lists the lines Place priced (StorePlacedView.Lines), so the
// cart is never quoted a second time; a replay sends no email.
func (s *Service) Place(ctx context.Context, in apporder.StorePlaceInput) (PlacedView, error) {
	if _, err := authz.RequireStore(ctx); err != nil {
		return PlacedView{}, err
	}
	page, err := s.published(ctx)
	if err != nil {
		return PlacedView{}, err
	}
	key, approved, err := s.pixKey(ctx)
	if err != nil {
		return PlacedView{}, err
	}
	placed, err := s.d.Orders.Place(ctx, in)
	if err != nil {
		return PlacedView{}, fmt.Errorf("place store order: %w", err)
	}
	// The sinal is what the client pays to confirm; with none due, the page
	// offers the whole order and the key has no sinal to carry (ADR 0039
	// section 9).
	due := placed.Deposit
	if placed.NoDepositDue {
		due = placed.Total
	}
	payOnline := approved && charge.PayableOnline(due)
	var pix *PixView
	if !payOnline && !placed.NoDepositDue && placed.PaymentTerm == nil {
		// An order paid at checkout is paid online only: never the key
		// (ADR 0046 answer 2).
		pix = pixView(key)
	}
	out := PlacedView{
		StorePlacedView: placed, Pix: pix,
		// The link is built from the typed contact's order only: it names
		// the number and the sinal, never a person.
		WhatsAppURL: s.link(page.WhatsAppPhone, receiptText(placed.Number, placed.Deposit, pix != nil)),
	}
	out.ConfirmationEmail = s.confirm(ctx, confirmation{
		store: page.Name, placed: placed, pix: pix, payOnline: payOnline,
	})
	return out, nil
}

// confirmation is what confirm needs to write and send one email.
type confirmation struct {
	store  string
	placed apporder.StorePlacedView
	pix    *PixView
	// payOnline says the sinal is paid on the order's own page: the store's
	// Asaas account is approved and the sinal is at least the online minimum.
	payOnline bool
}

// confirm sends the confirmation email and reports whether one is on its
// way. It sends nothing on a replay (which has no link to give), without an
// address, or once the recipient has had 3 in the hour; a limiter that fails
// sends nothing too, because the limit protects a stranger's inbox from a
// mistyped or hostile address (docs/adr/0033-m7-store-page-model.md, The
// confirmation email).
func (s *Service) confirm(ctx context.Context, c confirmation) bool {
	p := c.placed
	if p.Replayed || p.ContactEmail == "" || p.TrackingURL == "" {
		return false
	}
	recipient, err := identity.ParseEmail(p.ContactEmail)
	if err != nil {
		return false
	}
	// One canonical form for the limit, the domain's (security review of 7.9).
	// A "+tag" or Gmail's dots still reach one inbox under several keys; ADR
	// 0033 accepts that, since the store-page limit per IP still applies.
	allowed, err := s.d.Limiter.Allow(ctx, recipient.Key())
	if err != nil {
		// Fail closed; the limiter's adapter logs its own failure.
		return false
	}
	if !allowed {
		return false
	}
	subject, body := BuildConfirmation(ConfirmationFacts{
		Store: c.store, Number: p.Number, Lines: p.Lines, Total: p.Total, Deposit: p.Deposit,
		Handover: p.Handover, Freight: p.Freight, Shipping: p.Shipping,
		Pix: c.pix, PayOnline: c.payOnline, NoDepositDue: p.NoDepositDue, TrackingURL: p.TrackingURL, ReadyBy: p.ReadyBy,
		Checkout: p.PaymentTerm,
	})
	s.d.Confirmations.SendOrderConfirmation(ctx, OrderConfirmation{To: p.ContactEmail, Subject: subject, Body: body})
	return true
}

// Track implements UseCases. It works whether the page is published or not
// (staff orders carry tracking links since M4); a suspended store is the
// middleware's to refuse. The PIX key shows only while the sinal is due and is not paid online.
func (s *Service) Track(ctx context.Context, token shared.Secret) (TrackingView, error) {
	if _, err := authz.RequireStore(ctx); err != nil {
		return TrackingView{}, err
	}
	order, err := s.d.Orders.Track(ctx, token)
	if err != nil {
		return TrackingView{}, fmt.Errorf("track store order: %w", err)
	}
	page, err := s.facts(ctx)
	if err != nil {
		return TrackingView{}, err
	}
	out := TrackingView{Order: order, WhatsAppURL: s.link(page.WhatsAppPhone, TrackingText(order.Number))}
	if order.Cancelled || order.DepositDue.Cents() <= 0 || order.PaymentTerm != nil {
		// An order awaiting its payment at checkout is paid on this page,
		// online only (ADR 0046 answer 2).
		return out, nil
	}
	key, approved, err := s.pixKey(ctx)
	if err != nil {
		return TrackingView{}, err
	}
	if !approved || !charge.PayableOnline(order.DepositDue) {
		out.Pix = pixView(key)
	}
	return out, nil
}

// pixKey reads the store's manual PIX key and whether its Asaas account is
// approved. The caller hides the key only for an amount that is paid
// online: once the account is approved every online Pix carries the Taxa do
// Encomendo, so the page shows the Asaas Pix and not the key, except below
// Asaas's minimum, where the manual flow stays (ADR 0039 sections 1 and 13).
func (s *Service) pixKey(ctx context.Context) (key portal.PixKey, approved bool, err error) {
	if s.d.Payments != nil {
		online, err := s.d.Payments.Settings(ctx)
		if err != nil {
			return portal.PixKey{}, false, fmt.Errorf("read the payment account: %w", err)
		}
		approved = online.Approved
	}
	key, err = s.d.Pages.Pix(ctx)
	if err != nil {
		return portal.PixKey{}, false, fmt.Errorf("read pix key: %w", err)
	}
	return key, approved, nil
}

// Claim implements UseCases: the order use case does the work, and a
// logged-in client is the only caller it accepts.
func (s *Service) Claim(ctx context.Context, token shared.Secret) (apporder.ClaimResult, error) {
	if _, err := authz.RequireStore(ctx); err != nil {
		return apporder.ClaimResult{}, err
	}
	r, err := s.d.Orders.Claim(ctx, token)
	if err != nil {
		return apporder.ClaimResult{}, fmt.Errorf("claim store order: %w", err)
	}
	return r, nil
}

// link builds a wa.me link to phone, or "" when the store has no number or
// the builder refuses it: the page then shows no button, and an order that
// was already placed is never lost to a bad link.
func (s *Service) link(phone, text string) string {
	if phone == "" {
		return ""
	}
	url, err := s.d.Links.Link(phone, text)
	if err != nil {
		// Only a malformed stored number gets here; the page shows no
		// button.
		return ""
	}
	return url
}
