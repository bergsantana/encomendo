package order

import (
	"context"
	"fmt"
	"strings"

	appshared "github.com/bergsantana/encomendo/backend/internal/app/shared"
	"github.com/bergsantana/encomendo/backend/internal/app/shared/authz"
	"github.com/bergsantana/encomendo/backend/internal/domain/identity"
	"github.com/bergsantana/encomendo/backend/internal/domain/order"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
	"github.com/bergsantana/encomendo/backend/internal/domain/shipping"
	"github.com/bergsantana/encomendo/backend/internal/domain/workflow"
)

// msgDocumentNeeded is the design document's refusal of a missing CPF
// (Comprar etiqueta).
const msgDocumentNeeded = "Informe o CPF de quem recebe. Esta transportadora pede."

// BuyLabel is "Comprar etiqueta" (shipping:buy: owner and admin). The order
// must be a delivery order in its ready phase, not cancelled, with a Melhor
// Envio option (ErrLabelNotAllowed otherwise; rule 9: the phase, never a
// status key). It needs an Idempotency-Key and builds the request from the
// order, outside any transaction of its own: the shipping context then buys
// the labels step by step, each step idempotent, so a replay resumes the
// purchase and answers the same shipments and a retry never pays twice
// (ADR 0038).
//
// The recipient's CPF is asked only when the carrier needs it
// (shipping.Carrier.NeedsRecipientDocument); it goes to Melhor Envio and is
// never stored, logged or answered. A key already used for another order is
// appshared.ErrIdempotencyKeyReused. The labels' cost is in the answer for
// the owner only.
//
// It returns a *shared.ValidationError on "recipientDocument" and
// "invoiceKey", ErrLabelNotAllowed, and the shipping context's own refusals
// (not connected, no origin, insufficient balance, a purchase in progress).
func (s *Service) BuyLabel(ctx context.Context, in LabelInput) (LabelView, error) {
	by, err := authz.Require(ctx, identity.PermShippingBuy)
	if err != nil {
		return LabelView{}, err
	}
	if in.Idempotency.IsZero() {
		return LabelView{}, ErrIdempotencyKeyRequired
	}
	if s.d.Shipping == nil {
		return LabelView{}, errNoShipping
	}
	var req shipping.LabelRequest
	err = s.d.Tx.WithinTx(ctx, func(ctx context.Context) error {
		req, err = s.labelRequest(ctx, by, in)
		if err != nil {
			return err
		}
		return s.rememberLabel(ctx, in)
	})
	if err != nil {
		return LabelView{}, err
	}
	recs, err := s.d.Shipping.BuyLabel(ctx, req)
	if err != nil {
		return LabelView{}, fmt.Errorf("buy the label of order %s: %w", in.Order, err)
	}
	return labelView(recs, by), nil
}

// rememberLabel stores which order the key bought for. A key already
// remembered for the same order is a replay, whose purchase the shipping
// context resumes; for anything else it is a reuse.
func (s *Service) rememberLabel(ctx context.Context, in LabelInput) error {
	resource, ok, err := s.d.Idempotency.Recall(ctx, in.Idempotency)
	if err != nil {
		return err
	}
	if ok {
		if resource != in.Order.String() {
			return appshared.ErrIdempotencyKeyReused
		}
		return nil
	}
	if err := s.d.Idempotency.Remember(ctx, in.Idempotency, in.Order.String(), idempotencyTTL); err != nil {
		return fmt.Errorf("remember idempotency key: %w", err)
	}
	return nil
}

// labelRequest checks the order may have a label and builds what the
// purchase needs: the choice, the recipient, the parcels of the order's
// lines as the catalog packs them now and the declared value.
func (s *Service) labelRequest(ctx context.Context, by shared.Principal, in LabelInput) (shipping.LabelRequest, error) {
	o, err := s.load(ctx, by.TenantID(), in.Order)
	if err != nil {
		return shipping.LabelRequest{}, err
	}
	choice, err := labelChoice(o)
	if err != nil {
		return shipping.LabelRequest{}, err
	}
	doc, key, err := labelPapers(o, choice, in)
	if err != nil {
		return shipping.LabelRequest{}, err
	}
	c, err := s.customerOf(ctx, o)
	if err != nil {
		return shipping.LabelRequest{}, err
	}
	parcels, err := s.orderParcels(ctx, o)
	if err != nil {
		return shipping.LabelRequest{}, err
	}
	t := o.Terms()
	to := shipping.Recipient{Name: c.Name, Phone: c.Phone, Document: doc, Address: shipping.Address{
		PostalCode: t.Address.CEP, Street: t.Address.Street, Number: t.Address.Number, Complement: t.Address.Complement,
		District: t.Address.District, City: t.Address.City, State: t.Address.State,
	}}
	if contact, ok := o.Contact(); ok {
		to.Email = contact.Email.String()
	}
	return shipping.LabelRequest{
		Order: o.ID(), OrderNumber: o.Number().String(), Choice: *choice, Recipient: to, Parcels: parcels,
		Value: o.Subtotal(), InvoiceKey: key, By: by.UserID(),
	}, nil
}

// labelChoice returns the order's Melhor Envio choice when a label may be
// bought now: a delivery order in its ready phase.
func labelChoice(o *order.Order) (*shipping.Choice, error) {
	t := o.Terms()
	if t.Handover != order.HandoverDelivery || o.Phase() != workflow.PhaseReady {
		return nil, ErrLabelNotAllowed
	}
	if t.Shipping == nil || t.Shipping.Option.Source != shipping.SourceMelhorEnvio {
		return nil, ErrLabelNotAllowed
	}
	return t.Shipping, nil
}

// labelPapers returns the recipient's document and the invoice key. The
// document is the order's own CPF or CNPJ, sent with every label (ADR 0042);
// in.RecipientDocument is read only for an order made before it that has
// none, and then only when the carrier needs one.
func labelPapers(o *order.Order, choice *shipping.Choice, in LabelInput) (shipping.Document, string, error) {
	var errs []error
	var doc shipping.Document
	switch own := o.Document(); {
	case !own.IsZero():
		d, err := shipping.RecipientDocumentOf(shipping.DocumentKind(own.Kind()), own.Reveal())
		if err != nil {
			return shipping.Document{}, "", fmt.Errorf("the document of order %s: %w", o.ID(), err)
		}
		doc = d
	case choice.Option.Carrier.NeedsRecipientDocument():
		if strings.TrimSpace(in.RecipientDocument) == "" {
			errs = append(errs, shared.NewValidationError(shared.FieldError{Field: "recipientDocument", Message: msgDocumentNeeded}))
		} else {
			var err error
			doc, err = shipping.ParseRecipientDocument(in.RecipientDocument)
			errs = append(errs, err)
		}
	}
	key, err := shipping.ParseInvoiceKey(in.InvoiceKey)
	errs = append(errs, err)
	if err := shared.MergeValidation(errs...); err != nil {
		return shipping.Document{}, "", err
	}
	return doc, key, nil
}

// orderParcels packs o's lines as a quote packs them, with the catalog's
// packages as they are now (ADR 0038 answer 14), so the label ships what the
// quote priced.
func (s *Service) orderParcels(ctx context.Context, o *order.Order) ([]shipping.Parcel, error) {
	specs := make([]order.LineSpec, 0, len(o.Lines()))
	for _, l := range o.Lines() {
		specs = append(specs, specOf(l))
	}
	items, kits := productIDs(specs)
	pk, err := s.d.Catalog.Packages(ctx, items, kits)
	if err != nil {
		return nil, fmt.Errorf("read the packages of order %s: %w", o.ID(), err)
	}
	cart, err := cartFrom(specs, pk)
	if err != nil {
		return nil, err
	}
	return cart.Parcels, nil
}

// labelView maps the purchased shipments; the labels' cost counts only for
// the owner.
func labelView(recs []shipping.ShipmentRecord, by shared.Principal) LabelView {
	v := LabelView{}
	var total int64
	for _, rec := range recs {
		if c := rec.LabelCost; c != nil {
			total += c.Cents()
		}
		v.Shipments = append(v.Shipments, shipmentViewFor(rec, by))
	}
	if identity.SeesCosts(by.Role()) && len(recs) > 0 {
		if sum, err := shared.NewMoney(total, shipping.Currency); err == nil {
			v.LabelCostTotal = &sum
		}
	}
	return v
}
