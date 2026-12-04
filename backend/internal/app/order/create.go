package order

import (
	"context"
	"errors"
	"fmt"

	appshared "github.com/bergsantana/encomendo/backend/internal/app/shared"
	"github.com/bergsantana/encomendo/backend/internal/app/shared/authz"
	"github.com/bergsantana/encomendo/backend/internal/domain/customer"
	"github.com/bergsantana/encomendo/backend/internal/domain/identity"
	"github.com/bergsantana/encomendo/backend/internal/domain/order"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
	"github.com/bergsantana/encomendo/backend/internal/domain/workflow"
)

// CreatedView is a new order, with its tracking link this once (the server
// keeps only its hash) and, when it was sent to the customer, the wa.me
// link of the message. A replay carries neither link.
type CreatedView struct {
	Order       View
	TrackingURL string
	WhatsAppURL string
}

// The design document's refusals (Novo pedido, Cliente; ADR 0042).
const (
	msgCustomer        = "Informe o cliente do pedido."
	msgDocumentKept    = "Este cliente já tem documento. Altere em Clientes." //nolint:misspell // "Clientes" is the pt-BR name of the customer screen, not English
	msgDocumentWithNew = "Informe o documento no novo cliente."
)

// Create makes an order ("Novo pedido", order:write; a discount, deposit or
// days other than the defaults need order:manage). The order takes the
// store's current status workflow and keeps that version for life (ADR
// 0004). With SendToCustomer it moves to the workflow's awaiting_deposit
// status and answers the wa.me message with the tracking link. The Idempotency-Key is
// checked after the permission, so a replay never answers a role that may
// not create; a replay answers the order as it is now.
//
// It returns ErrIdempotencyKeyRequired, appshared.ErrIdempotencyKeyReused,
// appshared.ErrIdempotencyKeyInFlight,
// shared.ErrForbidden, a *shared.ValidationError, and the catalog's
// refusals (archived items, swap rules).
func (s *Service) Create(ctx context.Context, in CreateInput) (CreatedView, error) {
	by, err := authz.Require(ctx, identity.PermOrderWrite)
	if err != nil {
		return CreatedView{}, err
	}
	if in.Idempotency.IsZero() {
		return CreatedView{}, ErrIdempotencyKeyRequired
	}
	var out CreatedView
	err = s.d.Tx.WithinTx(ctx, func(ctx context.Context) error {
		w, err := s.writeCtx(ctx, by)
		if err != nil {
			return err
		}
		if replayed, ok, err := s.replayCreate(ctx, in.Idempotency, w); err != nil || ok {
			out = replayed
			return err
		}
		out, err = s.create(ctx, in, w)
		return err
	})
	return out, err
}

// replayCreate answers a key already used: the order it made, as it is
// now. A key that made something else (a payment) was reused for another
// request (security review of 4.10).
func (s *Service) replayCreate(ctx context.Context, k appshared.IdempotencyKey, w writeCtx) (CreatedView, bool, error) {
	resource, ok, err := s.d.Idempotency.Recall(ctx, k)
	if err != nil || !ok {
		return CreatedView{}, false, err
	}
	id, err := shared.ParseOrderID(resource)
	if err != nil {
		return CreatedView{}, false, appshared.ErrIdempotencyKeyReused
	}
	o, err := s.load(ctx, w.by.TenantID(), id)
	if errors.Is(err, shared.ErrNotFound) {
		return CreatedView{}, false, appshared.ErrIdempotencyKeyReused
	}
	if err != nil {
		return CreatedView{}, false, err
	}
	v, err := s.view(ctx, o, w.read())
	return CreatedView{Order: v}, true, err
}

func (s *Service) create(ctx context.Context, in CreateInput, w writeCtx) (CreatedView, error) {
	c, err := s.customerFor(ctx, in)
	if err != nil {
		return CreatedView{}, err
	}
	if in.Terms, c, err = s.withNewAddress(ctx, in.Terms, c, w); err != nil {
		return CreatedView{}, err
	}
	o, token, events, err := s.build(ctx, in, c, w)
	if err != nil {
		return CreatedView{}, err
	}
	// A new order is promised with the stock on the shelf and the wait for
	// capacity, as its quote was (ADR 0032). Sending it then dates a release
	// with no sinal due from the same plan, as Advance does.
	if err := s.prepare(ctx, []*order.Order{o}, w.read()); err != nil {
		return CreatedView{}, err
	}
	if in.SendToCustomer {
		sent, err := sendToCustomer(o, w)
		if err != nil {
			return CreatedView{}, err
		}
		events = append(events, sent...)
	}
	o, saved, err := s.insert(ctx, o, w)
	if err != nil {
		return CreatedView{}, err
	}
	if err := s.settle(ctx, in, o); err != nil {
		return CreatedView{}, err
	}
	if err := s.publish(ctx, events); err != nil {
		return CreatedView{}, err
	}
	link, err := s.d.Tracking.URL(w.facts.Slug, token)
	if err != nil {
		return CreatedView{}, fmt.Errorf("tracking url: %w", err)
	}
	v, err := s.viewWith(ctx, o, c, w.read())
	if err != nil {
		return CreatedView{}, err
	}
	if saved {
		v.Version = o.Version() + 1 // insert saved it again
	}
	out := CreatedView{Order: v, TrackingURL: link}
	if in.SendToCustomer {
		text := order.CreatedMessage(messageFacts(w.facts, c, o), link)
		out.WhatsAppURL, err = s.message(ctx, outgoing{order: o, to: c, kind: MessageCreated, text: text, link: link, by: w.by.UserID(), at: w.now})
	}
	return out, err
}

// settle runs, in the order's transaction, what follows its insert: the
// Idempotency-Key remembered, and the Interessado of "Criar pedido" marked
// "Virou pedido" (ADR 0043). A refusal of the lead undoes the whole order.
func (s *Service) settle(ctx context.Context, in CreateInput, o *order.Order) error {
	if err := s.d.Idempotency.Remember(ctx, in.Idempotency, o.ID().String(), idempotencyTTL); err != nil {
		return fmt.Errorf("remember idempotency key: %w", err)
	}
	if in.Lead.IsZero() {
		return nil
	}
	if s.d.Leads == nil {
		// Meta is off: no Interessado exists for this server to mark.
		return shared.NewValidationError(shared.FieldError{Field: "leadId", Message: "Este interessado não foi encontrado."})
	}
	ad, err := s.d.Leads.ConvertForOrder(ctx, LeadConversion{Lead: in.Lead, Order: o.ID(), Number: int(o.Number())})
	if err != nil {
		return err
	}
	return s.sourceFromLead(ctx, o.ID(), ad)
}

// build makes the order in memory: its lines from the catalog, its terms,
// the store's next number, a tracking token and the current workflow.
func (s *Service) build(ctx context.Context, in CreateInput, c CustomerFacts, w writeCtx) (*order.Order, shared.Secret, []appshared.Event, error) {
	by, now, today := w.by, w.now, w.today
	wf, err := s.d.Workflows.Current(ctx)
	if err != nil {
		return nil, shared.Secret{}, nil, fmt.Errorf("current workflow: %w", err)
	}
	lines, err := s.newLines(ctx, in.Lines)
	if err != nil {
		return nil, shared.Secret{}, nil, err
	}
	terms, err := s.newTerms(ctx, w, lines, in.Terms, c)
	if err != nil {
		return nil, shared.Secret{}, nil, err
	}
	number, err := s.d.Repo.NextNumber(ctx, by.TenantID())
	if err != nil {
		return nil, shared.Secret{}, nil, fmt.Errorf("next order number: %w", err)
	}
	token, err := s.d.Secrets.NewSecret(ctx)
	if err != nil {
		return nil, shared.Secret{}, nil, fmt.Errorf("tracking token: %w", err)
	}
	o, err := order.New(order.NewSpec{
		Tenant: by.TenantID(), ID: shared.OrderID(s.d.IDs.NewID()), Number: number, Customer: c.ID,
		Workflow: wf, Lines: lines, Terms: terms, Tracking: token.Hash(), By: by, Now: now, Today: today,
		Document: c.Document,
	})
	if err != nil {
		return nil, shared.Secret{}, nil, err
	}
	events := []appshared.Event{order.Created{Order: o.ID(), Number: o.Number(), Workflow: wf.ID(), Version: wf.Version(), Origin: o.Origin()}}
	return o, token, events, nil
}

// sendToCustomer moves a new order to its workflow's awaiting_deposit
// status ("Enviar ao cliente") and returns the events of the move. No guard
// applies on the way there. An order with no sinal due goes on at once,
// released by the system (ADR 0039 section 9), so the caller runs prepare
// first: the release dates and promises with the capacity plan and the
// shelf, as the Advance use case's does.
func sendToCustomer(o *order.Order, w writeCtx) ([]appshared.Event, error) {
	wf := o.Workflow()
	next, ok := firstOf(wf, workflow.PhaseAwaitingDeposit)
	if !ok {
		return nil, fmt.Errorf("workflow %s has no awaiting_deposit status: %w", wf.Key(), shared.ErrInvalid)
	}
	res, err := o.Advance(next.Key, order.Move{}, w.by, w.today, w.now)
	if err != nil {
		return nil, err
	}
	return advanceEvents(o, res), nil
}

// insert stores the new order o and answers it as stored. An order the
// system released at once (no sinal due) holds its stock now, as a release
// does on any save (stockSync; ADR 0032): the stock reservations name the
// order's items, so they are made after the insert, on the order read back,
// and saved with it, and saved reports that. Any other new order holds
// nothing yet.
func (s *Service) insert(ctx context.Context, o *order.Order, w writeCtx) (out *order.Order, saved bool, err error) {
	if err := s.d.Repo.Insert(ctx, o); err != nil {
		return nil, false, fmt.Errorf("insert order: %w", err)
	}
	if s.d.Stock == nil || !hasStockItem(o) || !o.ReleasedBySystem() {
		return o, false, nil
	}
	stored, err := s.load(ctx, o.TenantID(), o.ID())
	if err != nil {
		return nil, false, err
	}
	if err := s.save(ctx, stored, w, nil); err != nil {
		return nil, false, err
	}
	return stored, true, nil
}

// newTerms resolves a new order's terms: the baseline of the store and the
// lines, what the request sets, and the frete option (resolveShipping).
func (s *Service) newTerms(ctx context.Context, w writeCtx, lines []order.LineSpec, in TermsInput, c CustomerFacts) (order.Terms, error) {
	base, err := newBaseline(w.facts, lines)
	if err != nil {
		return order.Terms{}, err
	}
	t, err := resolveTerms(w.by, base, in, c)
	if err != nil {
		return order.Terms{}, err
	}
	return s.resolveShipping(ctx, w, lines, in, t, nil)
}

// firstOf returns wf's first status in phase p. Rules hang on phases, never
// on a status's place in the list (ADR 0004).
func firstOf(wf workflow.Workflow, p workflow.Phase) (workflow.Status, bool) {
	for _, s := range wf.Statuses() {
		if s.Phase == p {
			return s, true
		}
	}
	return workflow.Status{}, false
}

// customerFor finds the order's customer: by id, or by the new customer's
// WhatsApp number, made when the store has none with it. Either way the
// customer answered has a CPF or CNPJ, which the order copies (ADR 0042).
func (s *Service) customerFor(ctx context.Context, in CreateInput) (CustomerFacts, error) {
	switch {
	case !in.Customer.IsZero() && in.New == nil:
		c, err := s.d.Customers.Get(ctx, in.Customer)
		if err != nil {
			return CustomerFacts{}, err
		}
		return s.withDocument(ctx, c, in.Document)
	case in.Customer.IsZero() && in.New != nil:
		if in.Document != nil {
			return CustomerFacts{}, shared.NewValidationError(shared.FieldError{Field: "document", Message: msgDocumentWithNew})
		}
		doc, err := customer.ParseDocument("newCustomer.document", in.New.Document.Kind, in.New.Document.Value)
		if err != nil {
			return CustomerFacts{}, err
		}
		return s.d.Customers.FindOrCreate(ctx, in.New.Name, in.New.Phone, doc)
	}
	return CustomerFacts{}, shared.NewValidationError(shared.FieldError{Field: "customerId", Message: msgCustomer})
}

// withDocument makes sure c has a CPF or CNPJ (ADR 0042). A customer who has
// one keeps it, and a document sent for them is refused: it changes only on
// the customer screen (customer:write). A customer without one needs in, which
// is saved on them too.
func (s *Service) withDocument(ctx context.Context, c CustomerFacts, in *DocumentInput) (CustomerFacts, error) {
	switch {
	case !c.Document.IsZero() && in != nil:
		return CustomerFacts{}, shared.NewValidationError(shared.FieldError{Field: "document", Message: msgDocumentKept})
	case !c.Document.IsZero():
		return c, nil
	case in == nil:
		return CustomerFacts{}, shared.NewValidationError(shared.FieldError{Field: "document", Message: customer.MsgDocumentRequired})
	}
	doc, err := customer.ParseDocument("document", in.Kind, in.Value)
	if err != nil {
		return CustomerFacts{}, err
	}
	return s.d.Customers.FillDocument(ctx, c.ID, doc)
}
